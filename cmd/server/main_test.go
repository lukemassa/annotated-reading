package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLibraryRoutes(t *testing.T) {
	t.Chdir("../..")
	l, err := newLibrary()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/texts", l.handleTexts)
	mux.HandleFunc("GET /api/texts/{id}/content", l.handleContent)
	mux.HandleFunc("GET /texts/{id}", l.handleReader)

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
	w := httptest.NewRecorder()
	(&library{}).handleTexts(w, httptest.NewRequest(http.MethodGet, "/api/texts", nil))
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("expected empty array, got %s", w.Body.String())
	}
}
