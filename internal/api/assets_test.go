package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestCacheAssetsETag(t *testing.T) {
	fsys := fstest.MapFS{
		"app.js": &fstest.MapFile{Data: []byte("console.log('v1')")},
	}
	h := cacheAssets(fsys)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/app.js", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", rr.Code)
	}
	etag := rr.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	if cc := rr.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", cc)
	}

	req := httptest.NewRequest(http.MethodGet, "/app.js", nil)
	req.Header.Set("If-None-Match", etag)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNotModified {
		t.Fatalf("conditional status = %d, want 304", rr.Code)
	}
	if rr.Body.Len() != 0 {
		t.Fatalf("304 body = %q, want empty", rr.Body.String())
	}
}

func TestVersionAssets(t *testing.T) {
	in := []byte(`<script src="/assets/app.js"></script><link rel="stylesheet" href="/assets/app.css"><img src="/other/x.png">`)
	out := string(versionAssets(in, "abc123"))
	for _, want := range []string{
		`src="/assets/app.js?v=abc123"`,
		`href="/assets/app.css?v=abc123"`,
		`src="/other/x.png"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q: %s", want, out)
		}
	}
	if strings.Contains(out, "/assets/app.js?v=abc123?v=") {
		t.Errorf("duplicated query: %s", out)
	}
}

func TestAssetVersionChangesWithContent(t *testing.T) {
	a := assetVersion(fstest.MapFS{"app.js": &fstest.MapFile{Data: []byte("v1")}})
	b := assetVersion(fstest.MapFS{"app.js": &fstest.MapFile{Data: []byte("v2")}})
	if a == "" || len(a) != 12 {
		t.Fatalf("assetVersion = %q, want 12 hex chars", a)
	}
	if a == b {
		t.Fatalf("assetVersion did not change: %q", a)
	}
}
