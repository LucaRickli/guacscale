package cmd

import (
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestServeHandlerSetsFramingHeaders(t *testing.T) {
	h := newServeHandler("/admin", fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}, []byte(`{}`))
	want := map[string]string{
		"Content-Security-Policy":    "frame-ancestors 'none'",
		"X-Frame-Options":            "DENY",
		"Cross-Origin-Opener-Policy": "same-origin",
	}
	for _, path := range []string{"/admin/", "/admin/config.json", "/admin/healthz", "/admin/missing", "/elsewhere"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		for k, v := range want {
			if got := w.Header().Get(k); got != v {
				t.Errorf("%s: %s = %q, want %q", path, k, got, v)
			}
		}
	}
}
