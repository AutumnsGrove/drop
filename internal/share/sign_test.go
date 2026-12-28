package share

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

type vector struct {
	Name      string `json:"name"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Timestamp string `json:"timestamp"`
	Body      string `json:"body"`
	BodySHA   string `json:"bodySha"`
	Signature string `json:"signature"`
}

// TestVectors pins the Go signer to the same vectors the Worker verifier is tested with, so the
// two implementations cannot drift.
func TestVectors(t *testing.T) {
	raw, err := os.ReadFile("../../worker/test/vectors.json")
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var vectors []vector
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors")
	}
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			if got := BodySHA([]byte(v.Body)); got != v.BodySHA {
				t.Fatalf("body sha = %s, want %s", got, v.BodySHA)
			}
			if got := Signature("test-secret", v.Method, v.Path, v.Timestamp, v.BodySHA); got != v.Signature {
				t.Fatalf("signature = %s, want %s", got, v.Signature)
			}
		})
	}
}

func TestSignHeaders(t *testing.T) {
	ts := time.Unix(1700000000, 0)
	h := Sign("test-secret", "put", "/api/shares/abc", ts, EmptySHA)
	if h.Get(HeaderTimestamp) != "1700000000" {
		t.Errorf("timestamp = %q", h.Get(HeaderTimestamp))
	}
	if h.Get(HeaderBodySHA) != EmptySHA {
		t.Errorf("body sha = %q", h.Get(HeaderBodySHA))
	}
	if h.Get(HeaderSignature) != Signature("test-secret", "PUT", "/api/shares/abc", "1700000000", EmptySHA) {
		t.Errorf("signature does not match the upper-cased method")
	}
}

func TestSignRequestSignsPathAndQuery(t *testing.T) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://share.example.test/d/abc?x=1&y=two%20words", nil)
	if err != nil {
		t.Fatal(err)
	}
	ts := time.Unix(1700000000, 0)
	SignRequest(req, "test-secret", ts, EmptySHA)
	want := Signature("test-secret", "GET", "/d/abc?x=1&y=two%20words", "1700000000", EmptySHA)
	if got := req.Header.Get(HeaderSignature); got != want {
		t.Errorf("signature = %s, want %s", got, want)
	}
	if strings.Contains(req.URL.String(), "secret") {
		t.Error("the secret leaked into the request")
	}
}
