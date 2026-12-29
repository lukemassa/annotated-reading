package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLibraryRoutes(t *testing.T) {
	t.Chdir("../..")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/texts", handleTexts)
	mux.HandleFunc("GET /api/texts/{id}/content", handleContent)
	mux.HandleFunc("GET /texts/{id}", handleReader)

	for _, tc := range []struct {
		path     string
		status   int
		contains string
	}{
		{"/api/texts", http.StatusOK, `"title":"Test"`},
		{"/texts/test", http.StatusOK, `id="reader"`},
		{"/api/texts/test/content", http.StatusOK, `"text"`},
		{"/texts/unknown", http.StatusNotFound, "404"},
		{"/api/texts/unknown/content", http.StatusNotFound, "404"},
		{"/api/texts/%2e%2e/content", http.StatusNotFound, "404"},
		{"/api/texts/%2e/content", http.StatusNotFound, "404"},
		{"/api/texts/test%2f..%2ftest/content", http.StatusNotFound, "404"},
		{"/api/texts/test%5c..%5ctest/content", http.StatusNotFound, "404"},
		{"/texts/%2e%2e", http.StatusNotFound, "404"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatalf("status %d, body %s", w.Code, w.Body.String())
			}
			if strings.HasPrefix(tc.path, "/api/") && tc.status == http.StatusOK {
				if w.Header().Get("Content-Type") != "application/json" || !json.Valid(w.Body.Bytes()) {
					t.Fatal("expected JSON response")
				}
			}
		})
	}
}

func TestEmptyLibrary(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(parsedTextDir, 0755); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handleTexts(w, httptest.NewRequest(http.MethodGet, "/api/texts", nil))
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("expected empty array, got %s", w.Body.String())
	}
}

func TestLibraryReloadsBetweenRequests(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(parsedTextDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir("static", 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("static/reader.html", []byte("Reader page"), 0644); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/texts", handleTexts)
	mux.HandleFunc("GET /api/texts/{id}/content", handleContent)
	mux.HandleFunc("GET /texts/{id}", handleReader)
	request := func(path string, status int, contains string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("%s: status %d, body %s", path, w.Code, w.Body.String())
		}
	}
	request("/api/texts", 200, "[]")
	request("/api/texts/new/content", 404, "404")
	workDir := filepath.Join(parsedTextDir, "new")
	if err := os.Mkdir(workDir, 0755); err != nil {
		t.Fatal(err)
	}
	metadataPath := filepath.Join(workDir, "metadata.json")
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(metadataPath, `{"title":"New story"}`)
	write(filepath.Join(workDir, "content.json"), `[{"text":"Original"}]`)
	request("/api/texts", 200, `"title":"New story"`)
	request("/api/texts/new/content", 200, "Original")
	request("/texts/new", 200, "Reader page")
	write(metadataPath, `{"title":"Renamed story"}`)
	request("/api/texts", 200, "Renamed story")
	write(metadataPath, `broken JSON`)
	request("/api/texts", 500, "Failed to load library")
	request("/api/texts/new/content", 200, "Original")
	request("/texts/new", 200, "Reader page")
	brokenDir := filepath.Join(parsedTextDir, "unrelated")
	if err := os.Mkdir(brokenDir, 0755); err != nil {
		t.Fatal(err)
	}
	// An unrelated work without metadata must not affect direct reading.
	request("/api/texts/new/content", 200, "Original")
	request("/texts/new", 200, "Reader page")
	if err := os.Remove(brokenDir); err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(parsedTextDir, "ordinary-file")
	write(filePath, "not a directory")
	request("/api/texts/ordinary-file/content", 404, "404")
	request("/texts/ordinary-file", 404, "404")
	if err := os.Remove(filePath); err != nil {
		t.Fatal(err)
	}

	write(metadataPath, `{"title":"Repaired story"}`)
	request("/api/texts", 200, "Repaired story")
	if err := os.RemoveAll(workDir); err != nil {
		t.Fatal(err)
	}
	request("/api/texts", 200, "[]")
	request("/api/texts/new/content", 404, "404")
	request("/texts/new", 404, "404")
}
