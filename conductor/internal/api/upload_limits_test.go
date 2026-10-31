package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func multipartUpload(t *testing.T, size int) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	file, err := writer.CreateFormFile("file", "package.tar")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = file.Write(bytes.Repeat([]byte("x"), size)); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), writer.FormDataContentType()
}
func TestUploadLimitRejectsDeclaredAndUnknownLengths(t *testing.T) {
	body, contentType := multipartUpload(t, 1024)
	for _, unknown := range []bool{false, true} {
		request := httptest.NewRequest("POST", "/api/uploads", bytes.NewReader(body))
		request.Header.Set("Content-Type", contentType)
		if unknown {
			request.ContentLength = -1
		}
		response := httptest.NewRecorder()
		server := Server{uploadMaxBytes: 512}
		server.uploadArtifact(response, request)
		if response.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("unknown=%v status=%d body=%s", unknown, response.Code, response.Body.String())
		}
	}
}
func TestUploadParserSpillsAndRemovesTemporaryFile(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	t.Setenv("TMP", temp)
	t.Setenv("TEMP", temp)
	body, contentType := multipartUpload(t, 9<<20)
	request := httptest.NewRequest("POST", "/api/uploads", bytes.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	response := httptest.NewRecorder()
	server := Server{uploadMaxBytes: 16 << 20}
	// Test the parser and cleanup directly to avoid requiring a notification Store.
	if !server.parseBoundedUpload(response, request) {
		t.Fatal(response.Body.String())
	}
	entries, err := os.ReadDir(temp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("fixture did not spill to disk")
	}
	if err = request.MultipartForm.RemoveAll(); err != nil {
		t.Fatal(err)
	}
	entries, err = os.ReadDir(temp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files remain: %v %v", entries, err)
	}
	st, _ := newTestServerStore(t)
	server.store = st
	request = httptest.NewRequest("POST", "/api/uploads", bytes.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	response = httptest.NewRecorder()
	server.uploadArtifact(response, request)
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("expected handler failure, got %d", response.Code)
	}
	entries, err = os.ReadDir(temp)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "multipart-") {
			t.Fatal("handler leaked multipart temporary file")
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	malformed := httptest.NewRequest("POST", "/", strings.NewReader("invalid"))
	malformed.Header.Set("Content-Type", contentType)
	if server.parseBoundedUpload(httptest.NewRecorder(), malformed) {
		t.Fatal("malformed upload accepted")
	}
}
