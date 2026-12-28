package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AutumnsGrove/parcel/internal/library"
	"github.com/AutumnsGrove/parcel/internal/share"
)

const apiSecret = "s3cret-share-key"

// shareWorker is a minimal signed Worker for the API tests: it checks signatures, keeps what is
// put and can be told to fail.
type shareWorker struct {
	t      *testing.T
	mu     sync.Mutex
	meta   map[string][]byte
	files  map[string][]byte
	fail   bool
	client *share.Client
}

func newShareWorker(t *testing.T) *shareWorker {
	t.Helper()
	fw := &shareWorker{t: t, meta: map[string][]byte{}, files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(fw.serve))
	t.Cleanup(srv.Close)
	fw.client = share.NewClient(srv.URL, apiSecret)
	fw.client.Backoff = func(int) time.Duration { return 0 }
	return fw
}

func (f *shareWorker) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	ts := r.Header.Get(share.HeaderTimestamp)
	sha := r.Header.Get(share.HeaderBodySHA)
	sig := r.Header.Get(share.HeaderSignature)
	path := r.URL.EscapedPath()
	if ts == "" || sha == "" || sig == "" || sig != share.Signature(apiSecret, r.Method, path, ts, sha) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	if share.BodySHA(body) != sha {
		http.Error(w, "bad hash", http.StatusBadRequest)
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) < 3 || parts[1] != "shares" {
		http.NotFound(w, r)
		return
	}
	id := parts[2]
	switch {
	case r.Method == http.MethodPut && len(parts) == 3:
		f.meta[id] = body
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPut && len(parts) == 4 && parts[3] == "file":
		f.files[id] = body
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodDelete && len(parts) == 3:
		delete(f.meta, id)
		delete(f.files, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (f *shareWorker) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.meta)
}

func shareRig(t *testing.T) (*filesRig, *shareWorker) {
	t.Helper()
	fw := newShareWorker(t)
	return newFilesRig(t,
		library.WithSharing(fw.client),
		library.WithPasswordIterations(1000),
	), fw
}

func (r *filesRig) json(t *testing.T, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	return r.do(t, method, target, reader, "application/json")
}

func TestShareHappyRoute(t *testing.T) {
	r, fw := shareRig(t)

	// Sharing is on: settings says so.
	w := r.do(t, http.MethodGet, "/api/settings", nil, "")
	var settings struct {
		Sharing bool `json:"sharing"`
	}
	decode(t, w, &settings)
	if !settings.Sharing {
		t.Fatal("settings did not report sharing")
	}

	up := uploadReq(t, r, "/api/files?keep=7", "lease-signed.pdf", []byte("pdf bytes"))
	var file library.File
	decode(t, up, &file)
	if file.Share != nil {
		t.Fatalf("a fresh file is shared: %+v", file.Share)
	}

	// Create the link.
	w = r.json(t, http.MethodPost, "/api/files/"+file.ID+"/share", map[string]any{})
	if w.Code != http.StatusCreated || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("create share %d %s", w.Code, w.Body)
	}
	var info library.ShareInfo
	decode(t, w, &info)
	if len(info.ID) != 26 || !strings.HasSuffix(info.URL, "/d/"+info.ID) || info.HasPassword {
		t.Fatalf("share info %+v", info)
	}
	if fw.count() != 1 || string(fw.files[info.ID]) != "pdf bytes" {
		t.Fatalf("worker objects meta=%d file=%q", fw.count(), fw.files[info.ID])
	}

	// The list carries the share, so the screen can show the chip and the link.
	w = r.do(t, http.MethodGet, "/api/files", nil, "")
	var list struct {
		Files []library.File `json:"files"`
	}
	decode(t, w, &list)
	if len(list.Files) != 1 || list.Files[0].Share == nil || list.Files[0].Share.ID != info.ID {
		t.Fatalf("list %+v", list.Files)
	}

	// Asking again returns the same link and 200.
	w = r.json(t, http.MethodPost, "/api/files/"+file.ID+"/share", map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("second create %d", w.Code)
	}
	var again library.ShareInfo
	decode(t, w, &again)
	if again.ID != info.ID || fw.count() != 1 {
		t.Fatalf("second create made another share: %+v", again)
	}

	// Password on, change, clear.
	w = r.json(t, http.MethodPatch, "/api/files/"+file.ID+"/share", map[string]any{"password": "correct horse"})
	if w.Code != http.StatusOK {
		t.Fatalf("set password %d %s", w.Code, w.Body)
	}
	var set library.ShareInfo
	decode(t, w, &set)
	if !set.HasPassword {
		t.Fatal("password was not set")
	}
	if strings.Contains(string(fw.meta[info.ID]), "correct horse") {
		t.Fatal("the plaintext password reached the Worker")
	}
	w = r.json(t, http.MethodPatch, "/api/files/"+file.ID+"/share", map[string]any{"password": ""})
	if w.Code != http.StatusOK {
		t.Fatalf("clear password %d", w.Code)
	}
	decode(t, w, &set)
	if set.HasPassword {
		t.Fatal("password was not cleared")
	}

	// Stop sharing: 204, and again is still 204.
	w = r.json(t, http.MethodDelete, "/api/files/"+file.ID+"/share", nil)
	if w.Code != http.StatusNoContent || fw.count() != 0 {
		t.Fatalf("revoke %d meta=%d", w.Code, fw.count())
	}
	w = r.json(t, http.MethodDelete, "/api/files/"+file.ID+"/share", nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("second revoke %d", w.Code)
	}
	w = r.do(t, http.MethodGet, "/api/files", nil, "")
	decode(t, w, &list)
	if list.Files[0].Share != nil {
		t.Fatal("the list still shows a share after revoking")
	}
}

