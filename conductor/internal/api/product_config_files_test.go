package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	manifestvalidator "vela/conductor/internal/manifest"
	"vela/conductor/internal/secret"
	"vela/conductor/internal/store"
)

func setupProductConfigTestServer(t *testing.T) (Server, *store.JSONStore, AuthConfig, string) {
	t.Helper()
	dataDir := t.TempDir()
	productsDir := t.TempDir()
	productDir := filepath.Join(productsDir, "lsap")
	if err := os.MkdirAll(filepath.Join(productDir, "linux"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(productDir, "linux", "version.template.txt"), []byte("DISK-VER={{version}}"), 0o644); err != nil {
		t.Fatal(err)
	}
	productManifest := `{
		"id": "lsap",
		"name": "LSAP",
		"targets": ["linux"],
		"targetConfig": {
			"linux": {
				"installDir": "/opt/lsap",
				"packageName": "lsap-linux",
				"templates": {
					"lsap-version.txt": "linux/version.template.txt"
				}
			}
		},
		"profiles": ["qa", "prod"],
		"versions": ["1.0.0", "2.0.0"],
		"components": [
			{
				"id": "postgres-engine",
				"type": "database",
				"required": true,
				"targetPath": "components/db/",
				"extract": true,
				"source": {
					"kind": "fixed-url",
					"url": "https://downloads.example.com/postgres-18.tar.gz"
				}
			}
		],
		"workloads": [],
		"config": {
			"ports": { "web": 48000 },
			"customer": { "name": "DefaultCorp" }
		}
	}`
	if err := os.WriteFile(filepath.Join(productDir, "product.json"), []byte(productManifest), 0o644); err != nil {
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
	secResolver, err := secret.NewResolver(config.Config{SecretBackend: "env", SecretEnvPrefix: "PACKAGING_SECRET_"})
	if err != nil {
		t.Fatal(err)
	}
	server := NewServerWithOptions(st, &fakeScheduler{}, nil, ServerOptions{
		Auth:                   auth,
		SecretResolver:         secResolver.ResolveRef,
		RunnerExecutionHMACKey: "test-runner-hmac-key",
	})
	return server, st, auth, productsDir
}

func TestComponentPlacementValidationAndExtractGuards(t *testing.T) {
	// 1. Valid component targetPath & extract
	valid := json.RawMessage(`{
		"id": "db-app",
		"name": "DB App",
		"targets": ["linux"],
		"targetConfig": { "linux": { "installDir": "/opt/db-app", "packageName": "db-app-linux" } },
		"profiles": ["prod"],
		"versions": ["2.0.0"],
		"components": [
			{ "id": "db", "type": "database", "required": true, "targetPath": "components/db/", "extract": true, "source": { "kind": "fixed-url", "url": "https://example.com/pg18.tar.gz" } },
			{ "id": "lic", "type": "license", "required": false, "targetPath": "conf/license.lic", "source": { "kind": "manual-upload" } }
		],
		"workloads": [],
		"config": {}
	}`)
	if _, errs := manifestvalidator.ValidateProduct(valid); len(errs) != 0 {
		t.Fatalf("expected valid product manifest, got errors: %v", errs)
	}

	// 2. Reject path traversal & reserved paths
	badTraversal := json.RawMessage(`{
		"id": "db-app",
		"name": "DB App",
		"targets": ["linux"],
		"targetConfig": { "linux": { "installDir": "/opt/db-app", "packageName": "db-app-linux" } },
		"profiles": ["prod"],
		"versions": ["2.0.0"],
		"components": [
			{ "id": "db", "type": "database", "required": true, "targetPath": "../escape.tar.gz", "source": { "kind": "fixed-url", "url": "https://example.com/pg18.tar.gz" } }
		],
		"workloads": [],
		"config": {}
	}`)
	if _, errs := manifestvalidator.ValidateProduct(badTraversal); len(errs) == 0 {
		t.Fatalf("expected path traversal rejection")
	}

	// 3. Reject extract=true on oci-image
	badOCIExtract := json.RawMessage(`{
		"id": "db-app",
		"name": "DB App",
		"targets": ["linux"],
		"targetConfig": { "linux": { "installDir": "/opt/db-app", "packageName": "db-app-linux" } },
		"profiles": ["prod"],
		"versions": ["2.0.0"],
		"components": [
			{
				"id": "db",
				"type": "database",
				"required": true,
				"extract": true,
				"source": { "kind": "oci-image", "providerId": "reg1", "imageRepository": "db/pg", "tag": "18", "platform": "linux/amd64", "deliveryMode": "tarball" }
			}
		],
		"workloads": [],
		"config": {}
	}`)
	if _, errs := manifestvalidator.ValidateProduct(badOCIExtract); len(errs) == 0 {
		t.Fatalf("expected oci-image extract rejection")
	}

	// 4. Reject duplicate exact targetPath across components
	dupTarget := json.RawMessage(`{
		"id": "db-app",
		"name": "DB App",
		"targets": ["linux"],
		"targetConfig": { "linux": { "installDir": "/opt/db-app", "packageName": "db-app-linux" } },
		"profiles": ["prod"],
		"versions": ["2.0.0"],
		"components": [
			{ "id": "c1", "type": "config", "required": true, "targetPath": "conf/app.yaml", "source": { "kind": "fixed-url", "url": "https://example.com/1" } },
			{ "id": "c2", "type": "config", "required": true, "targetPath": "conf/app.yaml", "source": { "kind": "fixed-url", "url": "https://example.com/2" } }
		],
		"workloads": [],
		"config": {}
	}`)
	if _, errs := manifestvalidator.ValidateProduct(dupTarget); len(errs) == 0 {
		t.Fatalf("expected duplicate component targetPath rejection")
	}
}

func TestProductConfigFilesFourLayerOverrideSecurityAndClone(t *testing.T) {
	server, st, auth, _ := setupProductConfigTestServer(t)

	// 1. Initial GET returns disk template fallback with origin=disk
	res := doAuthedRequest(t, server, http.MethodGet, "/api/products/lsap/config-files?resolve=true&target=linux&profile=qa", "", auth.ViewerToken)
	if res.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", res.Code, res.Body.String())
	}
	var initial productConfigFilesResponse
	if err := json.Unmarshal(res.Body.Bytes(), &initial); err != nil {
		t.Fatal(err)
	}
	if len(initial.Items) != 1 || initial.Items[0].Path != "lsap-version.txt" || initial.Items[0].Origin != "disk" {
		t.Fatalf("expected disk template fallback item, got %+v", initial.Items)
	}
	if len(initial.Resolved) != 1 || initial.Resolved[0].SourceScope != "disk" || initial.Resolved[0].Content != "DISK-VER=1.0.0" {
		t.Fatalf("expected rendered disk fallback, got %+v", initial.Resolved)
	}

	// 2. Non-operator/admin roles cannot save or delete config files
	saveBody := `{"scope":"default","path":"conf/app.yaml","content":"port: {{ports.web}}\npassword: secret:db_password\n"}`
	for _, tok := range []string{auth.ViewerToken, auth.QAToken, auth.ProductToken} {
		r := doAuthedRequest(t, server, http.MethodPut, "/api/products/lsap/config-files", saveBody, tok)
		if r.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for token %s, got %d", tok, r.Code)
		}
	}

	// 3. Security validations: reserved path, traversal, >1MiB, plaintext private key
	badCases := []struct {
		name string
		body string
		code string
	}{
		{"traversal", `{"scope":"default","path":"../etc/passwd","content":"x"}`, "CONFIG_FILE_PATH_INVALID"},
		{"reserved", `{"scope":"default","path":"build-lock.json","content":"{}"}`, "CONFIG_FILE_PATH_INVALID"},
		{"rendered-reserved", `{"scope":"default","path":"rendered/install-config.json","content":"{}"}`, "CONFIG_FILE_PATH_INVALID"},
		{"private-key", `{"scope":"default","path":"conf/tls.key","content":"-----BEGIN RSA PRIVATE KEY-----\nabc"}`, "CONFIG_FILE_PLAINTEXT_SECRET_FORBIDDEN"},
		{"oversize", `{"scope":"default","path":"conf/big.txt","content":"` + strings.Repeat("a", (1<<20)+10) + `"}`, "CONFIG_FILE_TOO_LARGE"},
		{"bad-scope", `{"scope":"profile","scopeName":"","path":"conf/a.txt","content":"ok"}`, "CONFIG_FILE_SCOPE_INVALID"},
	}
	for _, tc := range badCases {
		r := doAuthedRequest(t, server, http.MethodPut, "/api/products/lsap/config-files", tc.body, auth.OperatorToken)
		if r.Code != http.StatusBadRequest || !strings.Contains(r.Body.String(), tc.code) {
			t.Fatalf("case %s expected 400 %s, got %d: %s", tc.name, tc.code, r.Code, r.Body.String())
		}
	}

	// 4. Save Layer 1 (default), Layer 2 (profile=prod), Layer 3 (customer=acme), plus override disk template
	for _, payload := range []string{
		saveBody,
		`{"scope":"default","path":"conf/raw.txt","content":"literal={{ports.web}}","renderTemplate":false}`,
		`{"scope":"profile","scopeName":"prod","path":"conf/app.yaml","content":"env: prod\nport: {{ports.web}}\npassword: secret:db_prod_pass\n"}`,
		`{"scope":"customer","scopeName":"acme","path":"conf/app.yaml","content":"customer: {{customer}}\nversion: {{version}}\npassword: secret:db_acme_pass\n"}`,
		`{"scope":"default","path":"lsap-version.txt","content":"MANAGED-VER={{version}}"}`,
	} {
		r := doAuthedRequest(t, server, http.MethodPut, "/api/products/lsap/config-files", payload, auth.OperatorToken)
		if r.Code != http.StatusOK {
			t.Fatalf("save failed (%s): %d %s", payload, r.Code, r.Body.String())
		}
	}

	// 5. Dry-run verifies 4-layer precedence (default -> profile -> customer -> build) and literal renderTemplate=false
	dryRunBody := `{
		"target": "linux",
		"profile": "prod",
		"customer": "acme",
		"version": "2.0.0",
		"configFileOverrides": {
			"conf/extra.conf": "build_override={{version}}"
		}
	}`
	dryRes := doAuthedRequest(t, server, http.MethodPost, "/api/products/lsap/manifest/dry-run", dryRunBody, auth.ViewerToken)
	if dryRes.Code != http.StatusOK {
		t.Fatalf("dry-run failed: %d %s", dryRes.Code, dryRes.Body.String())
	}
	var dryOut domain.ManifestDryRunResult
	if err := json.Unmarshal(dryRes.Body.Bytes(), &dryOut); err != nil {
		t.Fatal(err)
	}
	if !dryOut.Valid {
		t.Fatalf("expected valid dry-run, got errors: %v", dryOut.Errors)
	}
	byPath := map[string]domain.ResolvedConfigFile{}
	for _, item := range dryOut.ConfigFiles {
		byPath[item.Path] = item
	}
	if byPath["conf/app.yaml"].SourceScope != "customer" || !strings.Contains(byPath["conf/app.yaml"].Content, "customer: acme\nversion: 2.0.0") {
		t.Fatalf("expected customer override rendered, got %+v", byPath["conf/app.yaml"])
	}
	if byPath["conf/raw.txt"].Content != "literal={{ports.web}}" || byPath["conf/raw.txt"].RenderTemplate {
		t.Fatalf("expected literal raw.txt without template rendering, got %+v", byPath["conf/raw.txt"])
	}
	if byPath["conf/extra.conf"].SourceScope != "build" || byPath["conf/extra.conf"].Content != "build_override=2.0.0" {
		t.Fatalf("expected build override rendered, got %+v", byPath["conf/extra.conf"])
	}
	if byPath["lsap-version.txt"].SourceScope != "default" || byPath["lsap-version.txt"].Content != "MANAGED-VER=2.0.0" {
		t.Fatalf("expected managed default to override disk template, got %+v", byPath["lsap-version.txt"])
	}

	// 6. QA creates a build with one-shot configFileOverrides referencing secret:db_qa_pass
	buildBody := `{
		"productId": "lsap",
		"target": "linux",
		"profile": "prod",
		"customer": "acme",
		"version": "2.0.0",
		"configFileOverrides": {
			"conf/app.yaml": "qa_override={{version}}\nsecret_ref=secret:db_qa_pass\n"
		}
	}`
	// 6a. Unregistered secret reference inside config file is blocked by secret governance (Fail-Closed)
	unmanagedRes := doAuthedRequest(t, server, http.MethodPost, "/api/builds", buildBody, auth.QAToken)
	if unmanagedRes.Code != http.StatusConflict || !strings.Contains(unmanagedRes.Body.String(), "SECRET_REFERENCE_UNMANAGED") {
		t.Fatalf("expected 409 SECRET_REFERENCE_UNMANAGED before registering secret, got %d: %s", unmanagedRes.Code, unmanagedRes.Body.String())
	}

	// 6b. Register the secret reference and provide backing env var -> build succeeds, locking component placement + configFiles + secret refs
	t.Setenv("PACKAGING_SECRET_DB_QA_PASS", "super-test-secret")
	if err := st.CreateSecretReference(domain.SecretReference{
		ID:        "sec-db-qa",
		Name:      "DB QA Password",
		SecretRef: "secret:db_qa_pass",
		Status:    "enabled",
	}); err != nil {
		t.Fatal(err)
	}
	buildRes := doAuthedRequest(t, server, http.MethodPost, "/api/builds", buildBody, auth.QAToken)
	if buildRes.Code != http.StatusAccepted {
		t.Fatalf("expected 202 build create, got %d: %s", buildRes.Code, buildRes.Body.String())
	}
	var createdBuild domain.Build
	if err := json.Unmarshal(buildRes.Body.Bytes(), &createdBuild); err != nil {
		t.Fatal(err)
	}
	if len(createdBuild.BuildLock.Components) != 1 || createdBuild.BuildLock.Components[0].TargetPath != "components/db/" || !createdBuild.BuildLock.Components[0].Extract {
		t.Fatalf("expected BuildLock component placement preserved, got %+v", createdBuild.BuildLock.Components)
	}
	refs := secret.SecretRefs(createdBuild)
	foundQASecret := false
	for _, ref := range refs {
		if ref == "db_qa_pass" {
			foundQASecret = true
		}
	}
	if !foundQASecret {
		t.Fatalf("expected secret:db_qa_pass discovered from BuildLock.ConfigFiles, got %v", refs)
	}

	// Stored customer override must remain untouched after QA one-shot build override
	storedCustomer, err := st.GetProductConfigFile("lsap", "customer", "acme", "conf/app.yaml")
	if err != nil || !strings.Contains(storedCustomer.Content, "db_acme_pass") {
		t.Fatalf("expected stored customer config untouched, got %+v %v", storedCustomer, err)
	}

	// 7. Delete customer override restores profile inheritance
	delRes := doAuthedRequest(t, server, http.MethodDelete, "/api/products/lsap/config-files?scope=customer&scopeName=acme&path=conf/app.yaml", "", auth.OperatorToken)
	if delRes.Code != http.StatusOK {
		t.Fatalf("expected 200 delete, got %d: %s", delRes.Code, delRes.Body.String())
	}
	afterDelRes := doAuthedRequest(t, server, http.MethodGet, "/api/products/lsap/config-files?resolve=true&target=linux&profile=prod&customer=acme", "", auth.ViewerToken)
	var afterDel productConfigFilesResponse
	if err := json.Unmarshal(afterDelRes.Body.Bytes(), &afterDel); err != nil {
		t.Fatal(err)
	}
	foundProd := false
	for _, item := range afterDel.Resolved {
		if item.Path == "conf/app.yaml" && item.SourceScope == "profile" && item.SourceScopeName == "prod" {
			foundProd = true
		}
	}
	if !foundProd {
		t.Fatalf("expected conf/app.yaml to fall back to profile=prod after deleting customer override, got %+v", afterDel.Resolved)
	}

	// 8. Clone product copies managed config files
	cloneRes := doAuthedRequest(t, server, http.MethodPost, "/api/products", `{"id":"lsap-v2","name":"LSAP V2","cloneFromProductId":"lsap"}`, auth.AdminToken)
	if cloneRes.Code != http.StatusCreated {
		t.Fatalf("expected 201 clone, got %d: %s", cloneRes.Code, cloneRes.Body.String())
	}
	clonedFiles, err := st.ListProductConfigFiles("lsap-v2")
	if err != nil || len(clonedFiles) < 3 {
		t.Fatalf("expected cloned config files, got %d (%v)", len(clonedFiles), err)
	}

	// 9. Audit events exist without leaking file content
	audits, err := st.ListAuditEvents(domain.AuditEventFilter{ProductID: "lsap", Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	sawSave, sawDel := false, false
	for _, ev := range audits {
		if ev.Action == "product.config_file.save" {
			sawSave = true
			if _, hasContent := ev.Metadata["content"]; hasContent {
				t.Fatalf("audit event must not store raw file content")
			}
		}
		if ev.Action == "product.config_file.delete" {
			sawDel = true
		}
	}
	if !sawSave || !sawDel {
		t.Fatalf("expected save and delete audit events, sawSave=%v sawDel=%v", sawSave, sawDel)
	}
}
