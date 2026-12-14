package main

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Only these paths are public. In particular, editor.js requires authorization.
// Compress once per process, sharing immutable bytes across requests.
var publicAssets = prepareAssets()
var originals = http.FileServerFS(files)

func prepareAssets() map[string][]byte {
	assets := map[string][]byte{
		"/static/inter.woff2": nil,
		"/static/mono.woff2":  nil,
	}
	z := gzip.NewWriter(nil)
	for _, name := range []string{
		"paper.js", "theme.js", "presence.js", "view.js", "worker.js", "highlight.js",
		"style.css", "themes.css", "github.min.css", "github-dark.min.css", "bucket.svg",
	} {
		path := "static/" + name
		data, err := files.ReadFile(path)
		must(err)
		var b bytes.Buffer
		z.Reset(&b)
		_, err = z.Write(data)
		must(err)
		must(z.Close())
		assets["/"+path] = b.Bytes()
	}
	return assets
}

func serveAsset(w http.ResponseWriter, r *http.Request, compressed []byte) {
	h := w.Header()
	h.Add("Vary", "Accept-Encoding")
	encoding := assetEncoding(r.Header.Values("Accept-Encoding"), compressed != nil)
	if encoding == "" {
		fail(w, http.StatusNotAcceptable)
		return
	}
	h.Set("Cache-Control", "public, max-age=3600")
	if encoding == "identity" {
		originals.ServeHTTP(w, r)
		return
	}
	h.Set("Content-Encoding", "gzip")
	http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(compressed))
}

// An explicit coding overrides '*'. Identity is an implicit fallback unless
// excluded by identity;q=0 or by *;q=0 with no explicit identity weight.
func assetEncoding(values []string, hasGzip bool) string {
	gz, identity, wildcard := -1.0, -1.0, -1.0
	for item := range strings.SplitSeq(strings.Join(values, ","), ",") {
		name, param, weighted := strings.Cut(item, ";")
		q := 1.0
		if weighted {
			key, val, _ := strings.Cut(param, "=")
			n, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
			if err != nil || !(n >= 0 && n <= 1) || !strings.EqualFold(strings.TrimSpace(key), "q") {
				n = 0
			}
			q = n
		}
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "gzip", "x-gzip":
			gz = q
		case "identity":
			identity = q
		case "*":
			wildcard = q
		}
	}
	if gz < 0 {
		gz = wildcard
	}
	if hasGzip && gz > 0 && gz >= identity {
		return "gzip"
	}
	if identity == 0 || (identity < 0 && wildcard == 0) {
		return ""
	}
	return "identity"
}