func TestShareCreateWithPasswordAndErrors(t *testing.T) {
	r, _ := shareRig(t)
	up := uploadReq(t, r, "/api/files", "notes.txt", []byte("hello"))
	var file library.File
	decode(t, up, &file)

	w := r.json(t, http.MethodPost, "/api/files/"+file.ID+"/share", map[string]any{"password": "hunter2"})
	if w.Code != http.StatusCreated {
		t.Fatalf("create with password %d %s", w.Code, w.Body)
	}
	var info library.ShareInfo
	decode(t, w, &info)
	if !info.HasPassword {
		t.Fatal("password not reported")
	}

	// Missing file, missing password field, bad password, unknown fields.
	if w := r.json(t, http.MethodPost, "/api/files/missing/share", map[string]any{}); w.Code != http.StatusNotFound || errorCode(t, w) != "not_found" {
		t.Fatalf("missing file %d %s", w.Code, w.Body)
	}
	if w := r.json(t, http.MethodPatch, "/api/files/"+file.ID+"/share", map[string]any{}); w.Code != http.StatusBadRequest || errorCode(t, w) != "bad_request" {
		t.Fatalf("no password field %d %s", w.Code, w.Body)
	}
	if w := r.json(t, http.MethodPatch, "/api/files/"+file.ID+"/share", map[string]any{"password": strings.Repeat("x", library.MaxPasswordBytes+1)}); w.Code != http.StatusBadRequest || errorCode(t, w) != "bad_password" {
		t.Fatalf("long password %d %s", w.Code, w.Body)
	}
	if w := r.json(t, http.MethodPost, "/api/files/"+file.ID+"/share", map[string]any{"bogus": true}); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown field %d %s", w.Code, w.Body)
	}
	// PATCH on an unshared file is 404 not_shared.
	up2 := uploadReq(t, r, "/api/files", "other.txt", []byte("x"))
	var other library.File
	decode(t, up2, &other)
	if w := r.json(t, http.MethodPatch, "/api/files/"+other.ID+"/share", map[string]any{"password": "x"}); w.Code != http.StatusNotFound || errorCode(t, w) != "not_shared" {
		t.Fatalf("unshared patch %d %s", w.Code, w.Body)
	}
}

