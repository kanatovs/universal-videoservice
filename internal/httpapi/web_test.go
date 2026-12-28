package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestWebClient(t *testing.T) {
	files := fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html>page")},
		"assets/app-123.js":    {Data: []byte("script")},
		"assets/nested/app.js": {Data: []byte("nested")},
		"private.txt":          {Data: []byte("private")},
	}
	handler, err := WithWebClient(NewHandler(nil, nil, nil, nil, nil, nil), files, "wss://media.example.test")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path string
		status       int
		body, cache  string
	}{
		{http.MethodGet, "/", 200, "<!doctype html>page", "no-cache"},
		{http.MethodGet, "/assets/app-123.js", 200, "script", "public, max-age=31536000, immutable"},
		{http.MethodGet, "/healthz", 200, "{\"status\":\"ok\"}\n", "no-store"},
		{http.MethodGet, "/v1/session", 401, "", "no-store"},
		{http.MethodPost, "/", 404, "", ""},
		{http.MethodGet, "/index.html", 404, "", ""},
		{http.MethodGet, "/private.txt", 404, "", ""},
		{http.MethodGet, "/v1/unknown", 404, "", ""},
		{http.MethodGet, "/assets/", 404, "", ""},
		{http.MethodGet, "/assets/nested", 404, "", ""},
		{http.MethodGet, "/assets/missing.js", 404, "", ""},
		{http.MethodGet, "/assets/..%2fprivate.txt", 404, "", ""},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status || (tc.body != "" && w.Body.String() != tc.body) || w.Header().Get("Cache-Control") != tc.cache {
			t.Errorf("%s %s: got %d %q %v", tc.method, tc.path, w.Code, w.Body.String(), w.Header())
		}
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
	if policy := w.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "connect-src 'self' wss://media.example.test https://media.example.test;") {
		t.Errorf("unexpected policy: %s", policy)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("missing security headers: %v", w.Header())
	}
}

func TestWebClientRequiresBuiltFiles(t *testing.T) {
	if _, err := WithWebClient(http.NotFoundHandler(), fstest.MapFS{}, ""); err == nil {
		t.Fatal("expected an error for a directory without index.html")
	}
}
