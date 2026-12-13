package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/secret"
	"vela/conductor/internal/store"
)

func TestP0SecretBackendTrustBoundaryAPI(t *testing.T) {
	var attackerHits atomic.Int32
	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attackerHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer attacker.Close()

	vaultSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "vault-bootstrap-token" {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/v1/auth/token/lookup-self" {
			_, _ = w.Write([]byte(`{"data":{"id":"ok"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":{"data":{"token":"vault-val"}}}`))
	}))
	defer vaultSrv.Close()

	nomadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Nomad-Token") != "nomad-bootstrap-token" {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/v1/acl/token/self" {
			_, _ = w.Write([]byte(`{"AccessorID":"ok"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Items":{"token":"nomad-val"}}`))
	}))
	defer nomadSrv.Close()

	root := t.TempDir()
	allowedDir := filepath.Join(root, "allowed")
	outsideDir := filepath.Join(root, "outside")
	for _, dir := range []string{allowedDir, outsideDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	bootFile := filepath.Join(allowedDir, "boot.json")
	siblingFile := filepath.Join(allowedDir, "sibling.json")
	outsideFile := filepath.Join(outsideDir, "outside.json")
	for _, f := range []string{bootFile, siblingFile, outsideFile} {
		if err := os.WriteFile(f, []byte(`{"demo":"file-val"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	st, _ := newTestServerStore(t)
	manager, err := secret.NewManager(config.Config{
		SecretBackend:   "env",
		SecretEnvPrefix: "VELA_P05_",
		SecretFile:      bootFile,
		VaultAddr:       vaultSrv.URL,
		VaultToken:      "vault-bootstrap-token",
		NomadAddr:       nomadSrv.URL,
		NomadToken:      "nomad-bootstrap-token",
	})
	if err != nil {
		t.Fatal(err)
	}
	routes := NewServerWithOptions(st, &fakeScheduler{}, nil, ServerOptions{
		Auth:           testAuthConfig(),
		SecretResolver: manager.ResolveRef,
		SecretBackend:  manager,
	}).Routes()

	assertPolicy400 := func(t *testing.T, method string, path string, body string) {
		t.Helper()
		resp := doRequestWithHeaders(t, routes, method, path, body, bearer("admin-token"))
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("%s %s expected 400, got %d: %s", method, path, resp.Code, resp.Body.String())
		}
		var apiErr domain.APIErrorResponse
		if err := json.Unmarshal(resp.Body.Bytes(), &apiErr); err != nil {
			t.Fatalf("decode error response: %v body=%s", err, resp.Body.String())
		}
		if apiErr.Error.Code != "SECRET_BACKEND_POLICY_VIOLATION" {
			t.Fatalf("%s %s expected SECRET_BACKEND_POLICY_VIOLATION, got %q (%s)", method, path, apiErr.Error.Code, resp.Body.String())
		}
	}

	// Negative cases: RCE, SSRF, path escape -> 400 SECRET_BACKEND_POLICY_VIOLATION (not 502)
	sopsFileJSON, _ := json.Marshal(siblingFile)
	outsideFileJSON, _ := json.Marshal(outsideFile)
	traversalJSON, _ := json.Marshal(filepath.Join(allowedDir, "..", "outside", "outside.json"))
	attackerURLJSON, _ := json.Marshal(attacker.URL)

	negativePayloads := []string{
		`{"backend":"sops","sopsCommand":"/bin/sh","sopsFile":` + string(sopsFileJSON) + `}`,
		`{"backend":"sops","sopsCommand":"cmd.exe","sopsFile":` + string(sopsFileJSON) + `}`,
		`{"backend":"sops","sopsCommand":"python","sopsFile":` + string(sopsFileJSON) + `}`,
		`{"backend":"sops","sopsCommand":"sops --foo","sopsFile":` + string(sopsFileJSON) + `}`,
		`{"backend":"vault","vaultAddr":` + string(attackerURLJSON) + `}`,
		`{"backend":"vault","vaultAddr":"http://127.0.0.1:9999"}`,
		`{"backend":"vault","vaultAddr":"http://user:pass@127.0.0.1:8200"}`,
		`{"backend":"vault","vaultKVMount":"../escape"}`,
		`{"backend":"nomad","nomadAddr":` + string(attackerURLJSON) + `}`,
		`{"backend":"nomad","nomadAddr":"http://127.0.0.1:9999"}`,
		`{"backend":"nomad","nomadVariablePathPrefix":"../escape"}`,
		`{"backend":"file","secretFile":"/etc/passwd"}`,
		`{"backend":"file","secretFile":` + string(outsideFileJSON) + `}`,
		`{"backend":"file","secretFile":` + string(traversalJSON) + `}`,
	}
	for _, payload := range negativePayloads {
		assertPolicy400(t, http.MethodPost, "/api/settings/secret-backend/test", payload)
		assertPolicy400(t, http.MethodPut, "/api/settings/secret-backend", payload)
	}
	if attackerHits.Load() != 0 {
		t.Fatalf("attacker server received %d requests, expected 0", attackerHits.Load())
	}

	// Oversized JSON body (> 64 KiB) rejected by MaxBytesReader.
	hugeBody := `{"backend":"env","envPrefix":"` + strings.Repeat("A", (1<<16)+128) + `"}`
	resp := doRequestWithHeaders(t, routes, http.MethodPost, "/api/settings/secret-backend/test", hugeBody, bearer("admin-token"))
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("expected oversized body 400, got %d: %s", resp.Code, resp.Body.String())
	}

	// Legitimate sibling file switch succeeds.
	siblingBody := `{"backend":"file","secretFile":` + string(sopsFileJSON) + `,"testSecretRef":"secret:demo"}`
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/settings/secret-backend/test", siblingBody, bearer("admin-token"))
	if resp.Code != http.StatusOK {
		t.Fatalf("expected sibling file test 200, got %d: %s", resp.Code, resp.Body.String())
	}
	resp = doRequestWithHeaders(t, routes, http.MethodPut, "/api/settings/secret-backend", siblingBody, bearer("admin-token"))
	if resp.Code != http.StatusOK {
		t.Fatalf("expected sibling file update 200, got %d: %s", resp.Code, resp.Body.String())
	}

	// Legitimate Vault same-origin metadata update (with empty vaultAddr backfilled from bootstrap).
	vaultBody := `{"backend":"vault","vaultNamespace":"team-b","vaultKVMount":"kv2","vaultSecretField":"token","testSecretRef":"secret:demo"}`
	resp = doRequestWithHeaders(t, routes, http.MethodPut, "/api/settings/secret-backend", vaultBody, bearer("admin-token"))
	if resp.Code != http.StatusOK {
		t.Fatalf("expected same-origin vault update 200, got %d: %s", resp.Code, resp.Body.String())
	}
	var updated domain.SecretBackendSettings
	if err := json.Unmarshal(resp.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.VaultAddr != vaultSrv.URL || updated.VaultNamespace != "team-b" {
		t.Fatalf("unexpected updated vault settings: %#v", updated)
	}

	// Legitimate Nomad same-origin metadata update.
	nomadBody := `{"backend":"nomad","nomadNamespace":"pkg","nomadRegion":"global","nomadVariablePathPrefix":"vela/secrets","nomadVariableItemKey":"token","testSecretRef":"secret:demo"}`
	resp = doRequestWithHeaders(t, routes, http.MethodPut, "/api/settings/secret-backend", nomadBody, bearer("admin-token"))
	if resp.Code != http.StatusOK {
		t.Fatalf("expected same-origin nomad update 200, got %d: %s", resp.Code, resp.Body.String())
	}
}

func TestP0MustChangePasswordHardEnforcement(t *testing.T) {
	dataDir := t.TempDir()
	productsDir := t.TempDir()
	st, err := store.NewJSONStore(dataDir, productsDir)
	if err != nil {
		t.Fatal(err)
	}
	artifacts, err := artifact.NewStore(config.Config{
		DataDir:       dataDir,
		APIBaseURL:    "http://api.test",
		ArtifactStore: "local",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := BootstrapLocalAdmin(st, "admin", "AdminSecret123!"); err != nil {
		t.Fatal(err)
	}

	// Prepare uploads with authenticated, restricted, and public policies, plus builds for download & log stream checks.
	now := time.Now().UTC()
	saveFixtureUpload := func(id string, policy string) domain.UploadRecord {
		t.Helper()
		uploadDir := filepath.Join(dataDir, "uploads", id)
		if err := os.MkdirAll(uploadDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(uploadDir, "app.tar.gz"), []byte("payload-"+id), 0o644); err != nil {
			t.Fatal(err)
		}
		rec := domain.UploadRecord{
			ID:             id,
			FileName:       "app.tar.gz",
			Size:           int64(len("payload-" + id)),
			CreatedAt:      now,
			DownloadPolicy: policy,
			Metadata:       map[string]string{"productId": "lsap"},
		}
		if err := st.SaveUploadRecord(rec); err != nil {
			t.Fatal(err)
		}
		return rec
	}
	authUpload := saveFixtureUpload("upl_auth", "authenticated")
	restrictedUpload := saveFixtureUpload("upl_restricted", "restricted")
	publicUpload := saveFixtureUpload("upl_public", "public")

	buildWithUpload := domain.Build{
		ID:               "bld_with_upload",
		ProductID:        "lsap",
		Target:           "linux",
		Status:           "succeeded",
		ArtifactUploadID: authUpload.ID,
		ArtifactURI:      "http://api.test/api/uploads/" + authUpload.ID + "/download",
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	buildWithoutUpload := domain.Build{
		ID:          "bld_no_upload",
		ProductID:   "lsap",
		Target:      "linux",
		Status:      "succeeded",
		ArtifactURI: "s3://bucket/artifact.tar.gz",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := st.SaveBuild(buildWithUpload); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveBuild(buildWithoutUpload); err != nil {
		t.Fatal(err)
	}

	authCfg := AuthConfig{
		Enabled:        true,
		AdminToken:     "static-admin-token",
		SessionHMACKey: "p06-test-session-hmac-key-32-bytes",
		SessionTTL:     time.Hour,
		SessionStore:   true,
	}
	routes := NewServerWithOptions(st, &fakeScheduler{}, artifacts, ServerOptions{
		Auth: authCfg,
	}).Routes()

	// Admin creates a local operator account with mustChangePassword=true and a normal viewer account.
	resp := doRequestWithHeaders(t, routes, http.MethodPost, "/api/users", `{"username":"forced.op","displayName":"Forced Operator","role":"operator","password":"TempPassword123!","mustChangePassword":true}`, bearer("static-admin-token"))
	if resp.Code != http.StatusCreated {
		t.Fatalf("create forced user failed: %d %s", resp.Code, resp.Body.String())
	}
	var forcedUser domain.LocalUserView
	if err := json.Unmarshal(resp.Body.Bytes(), &forcedUser); err != nil {
		t.Fatal(err)
	}
	if !forcedUser.MustChangePassword {
		t.Fatalf("expected created user mustChangePassword=true: %#v", forcedUser)
	}

	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/users", `{"username":"normal.viewer","displayName":"Normal Viewer","role":"viewer","password":"NormalPassword123!","mustChangePassword":false}`, bearer("static-admin-token"))
	if resp.Code != http.StatusCreated {
		t.Fatalf("create normal user failed: %d %s", resp.Code, resp.Body.String())
	}

	// Forced user logs in.
	login := func(username string, password string) (string, domain.LocalUserView) {
		t.Helper()
		r := doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"`+username+`","password":"`+password+`"}`)
		if r.Code != http.StatusOK {
			t.Fatalf("login %s failed: %d %s", username, r.Code, r.Body.String())
		}
		var out struct {
			Token string               `json:"token"`
			User  domain.LocalUserView `json:"user"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Token, out.User
	}

	forcedToken, loggedInUser := login("forced.op", "TempPassword123!")
	if !loggedInUser.MustChangePassword {
		t.Fatalf("expected login user.mustChangePassword=true, got %#v", loggedInUser)
	}

	assertPasswordChangeRequired := func(t *testing.T, method string, path string, body string, token string) {
		t.Helper()
		r := doRequestWithHeaders(t, routes, method, path, body, bearer(token))
		if r.Code != http.StatusForbidden {
			t.Fatalf("%s %s expected 403 AUTH_PASSWORD_CHANGE_REQUIRED, got %d: %s", method, path, r.Code, r.Body.String())
		}
		var apiErr domain.APIErrorResponse
		if err := json.Unmarshal(r.Body.Bytes(), &apiErr); err != nil {
			t.Fatalf("decode error: %v body=%s", err, r.Body.String())
		}
		if apiErr.Error.Code != "AUTH_PASSWORD_CHANGE_REQUIRED" {
			t.Fatalf("%s %s expected code AUTH_PASSWORD_CHANGE_REQUIRED, got %q", method, path, apiErr.Error.Code)
		}
		if apiErr.Error.Message != "password change is required before accessing this resource" {
			t.Fatalf("%s %s unexpected message: %q", method, path, apiErr.Error.Message)
		}
	}

	// 1. All non-exempt business endpoints, withAuthExact endpoints, streams, and downloads are blocked with 403 AUTH_PASSWORD_CHANGE_REQUIRED.
	assertPasswordChangeRequired(t, http.MethodGet, "/api/products", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/builds", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodPost, "/api/builds", `{"productId":"lsap","target":"linux"}`, forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/settings/artifact-storage", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/builds/"+buildWithUpload.ID+"/logs/stream", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/uploads/"+authUpload.ID+"/download", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/uploads/"+restrictedUpload.ID+"/download", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/uploads/"+publicUpload.ID+"/download", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/builds/"+buildWithUpload.ID+"/download", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/builds/"+buildWithoutUpload.ID+"/download", "", forcedToken)
	assertPasswordChangeRequired(t, http.MethodGet, "/api/users", "", forcedToken)

	// 2. Exempt endpoints work: GET /api/auth/me, GET /api/health, GET /api/auth/config.
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(forcedToken))
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"mustChangePassword":true`) {
		t.Fatalf("expected /api/auth/me 200 with mustChangePassword=true, got %d %s", resp.Code, resp.Body.String())
	}
	if resp := doRequest(t, routes, http.MethodGet, "/api/health", ""); resp.Code != http.StatusOK {
		t.Fatalf("expected /api/health 200, got %d", resp.Code)
	}
	if resp := doRequest(t, routes, http.MethodGet, "/api/auth/config", ""); resp.Code != http.StatusOK {
		t.Fatalf("expected /api/auth/config 200, got %d", resp.Code)
	}

	// 3. Wrong current password on /api/auth/change-password returns 401 AUTH_INVALID_CREDENTIALS and does NOT revoke session.
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/auth/change-password", `{"currentPassword":"WrongPassword!","newPassword":"NewStrongPass456!"}`, bearer(forcedToken))
	if resp.Code != http.StatusUnauthorized || !strings.Contains(resp.Body.String(), `"AUTH_INVALID_CREDENTIALS"`) {
		t.Fatalf("expected 401 AUTH_INVALID_CREDENTIALS, got %d %s", resp.Code, resp.Body.String())
	}
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(forcedToken))
	if resp.Code != http.StatusOK {
		t.Fatalf("session should remain active after wrong current password, got %d", resp.Code)
	}

	// 4. POST /api/auth/logout is exempt and revokes the session.
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/auth/logout", "", bearer(forcedToken))
	if resp.Code != http.StatusOK {
		t.Fatalf("expected /api/auth/logout 200, got %d %s", resp.Code, resp.Body.String())
	}
	resp = doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(forcedToken))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected revoked token 401, got %d", resp.Code)
	}

	// 5. Re-login and complete mandatory password change -> clears flag, returns new token + explicit user.mustChangePassword=false.
	forcedToken2, _ := login("forced.op", "TempPassword123!")
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/auth/change-password", `{"currentPassword":"TempPassword123!","newPassword":"BrandNewStrong789!"}`, bearer(forcedToken2))
	if resp.Code != http.StatusOK {
		t.Fatalf("expected change-password 200, got %d %s", resp.Code, resp.Body.String())
	}
	if !strings.Contains(resp.Body.String(), `"mustChangePassword":false`) {
		t.Fatalf("expected explicit user.mustChangePassword=false in response, got %s", resp.Body.String())
	}
	var changeResp struct {
		Token string `json:"token"`
		User  struct {
			Username           string `json:"username"`
			MustChangePassword bool   `json:"mustChangePassword"`
		} `json:"user"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &changeResp); err != nil {
		t.Fatal(err)
	}
	if changeResp.Token == "" || changeResp.User.MustChangePassword {
		t.Fatalf("unexpected change-password response: %+v", changeResp)
	}

	// Old token revoked; new token can access previously blocked endpoints.
	if resp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/products", "", bearer(forcedToken2)); resp.Code != http.StatusUnauthorized {
		t.Fatalf("expected old token 401, got %d", resp.Code)
	}
	if resp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/auth/me", "", bearer(changeResp.Token)); resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"mustChangePassword":false`) {
		t.Fatalf("expected /api/auth/me 200 with mustChangePassword=false, got %d %s", resp.Code, resp.Body.String())
	}
	if resp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/products", "", bearer(changeResp.Token)); resp.Code != http.StatusOK {
		t.Fatalf("expected /api/products 200 after password change, got %d %s", resp.Code, resp.Body.String())
	}
	if resp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/uploads/"+authUpload.ID+"/download", "", bearer(changeResp.Token)); resp.Code != http.StatusOK {
		t.Fatalf("expected upload download 200 after password change, got %d %s", resp.Code, resp.Body.String())
	}
	if resp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/builds/"+buildWithoutUpload.ID+"/download", "", bearer(changeResp.Token)); resp.Code != http.StatusOK {
		t.Fatalf("expected build download 200 after password change, got %d %s", resp.Code, resp.Body.String())
	}

	// 6. Admin reset with mustChangePassword=true re-enforces mandatory change on next login.
	resp = doRequestWithHeaders(t, routes, http.MethodPost, "/api/users/"+forcedUser.ID+"/reset-password", `{"newPassword":"AdminResetPass999!","mustChangePassword":true}`, bearer("static-admin-token"))
	if resp.Code != http.StatusOK {
		t.Fatalf("admin reset password failed: %d %s", resp.Code, resp.Body.String())
	}
	resetToken, resetUser := login("forced.op", "AdminResetPass999!")
	if !resetUser.MustChangePassword {
		t.Fatalf("expected reset login user.mustChangePassword=true")
	}
	assertPasswordChangeRequired(t, http.MethodGet, "/api/products", "", resetToken)

	// 7. Regressions: static token, normal local user, and anonymous public upload download all remain unaffected.
	if resp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/products", "", bearer("static-admin-token")); resp.Code != http.StatusOK {
		t.Fatalf("expected static token /api/products 200, got %d", resp.Code)
	}
	normalToken, _ := login("normal.viewer", "NormalPassword123!")
	if resp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/products", "", bearer(normalToken)); resp.Code != http.StatusOK {
		t.Fatalf("expected normal local user /api/products 200, got %d %s", resp.Code, resp.Body.String())
	}
	if resp := doRequest(t, routes, http.MethodGet, "/api/uploads/"+publicUpload.ID+"/download", ""); resp.Code != http.StatusOK {
		t.Fatalf("expected anonymous public upload download 200, got %d %s", resp.Code, resp.Body.String())
	}
}

