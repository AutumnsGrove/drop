package library_test

import (
	"context"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AutumnsGrove/parcel/internal/library"
	"github.com/AutumnsGrove/parcel/internal/share"
)

const workerSecret = "test-secret"

// fakeWorker stands in for the share Worker: it checks every signature, keeps records and bytes
// in memory, and can be told to fail.
type fakeWorker struct {
	t          *testing.T
	mu         sync.Mutex
	meta       map[string][]byte
	files      map[string][]byte
	deletes    []string
	metaPuts   int
	filePuts   int
	failMeta   bool
	failFile   bool
	failDelete bool
	// onMetaPut runs once on the next record upload, before it is refused.
	onMetaPut   func()
	client      *share.Client
	lastMetaSHA string
}

func newFakeWorker(t *testing.T) (*fakeWorker, *share.Client) {
	t.Helper()
	fw := &fakeWorker{t: t, meta: map[string][]byte{}, files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(fw.serve))
	t.Cleanup(srv.Close)
	c := share.NewClient(srv.URL, workerSecret)
	c.Backoff = func(int) time.Duration { return 0 }
	fw.client = c
	return fw, c
}

func (f *fakeWorker) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ts := r.Header.Get(share.HeaderTimestamp)
	sha := r.Header.Get(share.HeaderBodySHA)
	sig := r.Header.Get(share.HeaderSignature)
	path := r.URL.EscapedPath()
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	if ts == "" || sha == "" || sig == "" || sig != share.Signature(workerSecret, r.Method, path, ts, sha) {
		f.t.Errorf("bad signature on %s %s", r.Method, path)
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if share.BodySHA(body) != sha {
		http.Error(w, "hash mismatch", http.StatusBadRequest)
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	// api/shares/{id} or api/shares/{id}/file
	if len(parts) < 3 || parts[0] != "api" || parts[1] != "shares" {
		http.NotFound(w, r)
		return
	}
	id := parts[2]
	switch {
	case r.Method == http.MethodPut && len(parts) == 3:
		f.metaPuts++
		if f.onMetaPut != nil {
			hook := f.onMetaPut
			f.onMetaPut = nil
			hook()
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		if f.failMeta {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		f.meta[id] = body
		f.lastMetaSHA = sha
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPut && len(parts) == 4 && parts[3] == "file":
		f.filePuts++
		if f.failFile {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		if r.Header.Get("Content-Type") != "application/octet-stream" {
			http.Error(w, "type", http.StatusUnsupportedMediaType)
			return
		}
		if _, ok := f.meta[id]; !ok {
			http.Error(w, "no meta", http.StatusConflict)
			return
		}
		f.files[id] = body
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodDelete && len(parts) == 3:
		f.deletes = append(f.deletes, id)
		if f.failDelete {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		delete(f.meta, id)
		delete(f.files, id)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeWorker) record(t *testing.T, id string) map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, ok := f.meta[id]
	if !ok {
		t.Fatalf("no record for %s", id)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// idGen makes 26-character base32 ids (two changing letters, the rest 'a'), the shape both the
// store and the Worker require.
func idGen() func() (string, error) {
	const alphabet = "abcdefghijklmnopqrstuvwxyz234567"
	n := 0
	return func() (string, error) {
		id := strings.Repeat("a", 24) + string([]byte{alphabet[n/32%32], alphabet[n%32]})
		n++
		return id, nil
	}
}

func shareRig(t *testing.T) (*rig, *fakeWorker) {
	t.Helper()
	fw, client := newFakeWorker(t)
	r := newRig(t, library.WithSharing(client), library.WithPasswordIterations(1000), library.WithIDs(idGen()))
	return r, fw
}

func TestCreateShareUploadsRecordAndFile(t *testing.T) {
	r, fw := shareRig(t)
	rec, err := upload(t, r.lib, "lease-signed.pdf", "pdf bytes", library.KeepDay)
	if err != nil {
		t.Fatal(err)
	}
	info, created, err := r.lib.CreateShare(t.Context(), rec.ID, "")
	if err != nil || !created {
		t.Fatalf("create: %+v %v", info, err)
	}
	if len(info.ID) != 26 || info.HasPassword || !strings.HasSuffix(info.URL, "/d/"+info.ID) || info.CreatedAt != noon.Unix() {
		t.Fatalf("share info %+v", info)
	}
	meta := fw.record(t, info.ID)
	if meta["v"].(float64) != 1 || meta["name"] != "lease-signed.pdf" || meta["size"].(float64) != 9 {
		t.Fatalf("meta %+v", meta)
	}
	if meta["expires"] == nil || int64(meta["expires"].(float64)) != *rec.ExpiresAt {
		t.Fatalf("meta expires %v, file expires %v", meta["expires"], rec.ExpiresAt)
	}
	if _, has := meta["password"]; has {
		t.Fatalf("password should be off by default: %+v", meta)
	}
	if string(fw.files[info.ID]) != "pdf bytes" {
		t.Fatalf("worker file %q", fw.files[info.ID])
	}
	// The list carries the share, and asking again returns the same link without re-uploading.
	list, err := r.lib.List(t.Context())
	if err != nil || len(list) != 1 || list[0].Share == nil || list[0].Share.ID != info.ID || list[0].Share.URL != info.URL {
		t.Fatalf("list %+v %v", list, err)
	}
	again, created, err := r.lib.CreateShare(t.Context(), rec.ID, "")
	if err != nil || created || again.ID != info.ID || fw.metaPuts != 1 || fw.filePuts != 1 {
		t.Fatalf("again %+v created=%v err=%v puts=%d/%d", again, created, err, fw.metaPuts, fw.filePuts)
	}
	if _, _, err := r.lib.CreateShare(t.Context(), "missing", ""); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("missing file: %v", err)
	}
}

func TestCreateShareWithPasswordHashesIt(t *testing.T) {
	r, fw := shareRig(t)
	rec, err := upload(t, r.lib, "notes.txt", "hello", library.KeepWeek)
	if err != nil {
		t.Fatal(err)
	}
	info, _, err := r.lib.CreateShare(t.Context(), rec.ID, "correct horse")
	if err != nil || !info.HasPassword {
		t.Fatalf("create: %+v %v", info, err)
	}
	meta := fw.record(t, info.ID)
	pw := meta["password"].(map[string]any)
	salt, err := base64.StdEncoding.DecodeString(pw["salt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	want, err := pbkdf2.Key(sha256.New, "correct horse", salt, 1000, 32)
	if err != nil {
		t.Fatal(err)
	}
	if pw["hash"] != base64.StdEncoding.EncodeToString(want) || pw["iterations"].(float64) != 1000 {
		t.Fatalf("password record %+v", pw)
	}
	if strings.Contains(string(fw.meta[info.ID]), "correct horse") {
		t.Fatal("the plaintext password reached the Worker")
	}
	// Bad passwords are refused before anything is uploaded.
	if _, _, err := r.lib.CreateShare(t.Context(), rec.ID, strings.Repeat("x", library.MaxPasswordBytes+1)); !errors.Is(err, library.ErrBadPassword) {
		t.Fatalf("long password: %v", err)
	}
}

func TestSetSharePasswordUpdatesAndClears(t *testing.T) {
	r, fw := shareRig(t)
	rec, _ := upload(t, r.lib, "notes.txt", "hello", library.KeepWeek)
	info, _, err := r.lib.CreateShare(t.Context(), rec.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := r.lib.SetSharePassword(t.Context(), rec.ID, "fresh secret")
	if err != nil || !updated.HasPassword || updated.ID != info.ID {
		t.Fatalf("set: %+v %v", updated, err)
	}
	if _, has := fw.record(t, info.ID)["password"]; !has {
		t.Fatal("the Worker record has no password after setting one")
	}
	cleared, err := r.lib.SetSharePassword(t.Context(), rec.ID, "")
	if err != nil || cleared.HasPassword {
		t.Fatalf("clear: %+v %v", cleared, err)
	}
	if _, has := fw.record(t, info.ID)["password"]; has {
		t.Fatal("the Worker record still has a password after clearing")
	}
	// While the Worker is down the record is untouched and the call fails.
	fw.failMeta = true
	if _, err := r.lib.SetSharePassword(t.Context(), rec.ID, "another"); !errors.Is(err, share.ErrWorker) {
		t.Fatalf("worker down: %v", err)
	}
	if _, has := fw.record(t, info.ID)["password"]; has {
		t.Fatal("a failed update changed the Worker record")
	}
	fw.failMeta = false
	if _, err := r.lib.SetSharePassword(t.Context(), "missing", "x"); !errors.Is(err, library.ErrNoShare) {
		t.Fatalf("no share: %v", err)
	}
}

func TestCreateShareCleansUpAfterAFailedUpload(t *testing.T) {
	r, fw := shareRig(t)
	rec, _ := upload(t, r.lib, "notes.txt", "hello", library.KeepWeek)
	fw.failFile = true
	if _, _, err := r.lib.CreateShare(t.Context(), rec.ID, ""); !errors.Is(err, share.ErrWorker) {
		t.Fatalf("failed file upload: %v", err)
	}
	if len(fw.meta) != 0 || len(fw.files) != 0 || len(fw.deletes) != 1 {
		t.Fatalf("left a partial share: meta=%d files=%d deletes=%v", len(fw.meta), len(fw.files), fw.deletes)
	}
	fw.failFile = false
	list, _ := r.lib.List(t.Context())
	if list[0].Share != nil {
		t.Fatal("a partial share was recorded")
	}
}

func TestRevokeShareAndDeleteFile(t *testing.T) {
	r, fw := shareRig(t)
	rec, _ := upload(t, r.lib, "notes.txt", "hello", library.KeepWeek)
	info, _, err := r.lib.CreateShare(t.Context(), rec.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// A Worker that is down keeps the row so the revoke can be retried.
	fw.failDelete = true
	if err := r.lib.RevokeShare(t.Context(), rec.ID); !errors.Is(err, share.ErrWorker) {
		t.Fatalf("revoke with Worker down: %v", err)
	}
	if list, _ := r.lib.List(t.Context()); list[0].Share == nil {
		t.Fatal("the row was dropped while the Worker still had the copy")
	}
	// Deleting the file with the Worker down changes nothing either.
	if err := r.lib.Delete(t.Context(), rec.ID); !errors.Is(err, share.ErrWorker) {
		t.Fatalf("delete with Worker down: %v", err)
	}
	if list, _ := r.lib.List(t.Context()); len(list) != 1 {
		t.Fatal("the file was deleted while its link stayed up")
	}
	fw.failDelete = false
	if err := r.lib.RevokeShare(t.Context(), rec.ID); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if len(fw.meta) != 0 || len(fw.files) != 0 {
		t.Fatal("revoke left the copy on the Worker")
	}
	if err := r.lib.RevokeShare(t.Context(), rec.ID); !errors.Is(err, library.ErrNoShare) {
		t.Fatalf("second revoke: %v", err)
	}
	// Share again, then delete the file: the remote copy goes too.
	if _, _, err := r.lib.CreateShare(t.Context(), rec.ID, ""); err != nil {
		t.Fatal(err)
	}
	if err := r.lib.Delete(t.Context(), rec.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if len(fw.meta) != 0 || len(fw.files) != 0 {
		t.Fatal("delete left the shared copy on the Worker")
	}
	if list, _ := r.lib.List(t.Context()); len(list) != 0 {
		t.Fatal("the file is still listed")
	}
	_ = info
}

func TestSetKeepUpdatesTheSharedExpiry(t *testing.T) {
	r, fw := shareRig(t)
	rec, _ := upload(t, r.lib, "notes.txt", "hello", library.KeepDay)
	info, _, err := r.lib.CreateShare(t.Context(), rec.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	r.now = noon.Add(time.Hour)
	updated, err := r.lib.SetKeep(t.Context(), rec.ID, library.KeepMonth)
	if err != nil || updated.ExpiresAt == nil {
		t.Fatalf("set keep: %+v %v", updated, err)
	}
	meta := fw.record(t, info.ID)
	if int64(meta["expires"].(float64)) != *updated.ExpiresAt {
		t.Fatalf("Worker expiry %v, file expiry %v", meta["expires"], *updated.ExpiresAt)
	}
	// The record comes back carrying the share, so the screen keeps its link and chip.
	if updated.Share == nil || updated.Share.ID != info.ID || updated.Share.URL != info.URL {
		t.Fatalf("set keep response lost the share: %+v", updated)
	}
	// A Worker that refuses the update leaves the local keep as it was.
	fw.failMeta = true
	if _, err := r.lib.SetKeep(t.Context(), rec.ID, library.KeepDay); !errors.Is(err, share.ErrWorker) {
		t.Fatalf("set keep with Worker down: %v", err)
	}
	list, _ := r.lib.List(t.Context())
	if list[0].ExpiresAt == nil || *list[0].ExpiresAt != *updated.ExpiresAt {
		t.Fatalf("keep changed despite the failed sync: %+v", list[0])
	}
	// Even when the request context is cancelled while the Worker call is in flight, the local
	// expiry still rolls back (the rollback must not use the dead context).
	fw.failMeta = false
	canceled, cancel := context.WithCancel(t.Context())
	fw.mu.Lock()
	fw.onMetaPut = cancel
	fw.mu.Unlock()
	if _, err := r.lib.SetKeep(canceled, rec.ID, library.KeepDay); !errors.Is(err, share.ErrWorker) {
		t.Fatalf("set keep cancelled mid-update: %v", err)
	}
	list, _ = r.lib.List(t.Context())
	if list[0].ExpiresAt == nil || *list[0].ExpiresAt != *updated.ExpiresAt {
		t.Fatalf("keep changed on a cancelled request: %+v", list[0])
	}
}

func TestSweepRemovesExpiredSharedFilesAndRetriesFailures(t *testing.T) {
	r, fw := shareRig(t)
	rec, _ := upload(t, r.lib, "notes.txt", "hello", library.KeepDay)
	info, _, err := r.lib.CreateShare(t.Context(), rec.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	r.now = noon.Add(48 * time.Hour)
	fw.failDelete = true
	n, err := r.lib.Sweep(t.Context())
	if n != 1 || err == nil {
		t.Fatalf("sweep with Worker down: n=%d err=%v", n, err)
	}
	if list, _ := r.lib.List(t.Context()); len(list) != 0 {
		t.Fatal("the expired file is still listed")
	}
	// The row stays for the next sweep, which removes the Worker copy once it is reachable.
	fw.failDelete = false
	if _, err := r.lib.Sweep(t.Context()); err != nil {
		t.Fatalf("second sweep: %v", err)
	}
	if len(fw.meta) != 0 || len(fw.files) != 0 {
		t.Fatalf("left the Worker copy behind: %+v", info)
	}
}

func TestPBKDF2MatchesTheWorkerVector(t *testing.T) {
	raw, err := os.ReadFile("../../worker/test/password.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Password   string `json:"password"`
		Salt       string `json:"salt"`
		Iterations int    `json:"iterations"`
		Hash       string `json:"hash"`
	}
	if jerr := json.Unmarshal(raw, &v); jerr != nil {
		t.Fatal(jerr)
	}
	salt, err := base64.StdEncoding.DecodeString(v.Salt)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pbkdf2.Key(sha256.New, v.Password, salt, v.Iterations, 32)
	if err != nil {
		t.Fatal(err)
	}
	if base64.StdEncoding.EncodeToString(got) != v.Hash {
		t.Fatalf("Go PBKDF2 drifted from the Worker vector")
	}
}

func TestShareErrorsDoNotLeakTheSecret(t *testing.T) {
	c := share.NewClient("http://127.0.0.1:1", "super-secret-value")
	c.Backoff = func(int) time.Duration { return 0 }
	r := newRig(t, library.WithSharing(c), library.WithPasswordIterations(1000), library.WithIDs(idGen()))
	rec, _ := upload(t, r.lib, "notes.txt", "hello", library.KeepWeek)
	_, _, err := r.lib.CreateShare(t.Context(), rec.ID, "")
	if err == nil || strings.Contains(err.Error(), "super-secret-value") {
		t.Fatalf("error %v", err)
	}
}
