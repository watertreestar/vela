package api

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAuthenticateOIDCJWT(t *testing.T) {
	key := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, key, "oidc-key")
	defer jwks.Close()
	auth := testOIDCAuthConfig(jwks.URL)
	token := signTestJWT(t, key, "oidc-key", map[string]any{
		"iss":    auth.OIDCIssuer,
		"aud":    []string{auth.OIDCAudience, "other-service"},
		"sub":    "alice",
		"groups": []string{"packaging-operator"},
		"exp":    time.Now().Add(time.Hour).Unix(),
		"nbf":    time.Now().Add(-time.Minute).Unix(),
	})

	principal, ok := Server{auth: auth}.authenticate(httptest.NewRequest(http.MethodGet, "/api/audit-events", nil).WithContext(t.Context()))
	if ok || principal.ID != "" {
		t.Fatalf("expected request without token to be unauthenticated, got %#v", principal)
	}

	request := httptest.NewRequest(http.MethodGet, "/api/audit-events", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	principal, ok = Server{auth: auth}.authenticate(request)
	if !ok {
		t.Fatalf("expected OIDC token to authenticate")
	}
	if principal.ID != "oidc:alice" || principal.Role != roleOperator {
		t.Fatalf("unexpected OIDC principal: %#v", principal)
	}
}

func TestOIDCJWTRejectsInvalidSignature(t *testing.T) {
	jwksKey := newTestRSAKey(t)
	signingKey := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, jwksKey, "oidc-key")
	defer jwks.Close()
	auth := testOIDCAuthConfig(jwks.URL)
	token := signTestJWT(t, signingKey, "oidc-key", map[string]any{
		"iss":    auth.OIDCIssuer,
		"aud":    auth.OIDCAudience,
		"sub":    "mallory",
		"groups": []string{"packaging-admin"},
		"exp":    time.Now().Add(time.Hour).Unix(),
	})

	request := httptest.NewRequest(http.MethodGet, "/api/audit-events", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	principal, ok := Server{auth: auth}.authenticate(request)
	if ok || principal.ID != "" {
		t.Fatalf("expected bad signature to be rejected, got %#v", principal)
	}
}

