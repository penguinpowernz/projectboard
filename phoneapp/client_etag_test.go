package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A GET sends the last ETag back as If-None-Match; a 304 is answered from
// the cached body, and a changed ETag replaces it.
func TestClientETagReplay(t *testing.T) {
	var inm []string
	body, etag := `[{"id":"t1","text":"one"}]`, `W/"a"`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inm = append(inm, r.Header.Get("If-None-Match"))
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Write([]byte(body))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "d", "t", fpOf(srv))
	defer c.Close()
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		ts, err := c.Tasks(ctx, "c1")
		if err != nil || len(ts) != 1 || ts[0].Text != "one" {
			t.Fatalf("call %d: %v %+v", i, err, ts)
		}
	}
	if inm[0] != "" || inm[1] != etag {
		t.Errorf("If-None-Match = %q", inm)
	}
	body, etag = `[]`, `W/"b"`
	if ts, err := c.Tasks(ctx, "c1"); err != nil || len(ts) != 0 {
		t.Fatalf("after change: %v %+v", err, ts)
	}
	if ts, _ := c.Tasks(ctx, "c1"); len(ts) != 0 || inm[len(inm)-1] != `W/"b"` {
		t.Errorf("not replaced: %+v %q", ts, inm)
	}
}