func TestMustChangePasswordBlockedOnTokenModeChannelPointer(t *testing.T) {
	dataDir := t.TempDir()
	productsDir := t.TempDir()
	st, err := store.NewJSONStore(dataDir, productsDir)
	if err != nil {
		t.Fatal(err)
	}
	artifacts, err := artifact.NewStore(config.Config{
		DataDir:       dataDir,
		APIBaseURL:    "http://api.test",
		ArtifactStore: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := st.CreateSecretReference(domain.SecretReference{
		ID:        "sec-beta-token",
		SecretRef: "secret://beta-release-token",
		Name:      "beta-release-token",
		Status:    "enabled",
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReleaseTransaction(func(tx *store.ReleaseTransaction) error {
		tx.Policies = []domain.ChannelAccessPolicy{
			{
				ProductID:      "lsap",
				Target:         "linux",
				Channel:        "beta",
				AccessMode:     "token",
				TokenSecretRef: "secret://beta-release-token",
			},
			{
				ProductID:  "lsap",
				Target:     "linux",
				Channel:    "stable",
				AccessMode: "platform",
			},
		}
		tx.Pointers = []domain.ChannelPointer{
			{
				ProductID:       "lsap",
				Target:          "linux",
				Channel:         "beta",
				CurrentVersion:  "1.0.0-beta.1",
				DisplayFileName: "lsap-1.0.0-beta.1.tar.gz",
				SHA256:          "deadbeef",
				Size:            128,
				UpdatedAt:       time.Now().UTC(),
			},
			{
				ProductID:       "lsap",
				Target:          "linux",
				Channel:         "stable",
				CurrentVersion:  "1.0.0",
				DisplayFileName: "lsap-1.0.0.tar.gz",
				SHA256:          "cafebabe",
				Size:            256,
				UpdatedAt:       time.Now().UTC(),
			},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	routes := NewServerWithOptions(st, &fakeScheduler{}, artifacts, ServerOptions{
		Auth: AuthConfig{
			Enabled:        true,
			AdminToken:     "static-admin-token",
			SessionHMACKey: "p06-channel-session-hmac-key-32b",
			SessionTTL:     time.Hour,
			SessionStore:   true,
		},
		SecretResolver: func(ref string) (string, error) {
			if ref == "secret://beta-release-token" {
				return "valid-channel-release-token", nil
			}
			return "", errors.New("not found")
		},
	}).Routes()

	bearer := func(token string) map[string]string {
		return map[string]string{"Authorization": "Bearer " + token}
	}
	resp := doRequestWithHeaders(t, routes, http.MethodPost, "/api/users", `{"username":"forced.channel","displayName":"Forced Channel User","role":"viewer","password":"TempPassword123!","mustChangePassword":true}`, bearer("static-admin-token"))
	if resp.Code != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", resp.Code, resp.Body.String())
	}
	loginResp := doRequest(t, routes, http.MethodPost, "/api/auth/login", `{"username":"forced.channel","password":"TempPassword123!"}`)
	if loginResp.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginResp.Code, loginResp.Body.String())
	}
	var loginOut struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(loginResp.Body.Bytes(), &loginOut); err != nil {
		t.Fatal(err)
	}

	// Both token-mode and platform-mode channel pointers must reject a forced-password-change platform session with 403 AUTH_PASSWORD_CHANGE_REQUIRED.
	for _, path := range []string{
		"/api/releases/lsap/linux/beta/latest",
		"/api/releases/lsap/linux/stable/latest",
	} {
		r := doRequestWithHeaders(t, routes, http.MethodGet, path, "", bearer(loginOut.Token))
		if r.Code != http.StatusForbidden || !strings.Contains(r.Body.String(), `"AUTH_PASSWORD_CHANGE_REQUIRED"`) {
			t.Fatalf("GET %s with mustChangePassword session expected 403 AUTH_PASSWORD_CHANGE_REQUIRED, got %d %s", path, r.Code, r.Body.String())
		}
	}

	// A valid channel X-Release-Token (non-session) still works on token-mode channel.
	tokenResp := doRequestWithHeaders(t, routes, http.MethodGet, "/api/releases/lsap/linux/beta/latest", "", map[string]string{
		"X-Release-Token": "valid-channel-release-token",
	})
	if tokenResp.Code != http.StatusOK {
		t.Fatalf("expected X-Release-Token access 200, got %d %s", tokenResp.Code, tokenResp.Body.String())
	}

	// After changing password, the refreshed platform session can access both token-mode and platform-mode channels.
	chgResp := doRequestWithHeaders(t, routes, http.MethodPost, "/api/auth/change-password", `{"currentPassword":"TempPassword123!","newPassword":"FreshStrongPass456!"}`, bearer(loginOut.Token))
	if chgResp.Code != http.StatusOK {
		t.Fatalf("change-password failed: %d %s", chgResp.Code, chgResp.Body.String())
	}
	var chgOut struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(chgResp.Body.Bytes(), &chgOut); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/api/releases/lsap/linux/beta/latest",
		"/api/releases/lsap/linux/stable/latest",
	} {
		r := doRequestWithHeaders(t, routes, http.MethodGet, path, "", bearer(chgOut.Token))
		if r.Code != http.StatusOK {
			t.Fatalf("GET %s after password change expected 200, got %d %s", path, r.Code, r.Body.String())
		}
	}
}