func TestOIDCJWTRespectsRouteRoles(t *testing.T) {
	key := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, key, "oidc-key")
	defer jwks.Close()
	auth := testOIDCAuthConfig(jwks.URL)
	viewerToken := signTestJWT(t, key, "oidc-key", map[string]any{
		"iss":    auth.OIDCIssuer,
		"aud":    auth.OIDCAudience,
		"sub":    "reader",
		"groups": []string{"packaging-viewer"},
		"exp":    time.Now().Add(time.Hour).Unix(),
	})
	operatorToken := signTestJWT(t, key, "oidc-key", map[string]any{
		"iss":    auth.OIDCIssuer,
		"aud":    auth.OIDCAudience,
		"sub":    "operator",
		"groups": []string{"packaging-operator"},
		"exp":    time.Now().Add(time.Hour).Unix(),
	})
	handler := Server{auth: auth}.withAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, roleOperator)

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/protected", nil)
	request.Header.Set("Authorization", "Bearer "+viewerToken)
	handler(response, request)
	if response.Code != http.StatusForbidden {
		t.Fatalf("expected viewer token to be forbidden, got %d: %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	request = httptest.NewRequest(http.MethodPost, "/protected", nil)
	request.Header.Set("Authorization", "Bearer "+operatorToken)
	handler(response, request)
	if response.Code != http.StatusNoContent {
		t.Fatalf("expected operator token to pass, got %d: %s", response.Code, response.Body.String())
	}
}

func TestStaticRunnerTokenStillWorksWithOIDCEnabled(t *testing.T) {
	key := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, key, "oidc-key")
	defer jwks.Close()
	auth := testOIDCAuthConfig(jwks.URL)
	auth.RunnerToken = "runner-token"
	request := httptest.NewRequest(http.MethodPost, "/api/runner/heartbeat", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer runner-token")

	principal, ok := Server{auth: auth}.authenticate(request)
	if !ok {
		t.Fatalf("expected static runner token to authenticate")
	}
	if principal.ID != "runner" || principal.Role != roleRunner {
		t.Fatalf("unexpected runner principal: %#v", principal)
	}
}

func TestOIDCTokenBrokerIssuesPlatformSessionToken(t *testing.T) {
	key := newTestRSAKey(t)
	auth := testOIDCAuthConfig("")
	auth.OIDCClientID = "packaging-admin"
	auth.OIDCClientSecret = "client-secret"
	auth.SessionHMACKey = "session-secret"
	auth.SessionTTL = time.Hour
	token := signTestJWT(t, key, "oidc-key", map[string]any{
		"iss":    auth.OIDCIssuer,
		"aud":    auth.OIDCAudience,
		"sub":    "alice",
		"groups": []string{"packaging-admin"},
		"exp":    time.Now().Add(time.Hour).Unix(),
	})
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jwks":
			writeTestJWKS(t, w, key, "oidc-key")
		case "/token":
			if err := r.ParseForm(); err != nil {
				t.Fatal(err)
			}
			if r.FormValue("grant_type") != "authorization_code" ||
				r.FormValue("client_id") != "packaging-admin" ||
				r.FormValue("client_secret") != "client-secret" ||
				r.FormValue("code") != "code-1" ||
				r.FormValue("code_verifier") != "verifier-1" ||
				r.FormValue("redirect_uri") != "https://packaging.example.test/callback" {
				t.Fatalf("unexpected token form: %#v", r.Form)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"` + token + `","token_type":"Bearer"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer idp.Close()
	auth.OIDCJWKSURL = idp.URL + "/jwks"
	auth.OIDCTokenURL = idp.URL + "/token"
	server := Server{auth: auth}

	body := bytes.NewBufferString(`{"code":"code-1","codeVerifier":"verifier-1","redirectUri":"https://packaging.example.test/callback"}`)
	response := httptest.NewRecorder()
	server.oidcTokenBroker(response, httptest.NewRequest(http.MethodPost, "/api/auth/oidc/token", body))
	if response.Code != http.StatusOK {
		t.Fatalf("expected broker success, got %d: %s", response.Code, response.Body.String())
	}
	var payload oidcTokenBrokerResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Token == "" || payload.Role != roleAdmin || payload.Subject != "oidc:alice" {
		t.Fatalf("unexpected broker payload: %#v", payload)
	}
	request := httptest.NewRequest(http.MethodGet, "/api/audit-events", nil)
	request.Header.Set("Authorization", "Bearer "+payload.Token)
	principal, ok := server.authenticate(request)
	if !ok || principal.ID != "oidc:alice" || principal.Role != roleAdmin {
		t.Fatalf("session token did not authenticate: %#v ok=%v", principal, ok)
	}
}

func TestOIDCTokenBrokerSessionStoreLogoutRevokesToken(t *testing.T) {
	key := newTestRSAKey(t)
	auth := testOIDCAuthConfig("")
	auth.OIDCClientID = "packaging-admin"
	auth.OIDCClientSecret = "client-secret"
	auth.SessionHMACKey = "session-secret"
	auth.SessionTTL = time.Hour
	auth.SessionStore = true
	token := signTestJWT(t, key, "oidc-key", map[string]any{
		"iss":    auth.OIDCIssuer,
		"aud":    auth.OIDCAudience,
		"sub":    "alice",
		"groups": []string{"packaging-admin"},
		"exp":    time.Now().Add(time.Hour).Unix(),
	})
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/jwks":
			writeTestJWKS(t, w, key, "oidc-key")
		case "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"` + token + `","token_type":"Bearer"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer idp.Close()
	auth.OIDCJWKSURL = idp.URL + "/jwks"
	auth.OIDCTokenURL = idp.URL + "/token"
	store, _ := newTestServerStore(t)
	server := NewServerWithAuth(store, nil, nil, auth).Routes()

	response := doRequest(t, server, http.MethodPost, "/api/auth/oidc/token", `{"code":"code-1","codeVerifier":"verifier-1","redirectUri":"https://packaging.example.test/callback"}`)
	assertStatus(t, response, http.StatusOK)
	var payload oidcTokenBrokerResponse
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Token == "" || payload.SessionID == "" {
		t.Fatalf("expected broker payload with persisted session id, got %#v", payload)
	}
	session, err := store.ReadAuthSession(payload.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if session.Subject != "oidc:alice" || session.Role != roleAdmin || session.RevokedAt != nil {
		t.Fatalf("unexpected persisted auth session: %#v", session)
	}

	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/audit-events", "", map[string]string{
		"Authorization": "Bearer " + payload.Token,
	})
	assertStatus(t, response, http.StatusOK)

	response = doRequestWithHeaders(t, server, http.MethodPost, "/api/auth/logout", "", map[string]string{
		"Authorization": "Bearer " + payload.Token,
	})
	assertStatus(t, response, http.StatusOK)
	var logout logoutResponse
	if err := json.Unmarshal(response.Body.Bytes(), &logout); err != nil {
		t.Fatal(err)
	}
	if !logout.Revoked || logout.SessionID != payload.SessionID {
		t.Fatalf("expected logout to revoke persisted session, got %#v", logout)
	}
	session, err = store.ReadAuthSession(payload.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if session.RevokedAt == nil {
		t.Fatalf("expected stored session to be revoked, got %#v", session)
	}

	response = doRequestWithHeaders(t, server, http.MethodGet, "/api/audit-events", "", map[string]string{
		"Authorization": "Bearer " + payload.Token,
	})
	assertStatus(t, response, http.StatusUnauthorized)
}

func testOIDCAuthConfig(jwksURL string) AuthConfig {
	return AuthConfig{
		Enabled:          true,
		OIDCIssuer:       "https://issuer.example.test",
		OIDCAudience:     "vela",
		OIDCJWKSURL:      jwksURL,
		OIDCRoleClaim:    "groups",
		OIDCSubClaim:     "sub",
		OIDCAdminRole:    "packaging-admin",
		OIDCOperatorRole: "packaging-operator",
		OIDCViewerRole:   "packaging-viewer",
	}
}

func newTestRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func newTestJWKSServer(t *testing.T, key *rsa.PrivateKey, kid string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeTestJWKS(t, w, key, kid)
	}))
}

