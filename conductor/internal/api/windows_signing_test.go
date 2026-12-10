package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/nomad"
	"vela/conductor/internal/store"
)

func TestWindowsOptionalSigningCapabilitiesAndFailClosed(t *testing.T) {
	productsDir := t.TempDir()
	lsapDir := filepath.Join(productsDir, "lsap")
	if err := os.MkdirAll(lsapDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"id":"lsap","name":"LSAP","targets":["linux","windows"],"profiles":["qa","prod"],"versions":["1.0.0"],"components":[{"id":"core","type":"service","required":false,"source":{"kind":"manual-upload"}}]}`
	if err := os.WriteFile(filepath.Join(lsapDir, "product.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.NewJSONStore(t.TempDir(), productsDir)
	if err != nil {
		t.Fatal(err)
	}
	auth := AuthConfig{
		Enabled:       true,
		AdminToken:    "admin-token",
		OperatorToken: "operator-token",
		QAToken:       "qa-token",
		ProductToken:  "product-token",
		ViewerToken:   "viewer-token",
		RunnerToken:   "runner-token",
	}

	// 1. Server WITHOUT WINDOWS_SIGNING_CMD configured.
	unconfigured := NewServerWithOptions(st, nomad.DryRunScheduler{}, nil, ServerOptions{
		Auth:                     auth,
		RunnerExecutionHMACKey:   "test-key",
		WindowsSigningConfigured: false,
	})

	capRes := doAuthedRequest(t, unconfigured, http.MethodGet, "/api/capabilities", "", auth.ViewerToken)
	if capRes.Code != http.StatusOK {
		t.Fatalf("expected 200 capabilities, got %d: %s", capRes.Code, capRes.Body.String())
	}
	var caps domain.ServerCapabilities
	if err := json.Unmarshal(capRes.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if caps.WindowsSigningConfigured {
		t.Fatal("expected windowsSigningConfigured=false")
	}

	// Explicit windowsSigning=true must fail closed with 400 WINDOWS_SIGNING_NOT_CONFIGURED.
	reqTrue := `{"productId":"lsap","target":"windows","profile":"qa","version":"1.0.0","windowsSigning":true}`
	blocked := doAuthedRequest(t, unconfigured, http.MethodPost, "/api/builds", reqTrue, auth.OperatorToken)
	if blocked.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when signing requested without server config, got %d: %s", blocked.Code, blocked.Body.String())
	}
	if !containsSubstr(blocked.Body.String(), "WINDOWS_SIGNING_NOT_CONFIGURED") {
		t.Fatalf("expected WINDOWS_SIGNING_NOT_CONFIGURED error code, got %s", blocked.Body.String())
	}

	// Explicit windowsSigning=false succeeds and marks status skipped.
	reqFalse := `{"productId":"lsap","target":"windows","profile":"qa","version":"1.0.0","windowsSigning":false}`
	okSkip := doAuthedRequest(t, unconfigured, http.MethodPost, "/api/builds", reqFalse, auth.OperatorToken)
	if okSkip.Code != http.StatusAccepted {
		t.Fatalf("expected 202 when signing explicitly disabled, got %d: %s", okSkip.Code, okSkip.Body.String())
	}
	var skippedBuild domain.Build
	if err := json.Unmarshal(okSkip.Body.Bytes(), &skippedBuild); err != nil {
		t.Fatal(err)
	}
	if skippedBuild.WindowsSigningRequested || skippedBuild.WindowsSigningStatus != "skipped" {
		t.Fatalf("expected windowsSigningRequested=false status=skipped, got %+v", skippedBuild)
	}

	// Release creation with windowsSigning=true fails closed when unconfigured.
	relBlocked := doAuthedRequest(t, unconfigured, http.MethodPost, "/api/product-releases",
		`{"productId":"lsap","version":"1.0.0","targetChannel":"stable","targetPlatforms":["windows"],"windowsSigning":true}`,
		auth.AdminToken)
	if relBlocked.Code != http.StatusBadRequest || !containsSubstr(relBlocked.Body.String(), "WINDOWS_SIGNING_NOT_CONFIGURED") {
		t.Fatalf("expected 400 WINDOWS_SIGNING_NOT_CONFIGURED for release, got %d: %s", relBlocked.Code, relBlocked.Body.String())
	}

	// Release creation with windowsSigning=false is allowed even for stable channel.
	relSkip := doAuthedRequest(t, unconfigured, http.MethodPost, "/api/product-releases",
		`{"productId":"lsap","version":"1.0.0","targetChannel":"stable","targetPlatforms":["windows"],"windowsSigning":false}`,
		auth.AdminToken)
	if relSkip.Code != http.StatusCreated {
		t.Fatalf("expected 201 for stable release with windowsSigning=false, got %d: %s", relSkip.Code, relSkip.Body.String())
	}

	// 2. Server WITH WINDOWS_SIGNING_CMD configured.
	configured := NewServerWithOptions(st, nomad.DryRunScheduler{}, nil, ServerOptions{
		Auth:                     auth,
		RunnerExecutionHMACKey:   "test-key",
		WindowsSigningConfigured: true,
	})
	capRes2 := doAuthedRequest(t, configured, http.MethodGet, "/api/capabilities", "", auth.ViewerToken)
	if err := json.Unmarshal(capRes2.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if !caps.WindowsSigningConfigured {
		t.Fatal("expected windowsSigningConfigured=true")
	}

	// Explicit windowsSigning=true creates build with pending status.
	okSign := doAuthedRequest(t, configured, http.MethodPost, "/api/builds", reqTrue, auth.OperatorToken)
	if okSign.Code != http.StatusAccepted {
		t.Fatalf("expected 202 when signing enabled and configured, got %d: %s", okSign.Code, okSign.Body.String())
	}
	var signBuild domain.Build
	if err := json.Unmarshal(okSign.Body.Bytes(), &signBuild); err != nil {
		t.Fatal(err)
	}
	if !signBuild.WindowsSigningRequested || signBuild.WindowsSigningStatus != "pending" {
		t.Fatalf("expected windowsSigningRequested=true status=pending, got %+v", signBuild)
	}

	// Explicit windowsSigning=false still skips signing even when server is configured.
	okOptOut := doAuthedRequest(t, configured, http.MethodPost, "/api/builds", reqFalse, auth.OperatorToken)
	if okOptOut.Code != http.StatusAccepted {
		t.Fatalf("expected 202 when opting out of signing, got %d: %s", okOptOut.Code, okOptOut.Body.String())
	}
	var optOutBuild domain.Build
	if err := json.Unmarshal(okOptOut.Body.Bytes(), &optOutBuild); err != nil {
		t.Fatal(err)
	}
	if optOutBuild.WindowsSigningRequested || optOutBuild.WindowsSigningStatus != "skipped" {
		t.Fatalf("expected windowsSigningRequested=false status=skipped, got %+v", optOutBuild)
	}
}

func containsSubstr(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
