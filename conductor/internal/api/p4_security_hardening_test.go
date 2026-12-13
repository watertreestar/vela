package api

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func assertSecurityHeaders(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options=nosniff, got %q", got)
	}
	if got := w.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("expected X-Frame-Options=DENY, got %q", got)
	}
	if got := w.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Fatalf("expected Referrer-Policy=strict-origin-when-cross-origin, got %q", got)
	}
}

func TestSecurityHeadersAppliedToNormalAndErrorResponses(t *testing.T) {
	st, _ := newTestServerStore(t)
	handler := NewServerWithOptions(st, nil, nil, ServerOptions{
		Auth:             testAuthConfig(),
		MaxJSONBodyBytes: 64,
	}).Routes()

	cases := []struct {
		name       string
		method     string
		path       string
		body       string
		wantStatus int
	}{
		{name: "ok_health", method: http.MethodGet, path: "/api/health", wantStatus: http.StatusOK},
		{name: "preflight_options", method: http.MethodOptions, path: "/api/health", wantStatus: http.StatusNoContent},
		{name: "unauthorized_401", method: http.MethodGet, path: "/api/products", wantStatus: http.StatusUnauthorized},
		{name: "not_found_404", method: http.MethodGet, path: "/api/does-not-exist", wantStatus: http.StatusNotFound},
		{name: "payload_too_large_413", method: http.MethodPost, path: "/api/products", body: `{"id":"demo","name":"` + strings.Repeat("x", 128) + `"}`, wantStatus: http.StatusRequestEntityTooLarge},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.wantStatus {
				t.Fatalf("expected status %d, got %d: %s", tc.wantStatus, w.Code, w.Body.String())
			}
			assertSecurityHeaders(t, w)
		})
	}
}

func TestCORSHardeningModes(t *testing.T) {
	st, _ := newTestServerStore(t)

	t.Run("same_origin_default_blocks_cross_origin_echo", func(t *testing.T) {
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{}).Routes()
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Header.Set("Origin", "https://external.example.com")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		assertSecurityHeaders(t, w)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no Access-Control-Allow-Origin, got %q", got)
		}
	})

	t.Run("allowlist_exact_match_after_slash_trim_sets_vary", func(t *testing.T) {
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{
			CORSAllowedOrigins: []string{"https://studio.example.com/"},
		}).Routes()

		allowedReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		allowedReq.Header.Set("Origin", "https://studio.example.com")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, allowedReq)
		assertSecurityHeaders(t, w)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://studio.example.com" {
			t.Fatalf("expected matched origin, got %q", got)
		}
		if vary := strings.Join(w.Header().Values("Vary"), ","); !strings.Contains(vary, "Origin") {
			t.Fatalf("expected Vary: Origin, got %v", w.Header().Values("Vary"))
		}

		rejectedReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		rejectedReq.Header.Set("Origin", "https://studio.example.com.evil.test")
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, rejectedReq)
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected non-allowed origin rejected, got %q", got)
		}
	})

	t.Run("wildcard_star", func(t *testing.T) {
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{
			CORSAllowedOrigins: []string{"*"},
		}).Routes()
		req := httptest.NewRequest(http.MethodOptions, "/api/health", nil)
		req.Header.Set("Origin", "http://localhost:5173")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		assertSecurityHeaders(t, w)
		if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("expected 204 and wildcard origin, got %d %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
		}
	})
}

