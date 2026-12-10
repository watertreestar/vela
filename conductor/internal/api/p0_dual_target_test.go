package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vela/conductor/internal/artifact"
	"vela/conductor/internal/config"
	"vela/conductor/internal/domain"
	manifestvalidator "vela/conductor/internal/manifest"
	"vela/conductor/internal/store"
)

func TestManifestValidationForPreservePathsAndWindowsInstallerMetadata(t *testing.T) {
	valid := json.RawMessage(`{
		"id": "dual-app",
		"name": "Dual App",
		"targets": ["linux", "windows"],
		"targetConfig": {
			"linux": {
				"installDir": "/opt/dual-app",
				"packageName": "dual-app-linux",
				"preservePaths": ["data", "logs/runtime"]
			},
			"windows": {
				"installDir": "C:\\Program Files\\DualApp",
				"packageName": "dual-app-win",
				"config": { "installer": "nsis" },
				"installerMetadata": {
					"appName": "Dual App Pro",
					"appId": "com.example.dualapp",
					"publisher": "Example Corp",
					"publisherUrl": "https://example.com",
					"supportUrl": "https://support.example.com",
					"description": "Dual platform installer",
					"copyright": "Copyright (c) 2026 Example Corp",
					"iconPath": "assets/app.ico",
					"iconUploadId": "ico-upload-01",
					"licenseFile": "docs/LICENSE.txt",
					"language": "zh-CN"
				}
			}
		},
		"profiles": ["qa"],
		"versions": ["1.0.0"],
		"components": [
			{ "id": "core", "type": "archive", "required": true, "source": { "kind": "manual-upload" } }
		],
		"workloads": [],
		"config": {}
	}`)
	if _, errs := manifestvalidator.ValidateProduct(valid); len(errs) != 0 {
		t.Fatalf("expected valid dual-target manifest, got errors: %v", errs)
	}

	cases := []struct {
		name    string
		mutate  func(m map[string]any)
		wantSub string
	}{
		{
			name: "preservePaths traversal",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["linux"].(map[string]any)
				tc["preservePaths"] = []any{"../etc"}
			},
			wantSub: "preservePaths",
		},
		{
			name: "preservePaths reserved rendered",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["linux"].(map[string]any)
				tc["preservePaths"] = []any{"rendered"}
			},
			wantSub: "preservePaths",
		},
		{
			name: "preservePaths duplicate",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["linux"].(map[string]any)
				tc["preservePaths"] = []any{"data", "DATA/"}
			},
			wantSub: "重复",
		},
		{
			name: "unsupported windows installer engine",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["windows"].(map[string]any)
				tc["config"] = map[string]any{"installer": "wix"}
			},
			wantSub: "installer",
		},
		{
			name: "installerMetadata newline injection",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["windows"].(map[string]any)
				meta := tc["installerMetadata"].(map[string]any)
				meta["publisher"] = "Corp\nAppName=Evil"
			},
			wantSub: "publisher",
		},
		{
			name: "installerMetadata non-ico iconPath",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["windows"].(map[string]any)
				meta := tc["installerMetadata"].(map[string]any)
				meta["iconPath"] = "assets/app.png"
			},
			wantSub: "iconPath",
		},
		{
			name: "installerMetadata bad publisherUrl",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["windows"].(map[string]any)
				meta := tc["installerMetadata"].(map[string]any)
				meta["publisherUrl"] = "javascript:alert(1)"
			},
			wantSub: "publisherUrl",
		},
		{
			name: "installerMetadata on linux rejected",
			mutate: func(m map[string]any) {
				tc := m["targetConfig"].(map[string]any)["linux"].(map[string]any)
				tc["installerMetadata"] = map[string]any{"appName": "Nope"}
			},
			wantSub: "仅适用于 windows",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc map[string]any
			if err := json.Unmarshal(valid, &doc); err != nil {
				t.Fatal(err)
			}
			tc.mutate(doc)
			raw, _ := json.Marshal(doc)
			_, errs := manifestvalidator.ValidateProduct(raw)
			if len(errs) == 0 || !strings.Contains(strings.Join(errs, "; "), tc.wantSub) {
				t.Fatalf("expected error containing %q, got %v", tc.wantSub, errs)
			}
		})
	}
}

