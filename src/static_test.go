package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http/httptest"
	"testing"
)

func TestPublicAssets(t *testing.T) {
	a := fixture(t)
	h := a.handler()
	get := func(path string, values ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", a.public+path, nil)
		for _, v := range values {
			r.Header.Add("Accept-Encoding", v)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for path := range publicAssets {
		plain, encoded := get(path), get(path, "br, gzip")
		if plain.Code != 200 || encoded.Code != 200 || plain.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%s: unexpected status or encoding", path)
		}
		for _, w := range []*httptest.ResponseRecorder{plain, encoded} {
			if w.Header().Get("Vary") != "Accept-Encoding" || w.Header().Get("Cache-Control") != "public, max-age=3600" ||
				w.Header().Get("Content-Type") != plain.Header().Get("Content-Type") {
				t.Fatalf("%s: unexpected response headers: %v", path, w.Header())
			}
		}
		if path == "/static/inter.woff2" || path == "/static/mono.woff2" {
			if encoded.Header().Get("Content-Encoding") != "" || !bytes.Equal(encoded.Body.Bytes(), plain.Body.Bytes()) {
				t.Fatalf("%s: expected original font", path)
			}
			continue
		}
		t.Logf("%s: %d → %d bytes", path, plain.Body.Len(), encoded.Body.Len())
		if encoded.Header().Get("Content-Encoding") != "gzip" || encoded.Body.Len() >= plain.Body.Len() {
			t.Fatalf("%s: expected a smaller gzip response", path)
		}
		z, err := gzip.NewReader(encoded.Body)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(z)
		z.Close()
		if err != nil || !bytes.Equal(body, plain.Body.Bytes()) {
			t.Fatalf("%s: gzip round trip failed: %v", path, err)
		}
	}

	for _, tc := range []struct {
		path     string
		values   []string
		code     int
		encoding string
	}{
		{"/static/style.css", []string{"br", "GZip; Q=0.5"}, 200, "gzip"},
		{"/static/style.css", []string{"br, *"}, 200, "gzip"},
		{"/static/style.css", []string{"identity, gzip;q=0.2"}, 200, ""},
		{"/static/style.css", []string{"gzip;q=0", "*"}, 200, ""},
		{"/static/style.css", []string{"notgzip, br"}, 200, ""},
		{"/static/style.css", []string{"gzip;q=bad"}, 200, ""},
		{"/static/style.css", []string{"*;q=0"}, 406, ""},
		{"/static/inter.woff2", []string{"gzip, identity;q=0"}, 406, ""},
		{"/static/editor.js", []string{"gzip"}, 401, ""},
		{"/static/highlight.js.gz", []string{"gzip"}, 404, ""},
	} {
		w := get(tc.path, tc.values...)
		if w.Code != tc.code || w.Header().Get("Content-Encoding") != tc.encoding {
			t.Errorf("%s %q: got %d %q", tc.path, tc.values, w.Code, w.Header().Get("Content-Encoding"))
		}
		if w.Code != 200 && w.Header().Get("Cache-Control") != "private, no-store" {
			t.Errorf("%s: cacheable failure", tc.path)
		}
	}
}
