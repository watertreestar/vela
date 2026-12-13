package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCORSAllowsAuthenticatedReleaseAndRegistryMutations(t *testing.T) {
	st := releaseTestStore(t)
	handler := NewServerWithOptions(st, nil, nil, ServerOptions{
		Auth:               testAuthConfig(),
		CORSAllowedOrigins: []string{"*"},
	}).Routes()
	for _, item := range []struct{ method, path, headers string }{
		{http.MethodPatch, "/api/product-releases/example/notes", "authorization,content-type"},
		{http.MethodDelete, "/api/product-releases/example/bind-build/linux", "authorization,content-type"},
		{http.MethodDelete, "/api/oci-registries/example", "authorization"},
		{http.MethodGet, "/api/releases/p/linux/beta/latest", "x-release-token"},
	} {
		t.Run(item.method+item.path, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodOptions, item.path, nil)
			r.Header.Set("Origin", "http://localhost:5173")
			r.Header.Set("Access-Control-Request-Method", item.method)
			r.Header.Set("Access-Control-Request-Headers", item.headers)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
				t.Fatalf("browser preflight rejected: %d %+v", w.Code, w.Header())
			}
			allowedMethods := "," + w.Header().Get("Access-Control-Allow-Methods") + ","
			if !strings.Contains(allowedMethods, ","+item.method+",") {
				t.Fatalf("browser cannot execute %s: %s", item.method, allowedMethods)
			}
			allowedHeaders := "," + strings.ToLower(w.Header().Get("Access-Control-Allow-Headers")) + ","
			for _, header := range strings.Split(item.headers, ",") {
				if !strings.Contains(allowedHeaders, ","+header+",") {
					t.Fatalf("browser cannot send %s: %s", header, allowedHeaders)
				}
			}
		})
	}
}

func TestCORSPolicyAllowlistAndSameOriginDefault(t *testing.T) {
	st := releaseTestStore(t)

	t.Run("empty_allowlist_same_origin_only", func(t *testing.T) {
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{}).Routes()
		preflight := httptest.NewRequest(http.MethodOptions, "/api/health", nil)
		preflight.Header.Set("Origin", "https://studio.example.com")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, preflight)
		if w.Code != http.StatusNoContent {
			t.Fatalf("expected 204 for OPTIONS, got %d", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected empty Access-Control-Allow-Origin for same-origin default, got %q", got)
		}

		getReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		getReq.Header.Set("Origin", "https://studio.example.com")
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, getReq)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 for GET /api/health, got %d", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected empty Access-Control-Allow-Origin for GET, got %q", got)
		}
	})

	t.Run("allowlist_matches_and_sets_vary_origin", func(t *testing.T) {
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{
			CORSAllowedOrigins: []string{"https://studio.example.com/", "https://ops.example.com:8443"},
		}).Routes()

		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Header.Set("Origin", "https://studio.example.com")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://studio.example.com" {
			t.Fatalf("expected echoed allowed origin, got %q", got)
		}
		if vary := strings.Join(w.Header().Values("Vary"), ","); !strings.Contains(vary, "Origin") {
			t.Fatalf("expected Vary: Origin header, got %v", w.Header().Values("Vary"))
		}

		// Non-allowed origin must not receive Access-Control-Allow-Origin.
		rejected := httptest.NewRequest(http.MethodOptions, "/api/health", nil)
		rejected.Header.Set("Origin", "https://evil.example.com")
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, rejected)
		if w.Code != http.StatusNoContent {
			t.Fatalf("expected 204 for rejected preflight, got %d", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Fatalf("expected no Access-Control-Allow-Origin for non-allowed origin, got %q", got)
		}
	})

	t.Run("wildcard_allows_any_origin", func(t *testing.T) {
		handler := NewServerWithOptions(st, nil, nil, ServerOptions{
			CORSAllowedOrigins: []string{"*"},
		}).Routes()

		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		req.Header.Set("Origin", "https://any.example.com")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Fatalf("expected Access-Control-Allow-Origin=*, got %q", got)
		}
	})
}