func writeTestJWKS(t *testing.T, w http.ResponseWriter, key *rsa.PrivateKey, kid string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"keys": []map[string]string{{
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"kid": kid,
			"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
			"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func signTestJWT(t *testing.T, key *rsa.PrivateKey, kid string, claims map[string]any) string {
	t.Helper()
	header := map[string]string{"alg": "RS256", "typ": "JWT", "kid": kid}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		t.Fatal(err)
	}
	claimsJSON, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func TestStaticQAAndProductRoles(t *testing.T) {
	auth := testAuthConfig()
	auth.QAToken = "qa-token"
	auth.ProductToken = "product-token"
	server := Server{auth: auth}
	for _, role := range []string{roleQA, roleProduct} {
		t.Run(role, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			request.Header.Set("Authorization", "Bearer "+role+"-token")
			principal, ok := server.authenticate(request)
			if !ok || principal.ID != role || principal.Role != role {
				t.Fatalf("unexpected principal: %#v authenticated=%v", principal, ok)
			}
			for _, action := range []struct {
				name  string
				exact bool
				roles []string
				want  int
			}{
				{"general read", false, []string{roleViewer}, http.StatusNoContent},
				{"operator write", false, []string{roleOperator}, http.StatusForbidden},
				{"admin write", false, []string{roleAdmin}, http.StatusForbidden},
				{"runner write", false, []string{roleRunner}, http.StatusForbidden},
				{"exact viewer", true, []string{roleViewer}, http.StatusForbidden},
				{"own action", true, []string{role}, http.StatusNoContent},
			} {
				t.Run(action.name, func(t *testing.T) {
					handler := func(w http.ResponseWriter, r *http.Request) {
						if authActor(r) != role || authPrincipalFromRequest(r).Role != role {
							t.Error("authenticated role was not propagated to the handler")
						}
						w.WriteHeader(http.StatusNoContent)
					}
					protected := server.withAuth(handler, action.roles...)
					if action.exact {
						protected = server.withAuthExact(handler, action.roles...)
					}
					response := httptest.NewRecorder()
					protected(response, request)
					if response.Code != action.want {
						t.Fatalf("expected %d, got %d: %s", action.want, response.Code, response.Body.String())
					}
					if action.want == http.StatusForbidden && !strings.Contains(response.Body.String(), `"code":"AUTH_FORBIDDEN"`) {
						t.Fatalf("missing stable authorization error: %s", response.Body.String())
					}
					if strings.Contains(response.Body.String(), role+"-token") {
						t.Error("authorization response exposed a token")
					}
				})
			}
		})
	}
}

func TestExactComponentDownloadRoleBoundary(t *testing.T) {
	auth := testAuthConfig()
	auth.QAToken, auth.ProductToken = "qa-token", "product-token"
	handler := Server{auth: auth}.withAuthExact(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}, roleOperator, roleQA)
	for _, role := range []string{roleAdmin, roleOperator, roleQA, roleProduct, roleViewer, roleRunner, "unknown"} {
		t.Run(role, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/component/download", nil)
			request.Header.Set("Authorization", "Bearer "+role+"-token")
			response := httptest.NewRecorder()
			handler(response, request)
			want := http.StatusForbidden
			if role == roleAdmin || role == roleOperator || role == roleQA {
				want = http.StatusNoContent
			} else if role == "unknown" {
				want = http.StatusUnauthorized
			}
			if response.Code != want {
				t.Fatalf("expected %d, got %d: %s", want, response.Code, response.Body.String())
			}
		})
	}
}