func TestDefaultJSONBodyLimitAndUploadExemption(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.NewJSONStore(dataDir, "")
	if err != nil {
		t.Fatal(err)
	}
	artStore, err := artifact.NewStore(config.Config{
		DataDir:       dataDir,
		APIBaseURL:    "http://api.test",
		ArtifactStore: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := NewServerWithOptions(st, nil, artStore, ServerOptions{
		MaxJSONBodyBytes: 256,
		UploadMaxBytes:   1 << 20,
	}).Routes()

	oversized := `{"id":"demo","name":"` + strings.Repeat("a", 512) + `"}`

	for _, tc := range []struct {
		name          string
		method        string
		path          string
		unknownLength bool
	}{
		{name: "declared_content_length_server_route", method: http.MethodPost, path: "/api/products", unknownLength: false},
		{name: "chunked_unknown_length_server_route", method: http.MethodPost, path: "/api/products", unknownLength: true},
		{name: "chunked_unknown_length_settings_route", method: http.MethodPut, path: "/api/settings/notification-routing", unknownLength: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(oversized))
			req.Header.Set("Content-Type", "application/json")
			if tc.unknownLength {
				req.ContentLength = -1
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			assertSecurityHeaders(t, w)
			if w.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("expected 413, got %d: %s", w.Code, w.Body.String())
			}
			var apiErr domain.APIErrorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &apiErr); err != nil {
				t.Fatalf("expected structured JSON error, got %q (%v)", w.Body.String(), err)
			}
			if apiErr.Error.Code != "REQUEST_BODY_TOO_LARGE" {
				t.Fatalf("expected error code REQUEST_BODY_TOO_LARGE, got %q", apiErr.Error.Code)
			}
		})
	}

	t.Run("invalid_json_within_limit_keeps_400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/products", strings.NewReader(`{"id":`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for malformed JSON under limit, got %d: %s", w.Code, w.Body.String())
		}
		var apiErr domain.APIErrorResponse
		if err := json.Unmarshal(w.Body.Bytes(), &apiErr); err != nil {
			t.Fatal(err)
		}
		if apiErr.Error.Code != "VALIDATION_INVALID_JSON" {
			t.Fatalf("expected VALIDATION_INVALID_JSON, got %q", apiErr.Error.Code)
		}
	})

	t.Run("uploads_route_exempt_from_json_limit", func(t *testing.T) {
		body, contentType := multipartUpload(t, 1024)
		req := httptest.NewRequest(http.MethodPost, "/api/uploads", bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		assertSecurityHeaders(t, w)
		if w.Code != http.StatusCreated {
			t.Fatalf("expected /api/uploads larger than MaxJSONBodyBytes to succeed with 201, got %d: %s", w.Code, w.Body.String())
		}
	})
}

func TestValidateNotificationTargetIPBlocksPrivateAndAllowsPublic(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"127.255.255.254",
		"::1",
		"169.254.169.254",
		"fe80::1",
		"10.0.0.1",
		"172.16.0.1",
		"192.168.1.10",
		"fc00::1",
		"fd12:3456:789a::1",
		"100.64.0.1",
		"0.0.0.0",
		"::",
		"224.0.0.1",
		"::ffff:127.0.0.1",
		"::ffff:169.254.169.254",
	}
	for _, raw := range blocked {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse test IP %q", raw)
		}
		if err := validateNotificationTargetIP(ip); err == nil {
			t.Fatalf("expected IP %s to be blocked by SSRF policy", raw)
		}
	}

	allowed := []string{
		"93.184.216.34",
		"1.1.1.1",
		"2606:2800:220:1:248:1893:25c8:1946",
	}
	for _, raw := range allowed {
		ip := net.ParseIP(raw)
		if ip == nil {
			t.Fatalf("failed to parse test IP %q", raw)
		}
		if err := validateNotificationTargetIP(ip); err != nil {
			t.Fatalf("expected public IP %s to be allowed, got error: %v", raw, err)
		}
	}
}

