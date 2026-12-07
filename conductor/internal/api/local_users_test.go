package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func TestLocalUsersLoginLifecycleAndSecurityBoundaries(t *testing.T) {
	st, err := store.NewJSONStore(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	created, err := BootstrapLocalAdmin(st, "AdminUser", "SuperSecret123!")
	if err != nil || !created {
		t.Fatalf("expected bootstrap admin creation, created=%v err=%v", created, err)
	}
	// Idempotent re-bootstrap does not fail or duplicate
	createdAgain, err := BootstrapLocalAdmin(st, "adminuser", "SuperSecret123!")
	if err != nil || createdAgain {
		t.Fatalf("expected idempotent bootstrap no-op, created=%v err=%v", createdAgain, err)
	}

	authCfg := AuthConfig{
		Enabled:        true,
		AdminToken:     "static-admin",
		SessionHMACKey: "test-session-hmac-secret-key-32-bytes",
		SessionTTL:     time.Hour,
		SessionStore:   true,
	}
	authManager, err := NewAuthManagerWithLocalAdmin(authCfg, nil, func() bool {
		users, err := st.ListLocalUsers()
		if err != nil {
			return false
		}
		for _, u := range users {
			if u.Enabled && u.Role == roleAdmin {
				return true
			}
		}
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServerWithOptions(st, nil, nil, ServerOptions{
		Auth:        authCfg,
		AuthManager: authManager,
	})
	routes := srv.Routes()

	// 1. Public auth config reports localLoginEnabled=true, oidcEnabled=false, staticTokenLoginEnabled=true
	resp := doRequest(t, routes, http.MethodGet, "/api/auth/config", "")
	if resp.Code != http.StatusOK {
		t.Fatalf("auth config status=%d body=%s", resp.Code, resp.Body.String())
	}
	var pubCfg publicAuthConfiguration
	if err := json.Unmarshal(resp.Body.Bytes(), &pubCfg); err != nil {
		t.Fatal(err)
	}
	if !pubCfg.Enabled || !pubCfg.LocalLoginEnabled || pubCfg.OIDCEnabled || !pubCfg.StaticTokenLoginEnabled {
		t.Fatalf("unexpected public auth config: %+v", pubCfg)
	}

	// 2. Wrong password returns 401 AUTH_INVALID_CREDENTIALS
	resp = doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"adminuser","password":"wrong-password"}`)
	if resp.Code != http.StatusUnauthorized || !strings.Contains(resp.Body.String(), "AUTH_INVALID_CREDENTIALS") {
		t.Fatalf("expected 401 AUTH_INVALID_CREDENTIALS, got %d %s", resp.Code, resp.Body.String())
	}

	// 3. Valid login issues pps_ session token and strips passwordHash
	resp = doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"AdminUser","password":"SuperSecret123!"}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", resp.Code, resp.Body.String())
	}
	if strings.Contains(resp.Body.String(), "passwordHash") {
		t.Fatalf("login response leaked passwordHash: %s", resp.Body.String())
	}
	var loginRes struct {
		Token string               `json:"token"`
		User  domain.LocalUserView `json:"user"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &loginRes); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(loginRes.Token, "pps_") || loginRes.User.Role != roleAdmin || loginRes.User.Username != "adminuser" {
		t.Fatalf("unexpected login result: %+v", loginRes)
	}

	// 4. GET /api/auth/me works with local session token
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(loginRes.Token))
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"authType":"local"`) {
		t.Fatalf("unexpected /api/auth/me: %d %s", resp.Code, resp.Body.String())
	}

	// 5. Last admin protection: cannot disable, demote, or self-delete last admin
	resp = doRequestWithHeaders(t, routes, http.MethodPut, "/api/users/"+loginRes.User.ID, `{"enabled":false}`, bearer(loginRes.Token))
	if resp.Code != http.StatusConflict || !strings.Contains(resp.Body.String(), "USER_LAST_ADMIN_PROTECTED") {
		t.Fatalf("expected last admin disable 409, got %d %s", resp.Code, resp.Body.String())
	}
	resp = doRequestWithHeaders(t, routes, http.MethodPut, "/api/users/"+loginRes.User.ID, `{"role":"operator"}`, bearer(loginRes.Token))
	if resp.Code != http.StatusConflict || !strings.Contains(resp.Body.String(), "USER_LAST_ADMIN_PROTECTED") {
		t.Fatalf("expected last admin demote 409, got %d %s", resp.Code, resp.Body.String())
	}
	resp = doRequestWithHeaders(t, routes, http.MethodDelete, "/api/users/"+loginRes.User.ID, "", bearer(loginRes.Token))
	if resp.Code != http.StatusConflict || !strings.Contains(resp.Body.String(), "USER_SELF_DELETE_FORBIDDEN") {
		t.Fatalf("expected self delete 409, got %d %s", resp.Code, resp.Body.String())
	}

	// 6. Admin creates QA local user; QA cannot access /api/users (403)
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/users", `{"username":"qa.alice","displayName":"Alice QA","role":"qa","password":"QaPassword123!"}`, bearer(loginRes.Token))
	if resp.Code != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", resp.Code, resp.Body.String())
	}
	var qaUser domain.LocalUserView
	if err := json.Unmarshal(resp.Body.Bytes(), &qaUser); err != nil {
		t.Fatal(err)
	}
	// Duplicate username -> 409
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/users", `{"username":"QA.ALICE","displayName":"Dup","role":"qa","password":"QaPassword123!"}`, bearer(loginRes.Token))
	if resp.Code != http.StatusConflict {
		t.Fatalf("expected duplicate user 409, got %d %s", resp.Code, resp.Body.String())
	}

	// QA logs in
	resp = doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"qa.alice","password":"QaPassword123!"}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("qa login failed: %d %s", resp.Code, resp.Body.String())
	}
	var qaLogin struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(resp.Body.Bytes(), &qaLogin)

	// QA denied on GET /api/users
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/users", "", bearer(qaLogin.Token))
	if resp.Code != http.StatusForbidden {
		t.Fatalf("expected qa 403 on /api/users, got %d", resp.Code)
	}

	// 7. QA changes own password -> old token revoked, new token works
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/auth/change-password", `{"currentPassword":"QaPassword123!","newPassword":"QaNewPassword456!"}`, bearer(qaLogin.Token))
	if resp.Code != http.StatusOK {
		t.Fatalf("change password failed: %d %s", resp.Code, resp.Body.String())
	}
	var chRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(resp.Body.Bytes(), &chRes)
	// Old QA token rejected
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(qaLogin.Token))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected old QA token revoked 401, got %d", resp.Code)
	}
	// New QA token accepted
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(chRes.Token))
	if resp.Code != http.StatusOK {
		t.Fatalf("expected new QA token 200, got %d", resp.Code)
	}

	// 8. Admin resets QA password -> active QA session immediately revoked
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/users/"+qaUser.ID+"/reset-password", `{"newPassword":"ResetPass789!","mustChangePassword":true}`, bearer(loginRes.Token))
	if resp.Code != http.StatusOK {
		t.Fatalf("reset password failed: %d %s", resp.Code, resp.Body.String())
	}
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(chRes.Token))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected reset-revoked QA token 401, got %d", resp.Code)
	}

	// 9. Admin disables QA -> login denied
	resp = doRequestWithHeaders(t, routes, http.MethodPut, "/api/users/"+qaUser.ID, `{"enabled":false}`, bearer(loginRes.Token))
	if resp.Code != http.StatusOK {
		t.Fatalf("disable user failed: %d %s", resp.Code, resp.Body.String())
	}
	resp = doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"qa.alice","password":"ResetPass789!"}`)
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected disabled user login 401, got %d", resp.Code)
	}

	// 10. Static token still works alongside local accounts
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/users", "", bearer("static-admin"))
	if resp.Code != http.StatusOK || strings.Contains(resp.Body.String(), "passwordHash") {
		t.Fatalf("expected static-admin /api/users 200 without passwordHash, got %d %s", resp.Code, resp.Body.String())
	}

	// 11. Auth can be enabled WITHOUT static AdminToken and WITHOUT OIDC when local admin exists
	localOnlyCfg := AuthConfig{Enabled: true, SessionHMACKey: "test-session-hmac-secret-key-32-bytes", SessionStore: true}
	if _, err := NewAuthManagerWithLocalAdmin(localOnlyCfg, nil, func() bool { return true }); err != nil {
		t.Fatalf("expected local-admin-only auth enable to succeed, got %v", err)
	}

	// 12. Rate limiter blocks after 10 consecutive failures for a username
	for i := 0; i < loginRateMaxFails; i++ {
		r := doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"brute.target","password":"WrongPassword1!"}`)
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i, r.Code)
		}
	}
	resp = doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"brute.target","password":"WrongPassword1!"}`)
	if resp.Code != http.StatusTooManyRequests || !strings.Contains(resp.Body.String(), "AUTH_RATE_LIMITED") {
		t.Fatalf("expected 429 AUTH_RATE_LIMITED, got %d %s", resp.Code, resp.Body.String())
	}
}
