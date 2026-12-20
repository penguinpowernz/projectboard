package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWithETag(t *testing.T) {
	h := withETag(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"a":1}`))
	}))
	get := func(path, inm string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if inm != "" {
			req.Header.Set("If-None-Match", inm)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	first := get("/x", "")
	etag := first.Header().Get("ETag")
	if first.Code != 200 || len(etag) < 5 || etag[:3] != `W/"` || first.Body.String() != `{"a":1}` {
		t.Fatalf("first: %d %q %q", first.Code, etag, first.Body.String())
	}
	if get("/x", "").Header().Get("ETag") != etag {
		t.Error("etag not stable")
	}
	for _, inm := range []string{etag, `"zzz", ` + etag, "*", etag[2:]} {
		if rec := get("/x", inm); rec.Code != 304 || rec.Body.Len() != 0 || rec.Header().Get("ETag") != etag {
			t.Errorf("If-None-Match %q: %d body %q", inm, rec.Code, rec.Body.String())
		}
	}
	if rec := get("/x", `W/"other"`); rec.Code != 200 {
		t.Errorf("mismatch: %d", rec.Code)
	}
	if rec := get("/missing", "*"); rec.Code != 404 || rec.Header().Get("ETag") != "" {
		t.Errorf("404: %d etag %q", rec.Code, rec.Header().Get("ETag"))
	}
	post := httptest.NewRecorder()
	h.ServeHTTP(post, httptest.NewRequest("POST", "/x", nil))
	if post.Header().Get("ETag") != "" {
		t.Error("POST got an ETag")
	}
}