func TestNotificationSSRFAndRedirectProtection(t *testing.T) {
	notification := domain.Notification{
		ID:        "ntf-ssrf-test",
		Type:      "build.failed",
		Severity:  "error",
		Title:     "Build failed",
		Message:   "SSRF check",
		BuildID:   "build-ssrf",
		ProductID: "lsap",
		CreatedAt: time.Now().UTC(),
	}

	t.Run("default_policy_blocks_loopback_private_metadata_and_ipv6_loopback", func(t *testing.T) {
		var localHits atomic.Int32
		localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			localHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer localSrv.Close()

		targets := []struct {
			name string
			url  string
		}{
			{name: "loopback_127_0_0_1", url: localSrv.URL},
			{name: "metadata_169_254_169_254", url: "http://169.254.169.254/latest/meta-data/"},
			{name: "rfc1918_10_0_0_1", url: "http://10.0.0.1/hook"},
			{name: "ipv6_loopback", url: "http://[::1]:8080/hook"},
		}
		for _, tc := range targets {
			t.Run(tc.name, func(t *testing.T) {
				st, _ := newTestServerStore(t)
				seedSecretRef(t, st, "sr-ssrf", "secret:notify/ssrf", "enabled")
				route := domain.NotificationRoute{
					ID:                "route-" + tc.name,
					Name:              "SSRF test",
					Kind:              "webhook",
					Enabled:           true,
					EndpointSecretRef: "secret:notify/ssrf",
				}
				delivery := seedQueuedDelivery(t, st, "ntd-"+tc.name, route, notification)
				srv := NewServerWithOptions(st, nil, nil, ServerOptions{
					SecretResolver: func(string) (string, error) { return tc.url, nil },
				})

				srv.dispatchNotificationRoute(route, notification, delivery)
				assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "blocked")
			})
		}
		if localHits.Load() != 0 {
			t.Fatalf("blocked loopback server should have received 0 hits, got %d", localHits.Load())
		}
	})

	t.Run("blocks_302_redirect_and_records_failed_delivery", func(t *testing.T) {
		var redirectTargetHits atomic.Int32
		targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			redirectTargetHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer targetSrv.Close()

		redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, targetSrv.URL, http.StatusFound)
		}))
		defer redirectSrv.Close()

		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-redir", "secret:notify/redir", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-redir",
			Name:              "Redirect test",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/redir",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-redir", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver:                   func(string) (string, error) { return redirectSrv.URL, nil },
			NotificationAllowPrivateNetworks: true,
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		assertDeliveryFailed(t, st, delivery.ID, delivery.UpdatedAt, "redirects are not allowed")
		if redirectTargetHits.Load() != 0 {
			t.Fatalf("redirect target must not be contacted, got %d hits", redirectTargetHits.Load())
		}
	})

	t.Run("allowed_hosts_permits_matching_host_port_and_still_blocks_others", func(t *testing.T) {
		var allowedHits, blockedHits atomic.Int32
		allowedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			allowedHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer allowedSrv.Close()

		otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			blockedHits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer otherSrv.Close()

		parsedAllowed, err := url.Parse(allowedSrv.URL)
		if err != nil {
			t.Fatal(err)
		}

		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-allow", "secret:notify/allow", "enabled")
		seedSecretRef(t, st, "sr-other", "secret:notify/other", "enabled")

		allowedRoute := domain.NotificationRoute{
			ID:                "route-allow",
			Name:              "Allowed internal",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/allow",
		}
		otherRoute := domain.NotificationRoute{
			ID:                "route-other",
			Name:              "Other internal",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/other",
		}

		allowedDelivery := seedQueuedDelivery(t, st, "ntd-allow", allowedRoute, notification)
		otherDelivery := seedQueuedDelivery(t, st, "ntd-other", otherRoute, notification)

		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver: func(ref string) (string, error) {
				if ref == "secret:notify/allow" {
					return allowedSrv.URL, nil
				}
				return otherSrv.URL, nil
			},
			NotificationAllowedHosts: []string{parsedAllowed.Host},
		})

		srv.dispatchNotificationRoute(allowedRoute, notification, allowedDelivery)
		gotAllowed, err := st.ReadNotificationDelivery(allowedDelivery.ID)
		if err != nil {
			t.Fatal(err)
		}
		if gotAllowed.Status != "sent" || allowedHits.Load() != 1 {
			t.Fatalf("expected allowed host delivery sent (hits=1), got status=%q err=%q hits=%d", gotAllowed.Status, gotAllowed.Error, allowedHits.Load())
		}

		srv.dispatchNotificationRoute(otherRoute, notification, otherDelivery)
		assertDeliveryFailed(t, st, otherDelivery.ID, otherDelivery.UpdatedAt, "blocked")
		if blockedHits.Load() != 0 {
			t.Fatalf("non-allowlisted local server should have received 0 hits, got %d", blockedHits.Load())
		}
	})

	t.Run("allow_private_networks_permits_loopback", func(t *testing.T) {
		var hits atomic.Int32
		srvHook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer srvHook.Close()

		st, _ := newTestServerStore(t)
		seedSecretRef(t, st, "sr-priv", "secret:notify/priv", "enabled")
		route := domain.NotificationRoute{
			ID:                "route-priv",
			Name:              "Private allowed",
			Kind:              "webhook",
			Enabled:           true,
			EndpointSecretRef: "secret:notify/priv",
		}
		delivery := seedQueuedDelivery(t, st, "ntd-priv", route, notification)
		srv := NewServerWithOptions(st, nil, nil, ServerOptions{
			SecretResolver:                   func(string) (string, error) { return srvHook.URL, nil },
			NotificationAllowPrivateNetworks: true,
		})

		srv.dispatchNotificationRoute(route, notification, delivery)
		got, err := st.ReadNotificationDelivery(delivery.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != "sent" || hits.Load() != 1 {
			t.Fatalf("expected private-allowed delivery sent (hits=1), got status=%q err=%q hits=%d", got.Status, got.Error, hits.Load())
		}
	})
}
