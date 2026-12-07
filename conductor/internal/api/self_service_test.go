package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"vela/conductor/internal/domain"
	"vela/conductor/internal/store"
)

func doAuthedRequest(t *testing.T, server Server, method string, path string, body string, token string) *httptest.ResponseRecorder {
	t.Helper()
	return doRequestWithHeaders(t, server.Routes(), method, path, body, map[string]string{
		"Authorization": "Bearer " + token,
	})
}

func TestComponentBuildPolicyManagedCRUDAndFallback(t *testing.T) {
	st, err := store.NewJSONStore(t.TempDir(), t.TempDir())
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
	}
	server := NewServerWithOptions(st, &fakeScheduler{}, nil, ServerOptions{
		Auth: auth,
		GitLabAutomationRules: []GitLabAutomationRule{
			{
				ProviderID:   "boot-gitlab",
				Project:      "group/boot",
				Refs:         []string{"main"},
				AllowTrigger: true,
				ComponentIDs: []string{"core"},
				Platforms:    []string{"linux"},
				VariableKeys: []string{"MODE"},
			},
		},
	})

	// 1. Before any managed write, GET falls back to bootstrap rules.
	res := doAuthedRequest(t, server, http.MethodGet, "/api/component-build-policy", "", auth.ViewerToken)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200 bootstrap policy, got %d: %s", res.Code, res.Body.String())
	}
	if res.Header().Get("X-Vela-Policy-Origin") != "bootstrap" {
		t.Fatalf("expected bootstrap origin header, got %q", res.Header().Get("X-Vela-Policy-Origin"))
	}
	var got []domain.ComponentBuildPolicy
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0].ProviderID != "boot-gitlab" {
		t.Fatalf("unexpected bootstrap policies: %+v %v", got, err)
	}

	// 2. Non-admin roles cannot update policies.
	body := `[{"providerId":"corp","project":"platform/engine","refs":["main","release/*"],"componentIds":["engine"],"platforms":["linux","windows"],"variableKeys":["PROFILE"]}]`
	for _, token := range []string{auth.OperatorToken, auth.QAToken, auth.ProductToken, auth.ViewerToken} {
		denied := doAuthedRequest(t, server, http.MethodPut, "/api/component-build-policy", body, token)
		if denied.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for non-admin PUT, got %d", denied.Code)
		}
	}

	// 3. Invalid glob and reserved variable prefixes are rejected.
	for _, bad := range []string{
		`[{"providerId":"corp","project":"p","refs":["["],"componentIds":["a"],"platforms":["linux"]}]`,
		`[{"providerId":"corp","project":"p","refs":["main"],"componentIds":["a"],"platforms":["linux"],"variableKeys":["VELA_SECRET"]}]`,
		`[{"providerId":"corp","project":"p","refs":["main"],"componentIds":["a"],"platforms":["linux"],"variableKeys":["CI_JOB_TOKEN"]}]`,
		`[{"providerId":"","project":"p","refs":["main"],"componentIds":["a"],"platforms":["linux"]}]`,
	} {
		invalid := doAuthedRequest(t, server, http.MethodPut, "/api/component-build-policy", bad, auth.AdminToken)
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid policy %s, got %d: %s", bad, invalid.Code, invalid.Body.String())
		}
	}

	// 4. Admin saves managed policies; GET now returns managed policies and persists across restarts.
	saved := doAuthedRequest(t, server, http.MethodPut, "/api/component-build-policy", body, auth.AdminToken)
	if saved.Code != http.StatusOK {
		t.Fatalf("expected 200 saving managed policy, got %d: %s", saved.Code, saved.Body.String())
	}
	if saved.Header().Get("X-Vela-Policy-Origin") != "managed" {
		t.Fatalf("expected managed origin header, got %q", saved.Header().Get("X-Vela-Policy-Origin"))
	}
	res = doAuthedRequest(t, server, http.MethodGet, "/api/component-build-policy", "", auth.QAToken)
	if res.Code != http.StatusOK || res.Header().Get("X-Vela-Policy-Origin") != "managed" {
		t.Fatalf("expected managed policy on GET, got %d %q", res.Code, res.Header().Get("X-Vela-Policy-Origin"))
	}
	got = nil
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0].Project != "platform/engine" {
		t.Fatalf("unexpected managed policy: %+v %v", got, err)
	}

	// 5. Explicit empty managed policy list stays managed and does NOT fall back to bootstrap.
	cleared := doAuthedRequest(t, server, http.MethodPut, "/api/component-build-policy", `[]`, auth.AdminToken)
	if cleared.Code != http.StatusOK {
		t.Fatalf("expected 200 clearing managed policies, got %d", cleared.Code)
	}
	res = doAuthedRequest(t, server, http.MethodGet, "/api/component-build-policy", "", auth.AdminToken)
	if res.Header().Get("X-Vela-Policy-Origin") != "managed" || res.Body.String() != "[]" && res.Body.String() != "[]\n" {
		t.Fatalf("expected empty managed list, got origin=%q body=%q", res.Header().Get("X-Vela-Policy-Origin"), res.Body.String())
	}

	// 6. Verify audit event was recorded.
	events, err := st.ListAuditEvents(domain.AuditEventFilter{Action: "settings.component_build_policy.update"})
	if err != nil || len(events) < 2 {
		t.Fatalf("expected >=2 audit events for policy update, got %d err=%v", len(events), err)
	}
}

