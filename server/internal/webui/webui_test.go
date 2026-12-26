package webui

import (
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandler(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":       {Data: []byte("<p>accueil</p>")},
		"assets/app-1a.js": {Data: []byte("1")},
	})
	for _, tc := range []struct {
		path  string
		code  int
		cache string
	}{
		{"/", 200, "no-cache"},
		{"/assets/app-1a.js", 200, "immutable"},
		{"/assets/ancien.js", 404, ""},
		{"/rien", 404, ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.code || !strings.Contains(w.Header().Get("Cache-Control"), tc.cache) ||
			(w.Code == 404 && strings.Contains(w.Header().Get("Cache-Control"), "immutable")) ||
			w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s : %d, %v", tc.path, w.Code, w.Header())
		}
	}
	w := httptest.NewRecorder()
	handler(fstest.MapFS{}).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 404 || !strings.Contains(w.Body.String(), "sans l'interface") {
		t.Errorf("sans interface : %d, %s", w.Code, w.Body)
	}
}
