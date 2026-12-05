package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCORSAllowsAuthenticatedReleaseAndRegistryMutations(t *testing.T) {
	st := releaseTestStore(t)
	handler := NewServerWithAuth(st, nil, nil, testAuthConfig()).Routes()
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