func TestCreateProductBlankClonePermissionsAndConflict(t *testing.T) {
	productsDir := t.TempDir()
	dataDir := t.TempDir()
	// Seed a source product with a template file on disk
	srcDir := filepath.Join(productsDir, "lsap")
	if err := os.MkdirAll(filepath.Join(srcDir, "linux"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "linux", "compose.template.yml"), []byte("services:\n  app:\n    image: alpine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	seedManifest := `{
		"id": "lsap",
		"name": "智能定位平台",
		"description": "Source product",
		"targets": ["linux"],
		"targetConfig": {
			"linux": {
				"installDir": "/opt/lsap",
				"packageName": "lsap-linux",
				"templates": { "docker-compose.yml": "linux/compose.template.yml" },
				"config": { "runtime": "docker" }
			}
		},
		"profiles": ["qa", "prod"],
		"versions": ["1.0.0"],
		"components": [
			{ "id": "core", "type": "archive", "required": true, "source": { "kind": "manual-upload", "accept": [".tar.gz"] } }
		],
		"workloads": [],
		"config": { "ports": { "web": 8080 } }
	}`
	if err := os.WriteFile(filepath.Join(srcDir, "product.json"), []byte(seedManifest), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.NewJSONStore(dataDir, productsDir)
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
	}
	server := NewServerWithOptions(st, &fakeScheduler{}, nil, ServerOptions{Auth: auth})

	// 1. Non-operator/admin roles are forbidden.
	blankPayload := `{"id":"edge-gw","name":"边缘网关","description":"新产品","targets":["linux","windows"],"profiles":["qa","prod"],"versions":["1.0.0"],"installDirs":{"linux":"/opt/edge-gw"}}`
	for _, token := range []string{auth.QAToken, auth.ProductToken, auth.ViewerToken} {
		denied := doAuthedRequest(t, server, http.MethodPost, "/api/products", blankPayload, token)
		if denied.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for unauthorized create product, got %d", denied.Code)
		}
	}

	// 2. Invalid / path traversal IDs rejected.
	for _, badID := range []string{"../evil", "BadUpper", "a", "has space", "foo/bar"} {
		bad := doAuthedRequest(t, server, http.MethodPost, "/api/products", `{"id":"`+badID+`","name":"Bad"}`, auth.AdminToken)
		if bad.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for bad id %q, got %d", badID, bad.Code)
		}
	}

	// 3. Operator creates blank product successfully (201).
	createdRes := doAuthedRequest(t, server, http.MethodPost, "/api/products", blankPayload, auth.OperatorToken)
	if createdRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating product, got %d: %s", createdRes.Code, createdRes.Body.String())
	}
	var created domain.Product
	if err := json.Unmarshal(createdRes.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID != "edge-gw" || len(created.Targets) != 2 || len(created.Components) != 1 || created.TargetConfig["linux"].InstallDir != "/opt/edge-gw" {
		t.Fatalf("unexpected created product: %+v", created)
	}

	// 4. Duplicate product ID returns 409.
	dupRes := doAuthedRequest(t, server, http.MethodPost, "/api/products", blankPayload, auth.AdminToken)
	if dupRes.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate product id, got %d: %s", dupRes.Code, dupRes.Body.String())
	}

	// 5. Admin clones existing product including disk template files.
	clonePayload := `{"id":"lsap-clone","name":"克隆定位平台","cloneFromProductId":"lsap"}`
	cloneRes := doAuthedRequest(t, server, http.MethodPost, "/api/products", clonePayload, auth.AdminToken)
	if cloneRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 cloning product, got %d: %s", cloneRes.Code, cloneRes.Body.String())
	}
	tpl, err := st.ReadProductTemplate("lsap-clone", "linux/compose.template.yml")
	if err != nil || tpl == "" {
		t.Fatalf("expected cloned template file to be readable, got %q err=%v", tpl, err)
	}

	// 6. Revisions and audit events exist.
	revs, err := st.ListManifestRevisions("edge-gw")
	if err != nil || len(revs) != 1 {
		t.Fatalf("expected 1 initial manifest revision, got %d err=%v", len(revs), err)
	}
	events, err := st.ListAuditEvents(domain.AuditEventFilter{Action: "product.create"})
	if err != nil || len(events) != 2 {
		t.Fatalf("expected 2 product.create audit events, got %d err=%v", len(events), err)
	}
}
