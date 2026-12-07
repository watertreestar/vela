package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
)

func TestInboxFiveRolesAndIdentityScope(t *testing.T) {
	st, _ := newTestServerStore(t)
	for id, event := range map[string]string{"public": "build.failed", "ops": "storage.unavailable", "private": "notification.test", "unknown": "unknown"} {
		if err := st.SaveNotification(domain.Notification{ID: id, Type: event, Severity: "critical", CreatedAt: time.Now().UTC(), ResourceType: "build"}); err != nil {
			t.Fatal(err)
		}
	}
	auth := testAuthConfig()
	auth.QAToken, auth.ProductToken = "qa-token", "product-token"
	routes := NewServerWithAuth(st, nil, nil, auth).Routes()
	for _, test := range []struct {
		token         string
		status, count int
	}{
		{"", 401, 0}, {"runner-token", 403, 0}, {"viewer-token", 200, 1}, {"product-token", 200, 1}, {"qa-token", 200, 1}, {"operator-token", 200, 2}, {"admin-token", 200, 4},
	} {
		t.Run(test.token, func(t *testing.T) {
			response := doRequestWithHeaders(t, routes, http.MethodGet, "/api/notifications?readerId=system&role=admin&limit=1", "", bearer(test.token))
			if response.Code != test.status {
				t.Fatalf("status: %d %s", response.Code, response.Body.String())
			}
			if test.status == 200 {
				var notices []domain.Notification
				decodeJSON(t, response, &notices)
				if len(notices) != 1 || response.Header().Get("X-Vela-Unread-Count") != fmt.Sprint(test.count) {
					t.Fatalf("count/limit: %s %s", response.Body.String(), response.Header())
				}
				if strings.Contains(response.Body.String(), "readerKey") {
					t.Fatal("reader key leaked")
				}
			}
			for _, methodPath := range [][2]string{{http.MethodPost, "/api/notifications/public/read"}, {http.MethodPost, "/api/notifications/read-all"}} {
				if test.status != 200 {
					r := doRequestWithHeaders(t, routes, methodPath[0], methodPath[1], "", bearer(test.token))
					if r.Code != test.status {
						t.Fatalf("write auth: %d %s", r.Code, r.Body.String())
					}
				}
			}
		})
	}
	for _, id := range []string{"private", "unknown", "missing", "ops"} {
		r := doRequestWithHeaders(t, routes, http.MethodPost, "/api/notifications/"+id+"/read", "", bearer("viewer-token"))
		if r.Code != 404 || !strings.Contains(r.Body.String(), "RESOURCE_NOT_FOUND") {
			t.Fatalf("hidden ID enumeration: %d %s", r.Code, r.Body.String())
		}
	}
	r := doRequestWithHeaders(t, routes, http.MethodPost, "/api/notifications/read-all?readerId=system", "", bearer("viewer-token"))
	if r.Code != 200 {
		t.Fatalf("mark all: %s", r.Body.String())
	}
	// A second holder of the same static token shares the first holder's state.
	r = doRequestWithHeaders(t, routes, http.MethodGet, "/api/notifications?read=unread", "", bearer("viewer-token"))
	if r.Body.String() != "[]\n" {
		t.Fatalf("static token not shared: %s", r.Body.String())
	}
	for _, token := range []string{"qa-token", "product-token", "operator-token", "admin-token"} {
		r = doRequestWithHeaders(t, routes, http.MethodGet, "/api/notifications?read=unread&type=build.failed", "", bearer(token))
		var notices []domain.Notification
		decodeJSON(t, r, &notices)
		if len(notices) != 1 {
			t.Fatalf("other identity marked by viewer: %s", r.Body.String())
		}
	}
	unauthenticated := NewServerWithAuth(st, nil, nil, AuthConfig{}).Routes()
	r = doRequest(t, unauthenticated, http.MethodGet, "/api/notifications?read=unread&type=build.failed", "")
	var notices []domain.Notification
	decodeJSON(t, r, &notices)
	if len(notices) != 1 {
		t.Fatal("system identity shared static-token state")
	}
}

