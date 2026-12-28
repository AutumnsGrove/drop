package share

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// checkSignature is a minimal verifier for the fake Worker; the Worker's own tests cover the full
// verifier.
func checkSignature(r *http.Request, secret string) bool {
	ts := r.Header.Get(HeaderTimestamp)
	sha := r.Header.Get(HeaderBodySHA)
	sig := r.Header.Get(HeaderSignature)
	path := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	return sig == Signature(secret, r.Method, path, ts, sha)
}

func testClient(base string) *Client {
	c := NewClient(base, "test-secret")
	c.Backoff = func(int) time.Duration { return 0 }
	return c
}

func TestPutBytesSignsAndSendsTheBody(t *testing.T) {
	var gotPath, gotType string
	var gotBody []byte
	var signed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signed = checkSignature(r, "test-secret")
		gotPath = r.URL.Path
		gotType = r.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	err := testClient(srv.URL).PutBytes(context.Background(), "/api/shares/abc", "application/json", []byte(`{"v":1}`))
	if err != nil {
		t.Fatalf("PutBytes: %v", err)
	}
	if !signed {
		t.Error("the request was not signed correctly")
	}
	if gotPath != "/api/shares/abc" || gotType != "application/json" || string(gotBody) != `{"v":1}` {
		t.Errorf("got path %q type %q body %q", gotPath, gotType, gotBody)
	}
}

func TestPutRetriesAndGivesUp(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	open := func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("hello")), nil }
	if err := testClient(srv.URL).Put(context.Background(), "/api/shares/abc/file", "application/octet-stream", BodySHA([]byte("hello")), 5, open); err != nil {
		t.Fatalf("Put after two 500s: %v", err)
	}
	if hits.Load() != 3 {
		t.Errorf("hits = %d, want 3", hits.Load())
	}

	hits.Store(0)
	always := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer always.Close()
	err := testClient(always.URL).Put(context.Background(), "/api/shares/abc/file", "application/octet-stream", BodySHA([]byte("hello")), 5, open)
	if !errors.Is(err, ErrWorker) {
		t.Fatalf("err = %v, want ErrWorker", err)
	}
	if hits.Load() != 3 {
		t.Errorf("hits = %d, want 3 attempts", hits.Load())
	}
}

func TestPutDoesNotRetryA4xx(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	err := testClient(srv.URL).PutBytes(context.Background(), "/api/shares/abc", "application/json", []byte(`{}`))
	if !errors.Is(err, ErrWorker) {
		t.Fatalf("err = %v, want ErrWorker", err)
	}
	if hits.Load() != 1 {
		t.Errorf("hits = %d, want 1", hits.Load())
	}
}

func TestDeleteShare(t *testing.T) {
	var method, path string
	var signed bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		signed = checkSignature(r, "test-secret")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	if err := testClient(srv.URL).DeleteShare(context.Background(), "abc"); err != nil {
		t.Fatalf("DeleteShare: %v", err)
	}
	if method != http.MethodDelete || path != "/api/shares/abc" || !signed {
		t.Errorf("got %s %s signed=%v", method, path, signed)
	}
}

func TestLinkAndNoSecretLeaks(t *testing.T) {
	c := testClient("https://share.example.test/")
	if got := c.Link("abc"); got != "https://share.example.test/d/abc" {
		t.Errorf("Link = %q", got)
	}
	bad := NewClient("http://127.0.0.1:1", "super-secret-value")
	bad.Backoff = func(int) time.Duration { return 0 }
	err := bad.DeleteShare(context.Background(), "abc")
	if err == nil {
		t.Fatal("expected an error from an unreachable Worker")
	}
	if strings.Contains(err.Error(), "super-secret-value") {
		t.Errorf("the secret leaked into the error: %v", err)
	}
}