func TestBuildLockAndRunnerInputDownloadForWindowsIconAndLinuxPreservePaths(t *testing.T) {
	dataDir := t.TempDir()
	productsDir := t.TempDir()
	artifactsDir := t.TempDir()
	productDir := filepath.Join(productsDir, "dual-live")
	if err := os.MkdirAll(productDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifestJSON := `{
		"id": "dual-live",
		"name": "Dual Live",
		"targets": ["linux", "windows"],
		"targetConfig": {
			"linux": {
				"installDir": "/opt/dual-live",
				"packageName": "dual-live-linux",
				"preservePaths": ["data", "var/lib/db"]
			},
			"windows": {
				"installDir": "C:\\Program Files\\DualLive",
				"packageName": "dual-live-win",
				"config": { "installer": "nsis" },
				"installerMetadata": {
					"appName": "Dual Live Desktop",
					"publisher": "Vela Labs"
				}
			}
		},
		"profiles": ["qa"],
		"versions": ["1.2.3"],
		"components": [
			{ "id": "app", "type": "archive", "required": true, "source": { "kind": "manual-upload" } }
		],
		"workloads": [],
		"config": {}
	}`
	if err := os.WriteFile(filepath.Join(productDir, "product.json"), []byte(manifestJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.NewJSONStore(dataDir, productsDir)
	if err != nil {
		t.Fatal(err)
	}
	artStore, err := artifact.NewStore(config.Config{DataDir: artifactsDir, APIBaseURL: "http://api.test", ArtifactStore: "local"})
	if err != nil {
		t.Fatal(err)
	}
	auth := AuthConfig{
		Enabled:       true,
		AdminToken:    "admin-token",
		OperatorToken: "operator-token",
		QAToken:       "qa-token",
		RunnerToken:   "runner-token",
		ViewerToken:   "viewer-token",
	}
	hmacKey := "p0-test-runner-hmac-key"
	server := NewServerWithOptions(st, &fakeScheduler{}, artStore, ServerOptions{
		Auth:                   auth,
		RunnerExecutionHMACKey: hmacKey,
	})

	uploadBytes := func(filename string, payload []byte) domain.UploadRecord {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		part, err := w.CreateFormFile("file", filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(payload); err != nil {
			t.Fatal(err)
		}
		_ = w.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/uploads", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+auth.OperatorToken)
		rec := httptest.NewRecorder()
		server.Routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
			t.Fatalf("upload %s failed: %d %s", filename, rec.Code, rec.Body.String())
		}
		var out domain.UploadRecord
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	appUp := uploadBytes("app.zip", []byte("PK\x03\x04dummy-zip"))
	icoBytes := []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00, 0x10, 0x10, 0x00, 0x00, 0x01, 0x00, 0x20, 0x00, 0x00, 0x00, 0x00, 0x00, 0x16, 0x00, 0x00, 0x00}
	icoUp := uploadBytes("brand.ico", icoBytes)
	badIcoUp := uploadBytes("not-icon.png", []byte("pngdata"))

	// 1. Update manifest with valid iconUploadId
	var doc map[string]any
	_ = json.Unmarshal([]byte(manifestJSON), &doc)
	doc["targetConfig"].(map[string]any)["windows"].(map[string]any)["installerMetadata"].(map[string]any)["iconUploadId"] = icoUp.ID
	updatedRaw, _ := json.Marshal(doc)
	putRes := doAuthedRequest(t, server, http.MethodPut, "/api/products/dual-live/manifest", string(updatedRaw), auth.OperatorToken)
	if putRes.Code != http.StatusOK {
		t.Fatalf("update manifest failed: %d %s", putRes.Code, putRes.Body.String())
	}

	// 2. Linux build locks preservePaths
	linuxReq := `{"productId":"dual-live","target":"linux","profile":"qa","version":"1.2.3","componentOverrides":{"app":{"kind":"manual-upload","uploadId":"` + appUp.ID + `"}}}`
	lRes := doAuthedRequest(t, server, http.MethodPost, "/api/builds", linuxReq, auth.QAToken)
	if lRes.Code != http.StatusAccepted && lRes.Code != http.StatusCreated && lRes.Code != http.StatusOK {
		t.Fatalf("linux build failed: %d %s", lRes.Code, lRes.Body.String())
	}
	var linuxBuild domain.Build
	_ = json.Unmarshal(lRes.Body.Bytes(), &linuxBuild)
	if linuxBuild.BuildLock.LinuxRuntime == nil || len(linuxBuild.BuildLock.LinuxRuntime.PreservePaths) != 2 || linuxBuild.BuildLock.LinuxRuntime.PreservePaths[1] != "var/lib/db" {
		t.Fatalf("expected locked linux preservePaths, got %+v", linuxBuild.BuildLock.LinuxRuntime)
	}

	// 3. Windows build locks NSIS engine + metadata + icon URI/SHA256
	winReq := `{"productId":"dual-live","target":"windows","profile":"qa","version":"1.2.3","componentOverrides":{"app":{"kind":"manual-upload","uploadId":"` + appUp.ID + `"}}}`
	wRes := doAuthedRequest(t, server, http.MethodPost, "/api/builds", winReq, auth.QAToken)
	if wRes.Code != http.StatusAccepted && wRes.Code != http.StatusCreated && wRes.Code != http.StatusOK {
		t.Fatalf("windows build failed: %d %s", wRes.Code, wRes.Body.String())
	}
	var winBuild domain.Build
	_ = json.Unmarshal(wRes.Body.Bytes(), &winBuild)
	wi := winBuild.BuildLock.WindowsInstaller
	icoSum := sha256.Sum256(icoBytes)
	wantSHA := hex.EncodeToString(icoSum[:])
	if wi == nil || wi.Engine != "nsis" || wi.Metadata == nil || wi.Metadata.IconUploadID != icoUp.ID || wi.IconSHA256 != wantSHA {
		t.Fatalf("unexpected locked windowsInstaller: %+v (want sha %s)", wi, wantSHA)
	}

	// 4. Runner capability can download locked iconUploadId, but NOT unrelated badIcoUp
	now := time.Now().UTC()
	exp := now.Add(time.Hour)
	winBuild.Status = domain.BuildRunning
	winBuild.Attempt = 1
	winBuild.RunnerID = "nomad-win-test-a1"
	winBuild.ExecutionJTI = "win-icon-jti"
	winBuild.ExecutionExpiresAt = &exp
	if err := st.SaveBuild(winBuild); err != nil {
		t.Fatal(err)
	}
	capTok, err := issueExecutionCapability(hmacKey, domain.ExecutionClaims{
		BuildID: winBuild.ID, Attempt: winBuild.Attempt, Target: "windows", RunnerID: winBuild.RunnerID,
		JTI: winBuild.ExecutionJTI, IssuedAt: now.Add(-time.Minute), ExpiresAt: exp,
	})
	if err != nil {
		t.Fatal(err)
	}
	dlOK := httptest.NewRequest(http.MethodGet, "/api/runner/tasks/"+winBuild.ID+"/inputs/"+icoUp.ID+"/download", nil)
	dlOK.Header.Set("Authorization", "Bearer "+auth.RunnerToken)
	dlOK.Header.Set("X-Runner-Execution", capTok)
	recOK := httptest.NewRecorder()
	server.Routes().ServeHTTP(recOK, dlOK)
	if recOK.Code != http.StatusOK || !bytes.Equal(recOK.Body.Bytes(), icoBytes) {
		t.Fatalf("expected 200 with icon bytes, got %d len=%d", recOK.Code, recOK.Body.Len())
	}

	dlDenied := httptest.NewRequest(http.MethodGet, "/api/runner/tasks/"+winBuild.ID+"/inputs/"+badIcoUp.ID+"/download", nil)
	dlDenied.Header.Set("Authorization", "Bearer "+auth.RunnerToken)
	dlDenied.Header.Set("X-Runner-Execution", capTok)
	recDenied := httptest.NewRecorder()
	server.Routes().ServeHTTP(recDenied, dlDenied)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unlocked upload, got %d", recDenied.Code)
	}

	// 5. Dry-run with non-.ico upload ID fails cleanly
	doc["targetConfig"].(map[string]any)["windows"].(map[string]any)["installerMetadata"].(map[string]any)["iconUploadId"] = badIcoUp.ID
	badManifestRaw, _ := json.Marshal(doc)
	dryBody := `{"manifest":` + string(badManifestRaw) + `,"target":"windows","profile":"qa","version":"1.2.3","componentOverrides":{"app":{"kind":"manual-upload","uploadId":"` + appUp.ID + `"}}}`
	dryRes := doAuthedRequest(t, server, http.MethodPost, "/api/products/dual-live/manifest/dry-run", dryBody, auth.ViewerToken)
	if dryRes.Code != http.StatusOK {
		t.Fatalf("dry-run http error: %d %s", dryRes.Code, dryRes.Body.String())
	}
	var dryOut domain.ManifestDryRunResult
	_ = json.Unmarshal(dryRes.Body.Bytes(), &dryOut)
	if dryOut.Valid || !strings.Contains(strings.Join(dryOut.Errors, " "), ".ico") {
		t.Fatalf("expected dry-run failure for non-.ico iconUploadId, got %+v", dryOut)
	}
}