func TestInboxOIDCIssuerSessionIsolationAndLegacyReauthentication(t *testing.T) {
	key := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, key, "inbox-key")
	defer jwks.Close()
	st, _ := newTestServerStore(t)
	if err := st.SaveNotification(domain.Notification{ID: "n", Type: "build.failed", Severity: "info", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	principals := make([]authPrincipal, 0, 2)
	for _, issuer := range []string{"https://idp-a.example", "https://idp-b.example"} {
		auth := testOIDCAuthConfig(jwks.URL)
		auth.OIDCIssuer = issuer
		auth.SessionHMACKey = "inbox-session-key"
		srv := NewServerWithAuth(st, nil, nil, auth)
		token := signTestJWT(t, key, "inbox-key", map[string]any{"iss": issuer, "aud": auth.OIDCAudience, "sub": "same-sub", "groups": []string{"packaging-viewer"}, "exp": time.Now().Add(time.Hour).Unix()})
		request := httptest.NewRequest(http.MethodGet, "/api/notifications", nil)
		request.Header.Set("Authorization", "Bearer "+token)
		p, ok := srv.authenticate(request)
		if !ok || p.ReaderKey == "" {
			t.Fatal("OIDC principal missing reader scope")
		}
		principals = append(principals, p)
		for i := 0; i < 2; i++ {
			session, _, _, err := srv.issueSessionToken(p, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			got, ok := srv.authenticateSessionToken(session, time.Now().UTC())
			if !ok || got.ReaderKey != p.ReaderKey {
				t.Fatal("session lost issuer identity")
			}
			if len(principals) == 1 {
				r := doRequestWithHeaders(t, srv.Routes(), http.MethodPost, "/api/notifications/n/read", "", bearer(session))
				if r.Code != 200 {
					t.Fatalf("mark: %s", r.Body.String())
				}
			} else {
				r := doRequestWithHeaders(t, srv.Routes(), http.MethodGet, "/api/notifications?read=unread", "", bearer(session))
				var notices []domain.Notification
				decodeJSON(t, r, &notices)
				if len(notices) != 1 {
					t.Fatal("different issuer inherited read state")
				}
			}
		}
		legacy, err := signSessionToken(sessionTokenClaims{Subject: "oidc:same-sub", Role: roleViewer, ExpiresAt: time.Now().Add(time.Hour).Unix()}, auth.SessionHMACKey)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := srv.authenticateSessionToken(legacy, time.Now().UTC()); ok {
			t.Fatal("legacy OIDC session guessed issuer")
		}
	}
	if principals[0].ReaderKey == principals[1].ReaderKey {
		t.Fatal("OIDC issuers collide")
	}
	if oidcReaderKey("issuer:a", "b") == oidcReaderKey("issuer", "a:b") {
		t.Fatal("ambiguous issuer/sub encoding")
	}
}

func TestInboxLocalSessionsAndRoleChanges(t *testing.T) {
	st, _ := newTestServerStore(t)
	for _, name := range []string{"alice", "bob"} {
		if err := st.CreateLocalUser(domain.LocalUser{ID: name, Username: name, Enabled: true, Role: roleViewer}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveNotification(domain.Notification{ID: "n", Type: "build.failed", Severity: "info", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	srv := NewServerWithAuth(st, nil, nil, AuthConfig{Enabled: true, SessionHMACKey: "local-inbox-session", SessionStore: true})
	tokenFor := func(name, role string) string {
		t.Helper()
		token, _, _, err := srv.issueSessionToken(authPrincipal{ID: "local:" + name, Role: role}, time.Now().UTC())
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	alice := tokenFor("alice", roleViewer)
	r := doRequestWithHeaders(t, srv.Routes(), http.MethodPost, "/api/notifications/n/read", "", bearer(alice))
	if r.Code != 200 {
		t.Fatal(r.Body.String())
	}
	for _, test := range []struct {
		name     string
		expected int
	}{{"alice", 0}, {"bob", 1}} {
		r = doRequestWithHeaders(t, srv.Routes(), http.MethodGet, "/api/notifications?read=unread", "", bearer(tokenFor(test.name, roleViewer)))
		var notices []domain.Notification
		decodeJSON(t, r, &notices)
		if len(notices) != test.expected {
			t.Fatalf("local session isolation: %s", r.Body.String())
		}
	}
	user, err := st.ReadLocalUser("alice")
	if err != nil {
		t.Fatal(err)
	}
	user.Role = roleQA
	if err := st.UpdateLocalUser(user); err != nil {
		t.Fatal(err)
	}
	r = doRequestWithHeaders(t, srv.Routes(), http.MethodGet, "/api/notifications", "", bearer(alice))
	if r.Code != 401 {
		t.Fatal("stale local role accepted")
	}
	r = doRequestWithHeaders(t, srv.Routes(), http.MethodGet, "/api/notifications?read=read", "", bearer(tokenFor("alice", roleQA)))
	var notices []domain.Notification
	decodeJSON(t, r, &notices)
	if len(notices) != 1 {
		t.Fatal("role change lost read state")
	}
}

func TestInboxOIDCStableSubIgnoresDisplayAlias(t *testing.T) {
	key := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, key, "stable-key")
	defer jwks.Close()
	auth := testOIDCAuthConfig(jwks.URL)
	auth.OIDCSubClaim = "alias"
	srv := Server{auth: auth}
	keys := make([]string, 0)
	for _, pair := range [][2]string{{"sub-a", "display"}, {"sub-b", "display"}, {"sub-a", "renamed"}, {" sub-a", "display"}} {
		token := signTestJWT(t, key, "stable-key", map[string]any{"iss": auth.OIDCIssuer, "aud": auth.OIDCAudience, "sub": pair[0], "alias": pair[1], "groups": []string{"packaging-viewer"}, "exp": time.Now().Add(time.Hour).Unix()})
		r := httptest.NewRequest(http.MethodGet, "/api/notifications", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		p, ok := srv.authenticate(r)
		if !ok {
			t.Fatal("valid OIDC authentication rejected")
		}
		keys = append(keys, p.ReaderKey)
	}
	if keys[0] == keys[1] || keys[0] != keys[2] || keys[0] == keys[3] {
		t.Fatal("inbox identity used mutable alias or trimmed standard sub")
	}
}

func TestInboxPaginationAndUnreadTotal(t *testing.T) {
	st, _ := newTestServerStore(t)
	for i := 0; i < 61; i++ {
		if err := st.SaveNotification(domain.Notification{ID: fmt.Sprintf("n%03d", i), Type: "build.failed", Severity: "info", CreatedAt: time.Unix(1, 0).UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	routes := NewServerWithAuth(st, nil, nil, testAuthConfig()).Routes()
	cursor := ""
	seen := map[string]bool{}
	for {
		r := doRequestWithHeaders(t, routes, http.MethodGet, "/api/notifications?limit=17&cursor="+cursor, "", bearer("viewer-token"))
		if r.Code != 200 || r.Header().Get("X-Vela-Unread-Count") != "61" {
			t.Fatalf("count: %d %s", r.Code, r.Body.String())
		}
		var notices []domain.Notification
		decodeJSON(t, r, &notices)
		for _, n := range notices {
			if seen[n.ID] {
				t.Fatal("duplicate page item")
			}
			seen[n.ID] = true
		}
		cursor = r.Header().Get("X-Vela-Next-Cursor")
		if cursor == "" {
			break
		}
	}
	if len(seen) != 61 {
		t.Fatalf("lost notifications: %d", len(seen))
	}
	r := doRequestWithHeaders(t, routes, http.MethodGet, "/api/notifications?cursor=invalid", "", bearer("viewer-token"))
	if r.Code != 400 {
		t.Fatal("bad cursor accepted")
	}
}

func TestInboxChineseCopyAndCredentialRedaction(t *testing.T) {
	st, _ := newTestServerStore(t)
	srv := NewServerWithAuth(st, nil, nil, AuthConfig{})
	build := domain.Build{ID: "b", ProductID: "p", Target: "linux", Version: "1.2.3"}
	srv.recordBuildNotification("build.failed", "critical", "构建失败", buildNotificationMessage(build, "构建失败：ERR_TEST Authorization: Bearer private-jwt https://user:password@store.invalid/a?token=private-token&trace=42 password=private-password"), build, map[string]string{"error": "secret=private-secret"})
	notices, err := st.ListNotifications(domain.NotificationFilter{})
	if err != nil || len(notices) != 1 {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(notices)
	for _, secret := range []string{"private-jwt", "private-token", "private-password", "private-secret", "user:password"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("credential leaked: %s", secret)
		}
	}
	if !strings.Contains(notices[0].Message, "ERR_TEST") || !strings.Contains(notices[0].Message, "1.2.3") || !strings.Contains(notices[0].Message, "trace=42") {
		t.Fatal("technical context lost")
	}
	for _, status := range []string{"success", "failed", "canceled", "skipped"} {
		if pipelineNotificationStatus(status) == status {
			t.Fatal("terminal status not localized", status)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(context.WithValue(context.Background(), authPrincipalContextKey{}, authPrincipal{ID: "local:alice", Role: roleViewer}))
	if strings.Contains(notificationReader(request).Key, "alice") {
		t.Fatal("reader key contains username")
	}
}