func TestSharingOffIs503AndHidden(t *testing.T) {
	r := newFilesRig(t)
	w := r.do(t, http.MethodGet, "/api/settings", nil, "")
	var settings struct {
		Sharing bool `json:"sharing"`
	}
	decode(t, w, &settings)
	if settings.Sharing {
		t.Fatal("settings says sharing is on without a Worker")
	}
	up := uploadReq(t, r, "/api/files", "notes.txt", []byte("hello"))
	var file library.File
	decode(t, up, &file)
	for _, c := range []struct{ method, body string }{
		{http.MethodPost, "{}"},
		{http.MethodPatch, `{"password":"x"}`},
		{http.MethodDelete, ""},
	} {
		var req io.Reader
		if c.body != "" {
			req = strings.NewReader(c.body)
		}
		w := r.do(t, c.method, "/api/files/"+file.ID+"/share", req, "application/json")
		if w.Code != http.StatusServiceUnavailable || errorCode(t, w) != "not_configured" {
			t.Fatalf("%s without worker: %d %s", c.method, w.Code, w.Body)
		}
	}
}

func TestWorkerDownReturns502WithoutLeaks(t *testing.T) {
	r, fw := shareRig(t)
	up := uploadReq(t, r, "/api/files", "notes.txt", []byte("hello"))
	var file library.File
	decode(t, up, &file)
	fw.fail = true

	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	w := r.json(t, http.MethodPost, "/api/files/"+file.ID+"/share", map[string]any{})
	if w.Code != http.StatusBadGateway || errorCode(t, w) != "worker_error" {
		t.Fatalf("create with worker down: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), apiSecret) || strings.Contains(logs.String(), apiSecret) {
		t.Fatal("the signing secret leaked")
	}
	for k, v := range w.Header() {
		if strings.Contains(strings.Join(v, " "), apiSecret) || strings.Contains(k, apiSecret) {
			t.Fatalf("secret in header %s", k)
		}
	}
	// The failed create left no share behind.
	w = r.do(t, http.MethodGet, "/api/files", nil, "")
	var list struct {
		Files []library.File `json:"files"`
	}
	decode(t, w, &list)
	if list.Files[0].Share != nil {
		t.Fatal("a share was recorded while the Worker was down")
	}

	// Bring the Worker back to make the share, then take it down for delete and keep changes.
	fw.fail = false
	w = r.json(t, http.MethodPost, "/api/files/"+file.ID+"/share", map[string]any{})
	if w.Code != http.StatusCreated {
		t.Fatalf("create when back %d %s", w.Code, w.Body)
	}
	fw.fail = true
	if dw := r.do(t, http.MethodDelete, "/api/files/"+file.ID, nil, ""); dw.Code != http.StatusBadGateway || errorCode(t, dw) != "worker_error" {
		t.Fatalf("delete with worker down: %d %s", dw.Code, dw.Body)
	}
	if kw := r.json(t, http.MethodPatch, "/api/files/"+file.ID, map[string]any{"keep": "30"}); kw.Code != http.StatusBadGateway || errorCode(t, kw) != "worker_error" {
		t.Fatalf("keep with worker down: %d %s", kw.Code, kw.Body)
	}
	if rw := r.do(t, http.MethodDelete, "/api/files/"+file.ID+"/share", nil, ""); rw.Code != http.StatusBadGateway || errorCode(t, rw) != "worker_error" {
		t.Fatalf("revoke with worker down: %d %s", rw.Code, rw.Body)
	}
	// Nothing was lost: the file is still there and still shared.
	w = r.do(t, http.MethodGet, "/api/files", nil, "")
	decode(t, w, &list)
	if len(list.Files) != 1 || list.Files[0].Share == nil {
		t.Fatalf("file or share disappeared: %+v", list.Files)
	}
	fw.fail = false
	if w := r.do(t, http.MethodDelete, "/api/files/"+file.ID, nil, ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete when back: %d %s", w.Code, w.Body)
	}
	if fw.count() != 0 {
		t.Fatal("the Worker copy outlived the deleted file")
	}
	if strings.Contains(logs.String(), apiSecret) {
		t.Fatal("the signing secret leaked into the logs")
	}
}
