package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
)

// remoteETag is the weak ETag of a response body: W/"<first 16 bytes of
// its SHA-256, hex>".
func remoteETag(body []byte) string {
	sum := sha256.Sum256(body)
	return `W/"` + hex.EncodeToString(sum[:16]) + `"`
}

// etagMatch reports whether an If-None-Match header lists etag, or "*".
// Comparison is weak, so a W/ prefix on either side is ignored.
func etagMatch(header, etag string) bool {
	etag = strings.TrimPrefix(etag, "W/")
	for _, c := range strings.Split(header, ",") {
		c = strings.TrimSpace(c)
		if c == "*" || strings.TrimPrefix(c, "W/") == etag {
			return true
		}
	}
	return false
}

// withETag adds a weak ETag (a hash of the body) to every successful GET
// response and answers 304 Not Modified, with no body, when the request's
// If-None-Match already names it. Other methods and statuses pass through.
func withETag(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			next.ServeHTTP(w, req)
			return
		}
		rec := httptest.NewRecorder()
		next.ServeHTTP(rec, req)
		res := rec.Result()
		body := rec.Body.Bytes()
		h := w.Header()
		for k, v := range res.Header {
			h[k] = v
		}
		if res.StatusCode == http.StatusOK {
			etag := remoteETag(body)
			h.Set("ETag", etag)
			if etagMatch(req.Header.Get("If-None-Match"), etag) {
				h.Del("Content-Type")
				h.Del("Content-Length")
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		h.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(res.StatusCode)
		w.Write(body)
	})
}