func TestOIDCRolePrecedenceIndependentOfClaimOrder(t *testing.T) {
	config := AuthConfig{
		OIDCAdminRole: "platform-admin", OIDCOperatorRole: "platform-operator",
		OIDCQARole: "platform-qa", OIDCProductRole: "platform-product", OIDCViewerRole: "platform-viewer",
	}.oidcConfig()
	roles := []struct{ claim, role string }{
		{config.adminRole, roleAdmin}, {config.operatorRole, roleOperator},
		{config.qaRole, roleQA}, {config.productRole, roleProduct}, {config.viewerRole, roleViewer},
	}
	for index, higher := range roles {
		for _, lower := range roles[index:] {
			for _, claims := range []any{
				[]any{lower.claim, 42, "unknown", higher.claim},
				[]any{higher.claim, lower.claim},
				lower.claim + ", " + higher.claim,
				higher.claim + " " + lower.claim,
			} {
				role, ok := mapOIDCRole(claims, config)
				if !ok || role != higher.role {
					t.Fatalf("expected role %s, got %s authenticated=%v", higher.role, role, ok)
				}
			}
		}
	}
	for _, value := range []any{nil, 42, "unknown", []any{"unknown", 42}} {
		if role, ok := mapOIDCRole(value, config); ok || role != "" {
			t.Fatalf("unexpected unknown claim mapping: %s authenticated=%v", role, ok)
		}
	}
}

func TestOIDCJWTAuthenticatesQAAndProductRoles(t *testing.T) {
	key := newTestRSAKey(t)
	jwks := newTestJWKSServer(t, key, "oidc-key")
	t.Cleanup(jwks.Close)
	auth := testOIDCAuthConfig(jwks.URL)
	auth.OIDCQARole, auth.OIDCProductRole = "packaging-qa", "packaging-product"
	for _, test := range []struct {
		role   string
		claims []string
	}{
		{roleQA, []string{"packaging-viewer", "packaging-product", "packaging-qa"}},
		{roleProduct, []string{"packaging-viewer", "packaging-product"}},
		{roleOperator, []string{"packaging-qa", "packaging-operator"}},
		{roleAdmin, []string{"packaging-product", "packaging-admin", "packaging-qa"}},
	} {
		t.Run(test.role, func(t *testing.T) {
			token := signTestJWT(t, key, "oidc-key", map[string]any{
				"iss": auth.OIDCIssuer, "aud": auth.OIDCAudience, "sub": "alice",
				"groups": test.claims, "exp": time.Now().Add(time.Hour).Unix(),
			})
			request := httptest.NewRequest(http.MethodGet, "/protected", nil)
			request.Header.Set("Authorization", "Bearer "+token)
			principal, ok := Server{auth: auth}.authenticate(request)
			if !ok || principal.ID != "oidc:alice" || principal.Role != test.role {
				t.Fatalf("unexpected OIDC principal: %#v authenticated=%v", principal, ok)
			}
		})
	}
}

func TestSessionTokensPreserveAllUserRoles(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		name := "stateless"
		if persisted {
			name = "persisted"
		}
		t.Run(name, func(t *testing.T) {
			st, _ := newTestServerStore(t)
			server := Server{store: st, auth: AuthConfig{Enabled: true, SessionHMACKey: "session-key", SessionTTL: time.Hour, SessionStore: persisted}}
			now := time.Now().UTC()
			for _, role := range []string{roleAdmin, roleOperator, roleQA, roleProduct, roleViewer} {
				t.Run(role, func(t *testing.T) {
					principal := authPrincipal{ID: "oidc:" + role, Role: role, ReaderKey: oidcReaderKey("https://idp.example", role)}
					token, sessionID, expiresAt, err := server.issueSessionToken(principal, now)
					if err != nil {
						t.Fatal(err)
					}
					actual, ok := server.authenticateSessionToken(token, now.Add(time.Minute))
					if !ok || actual != principal || !expiresAt.Equal(now.Add(time.Hour)) {
						t.Fatalf("unexpected session principal: %#v authenticated=%v", actual, ok)
					}
					if persisted {
						session, err := st.ReadAuthSession(sessionID)
						if err != nil || session.Role != role || session.Subject != principal.ID {
							t.Fatalf("session role did not persist: %#v err=%v", session, err)
						}
					} else if sessionID != "" {
						t.Error("stateless session unexpectedly has a session ID")
					}
					if _, ok := server.authenticateSessionToken(token, now.Add(2*time.Hour)); ok {
						t.Error("expired session was accepted")
					}
				})
			}
		})
	}
}

func TestSessionTokensRejectNonUserRoles(t *testing.T) {
	server := Server{auth: AuthConfig{Enabled: true, SessionHMACKey: "session-key"}}
	now := time.Now().UTC()
	for _, role := range []string{"", roleRunner, "unknown"} {
		t.Run(role, func(t *testing.T) {
			if _, _, _, err := server.issueSessionToken(authPrincipal{ID: "alice", Role: role}, now); err == nil {
				t.Error("issued a session for a non-user role")
			}
			token, err := signSessionToken(sessionTokenClaims{Subject: "alice", Role: role, ExpiresAt: now.Add(time.Hour).Unix()}, "session-key")
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := server.authenticateSessionToken(token, now); ok {
				t.Error("authenticated a session for a non-user role")
			}
		})
	}
}
