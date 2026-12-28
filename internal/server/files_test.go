package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"testing/iotest"
	"time"

	"github.com/AutumnsGrove/parcel/internal/library"
	"github.com/AutumnsGrove/parcel/internal/server"
	"github.com/AutumnsGrove/parcel/internal/store"
)

const apiHost = "box.example.ts.net:8904"

type filesRig struct {
	handler http.Handler
	dir     string
}

func newFilesRig(t *testing.T, opts ...library.Option) *filesRig {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(t.Context(), filepath.Join(dir, "parcel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	noon := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	all := append([]library.Option{library.WithClock(func() time.Time { return noon })}, opts...)
	lib, err := library.New(st, dir, all...)
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(server.Config{
		AllowedHosts: []string{"box.example.ts.net"},
		Version:      "r1.abc",
		Web:          fstest.MapFS{"index.html": {Data: []byte("shell")}},
		Files:        lib,
	})
	return &filesRig{handler: h, dir: dir}
}

func (r *filesRig) do(t *testing.T, method, target string, body io.Reader, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, body)
	req.Host = apiHost
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Origin", "https://"+apiHost)
	}
	w := httptest.NewRecorder()
	r.handler.ServeHTTP(w, req)
	return w
}

func multipartBody(t *testing.T, field, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if field != "" {
		fw, err := mw.CreateFormFile(field, filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fw.Write(content); err != nil {
			t.Fatal(err)
		}
	} else if err := mw.WriteField("note", "no file here"); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, mw.FormDataContentType()
}

func uploadReq(t *testing.T, r *filesRig, target, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	body, ct := multipartBody(t, "file", filename, content)
	return r.do(t, http.MethodPost, target, body, ct)
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body, err)
	}
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	decode(t, w, &body)
	return body.Error
}

func TestFilesHappyRoute(t *testing.T) {
	r := newFilesRig(t)

	// Upload.
	w := uploadReq(t, r, "/api/files?keep=30", "holiday photos.zip", []byte("hello world"))
	if w.Code != http.StatusCreated || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("upload %d %s", w.Code, w.Body)
	}
	var f library.File
	decode(t, w, &f)
	if f.ID == "" || f.Name != "holiday photos.zip" || f.Size != 11 || f.AddedAt == 0 || f.ExpiresAt == nil {
		t.Fatalf("uploaded %+v", f)
	}

	// List.
	w = r.do(t, http.MethodGet, "/api/files", nil, "")
	if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("list %d %s", w.Code, w.Body)
	}
	var list struct {
		Files []library.File `json:"files"`
		Now   int64          `json:"now"`
	}
	decode(t, w, &list)
	if len(list.Files) != 1 || list.Files[0].ID != f.ID || list.Now != f.AddedAt {
		t.Fatalf("list %+v", list)
	}

	// Download.
	w = r.do(t, http.MethodGet, "/api/files/"+f.ID+"/download", nil, "")
	if w.Code != http.StatusOK || w.Body.String() != "hello world" {
		t.Fatalf("download %d %q", w.Code, w.Body)
	}
	for header, want := range map[string]string{
		"Content-Type":           "application/octet-stream",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
		"Content-Disposition":    `attachment; filename="holiday photos.zip"; filename*=UTF-8''holiday%20photos.zip`,
	} {
		if got := w.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if w.Header().Get("Content-Length") != "11" {
		t.Errorf("Content-Length = %q", w.Header().Get("Content-Length"))
	}

	// Head is answered without a body.
	w = r.do(t, http.MethodHead, "/api/files/"+f.ID+"/download", nil, "")
	if w.Code != http.StatusOK || w.Body.Len() != 0 {
		t.Fatalf("head %d %q", w.Code, w.Body)
	}

	// Keep it forever.
	w = r.do(t, http.MethodPatch, "/api/files/"+f.ID, strings.NewReader(`{"keep":"keep"}`), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("keep %d %s", w.Code, w.Body)
	}
	decode(t, w, &f)
	if f.ExpiresAt != nil {
		t.Fatalf("keep did not clear the expiry: %+v", f)
	}

	// Settings read and write.
	w = r.do(t, http.MethodGet, "/api/settings", nil, "")
	var settings struct {
		DefaultKeep  string `json:"defaultKeep"`
		MaxFileBytes int64  `json:"maxFileBytes"`
		TotalBytes   int64  `json:"totalBytes"`
		UsedBytes    int64  `json:"usedBytes"`
		Now          int64  `json:"now"`
	}
	decode(t, w, &settings)
	if w.Code != http.StatusOK || settings.DefaultKeep != "7" || settings.MaxFileBytes != library.MaxFileBytes ||
		settings.TotalBytes != library.TotalBytes || settings.UsedBytes != 11 || settings.Now == 0 {
		t.Fatalf("settings %d %+v", w.Code, settings)
	}
	w = r.do(t, http.MethodPatch, "/api/settings", strings.NewReader(`{"defaultKeep":"1"}`), "application/json")
	if w.Code != http.StatusOK {
		t.Fatalf("patch settings %d %s", w.Code, w.Body)
	}
	decode(t, w, &settings)
	if settings.DefaultKeep != "1" {
		t.Fatalf("settings after patch %+v", settings)
	}
	// A later upload without ?keep follows the new default.
	w = uploadReq(t, r, "/api/files", "later.txt", []byte("x"))
	var later library.File
	decode(t, w, &later)
	if w.Code != http.StatusCreated || later.ExpiresAt == nil || *later.ExpiresAt != later.AddedAt+24*3600 {
		t.Fatalf("default keep %d %+v", w.Code, later)
	}

	// Delete, then every door is shut.
	if w = r.do(t, http.MethodDelete, "/api/files/"+f.ID, nil, ""); w.Code != http.StatusNoContent {
		t.Fatalf("delete %d %s", w.Code, w.Body)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("delete Cache-Control = %q, want no-store", got)
	}
	if w = r.do(t, http.MethodGet, "/api/files/"+f.ID+"/download", nil, ""); w.Code != http.StatusNotFound || errorCode(t, w) != "not_found" {
		t.Fatalf("download gone %d %s", w.Code, w.Body)
	}
	if w = r.do(t, http.MethodDelete, "/api/files/"+f.ID, nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("delete twice %d", w.Code)
	}
	if w = r.do(t, http.MethodPatch, "/api/files/"+f.ID, strings.NewReader(`{"keep":"7"}`), "application/json"); w.Code != http.StatusNotFound {
		t.Fatalf("keep gone %d", w.Code)
	}
}

func TestUploadBadRoutes(t *testing.T) {
	r := newFilesRig(t, library.WithLimits(100, 150))

	if w := r.do(t, http.MethodPost, "/api/files", strings.NewReader("plain text"), "text/plain"); w.Code != http.StatusBadRequest || errorCode(t, w) != "bad_request" {
		t.Errorf("not multipart: %d %s", w.Code, w.Body)
	}
	body, ct := multipartBody(t, "", "", nil)
	if w := r.do(t, http.MethodPost, "/api/files", body, ct); w.Code != http.StatusBadRequest || errorCode(t, w) != "bad_request" {
		t.Errorf("no file part: %d %s", w.Code, w.Body)
	}
	for name, filename := range map[string]string{"dotdot": "..", "empty": "", "control": "a\x01b"} {
		if w := uploadReq(t, r, "/api/files", filename, []byte("x")); w.Code != http.StatusBadRequest {
			t.Errorf("%s filename %q: %d %s", name, filename, w.Code, w.Body)
		}
	}
	// The name is cleaned, not refused, when it is a path: Windows path and unix path both arrive whole.
	for in, want := range map[string]string{`C:\Users\me\notes.txt`: "notes.txt", "dir/sub/a.txt": "a.txt"} {
		w := uploadReq(t, r, "/api/files", in, []byte("x"))
		var f library.File
		decode(t, w, &f)
		if w.Code != http.StatusCreated || f.Name != want {
			t.Errorf("%q became %q (%d %s)", in, f.Name, w.Code, w.Body)
		}
		if w := r.do(t, http.MethodDelete, "/api/files/"+f.ID, nil, ""); w.Code != http.StatusNoContent {
			t.Errorf("cleanup %d", w.Code)
		}
	}
	if w := uploadReq(t, r, "/api/files?keep=2", "a.txt", []byte("x")); w.Code != http.StatusBadRequest || errorCode(t, w) != "bad_keep" {
		t.Errorf("bad keep: %d %s", w.Code, w.Body)
	}
	if w := uploadReq(t, r, "/api/files", "big.bin", bytes.Repeat([]byte("x"), 101)); w.Code != http.StatusRequestEntityTooLarge || errorCode(t, w) != "too_large" {
		t.Errorf("per-file cap: %d %s", w.Code, w.Body)
	}
	if w := uploadReq(t, r, "/api/files", "first.bin", bytes.Repeat([]byte("x"), 80)); w.Code != http.StatusCreated {
		t.Fatalf("first: %d %s", w.Code, w.Body)
	}
	if w := uploadReq(t, r, "/api/files", "second.bin", bytes.Repeat([]byte("x"), 80)); w.Code != http.StatusInsufficientStorage || errorCode(t, w) != "full" {
		t.Errorf("total cap: %d %s", w.Code, w.Body)
	}
	// Nothing failed left a record or a byte behind: one file on disk, none staged.
	if w := r.do(t, http.MethodGet, "/api/files", nil, ""); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	entries, err := os.ReadDir(filepath.Join(r.dir, "files"))
	if err != nil || len(entries) != 2 { // the one file and .incoming
		t.Errorf("files dir %v %v", entries, err)
	}
	if staged, _ := os.ReadDir(filepath.Join(r.dir, "files", ".incoming")); len(staged) != 0 {
		t.Errorf("staging %v", staged)
	}
}

func TestKeepAndSettingsBadRoutes(t *testing.T) {
	r := newFilesRig(t)
	w := uploadReq(t, r, "/api/files", "a.txt", []byte("x"))
	var f library.File
	decode(t, w, &f)
	type keepCase struct {
		body, ct string
		code     int
		want     string
	}
	for name, tc := range map[string]keepCase{
		"not json":      {`keep=7`, "", http.StatusBadRequest, "bad_request"},
		"unknown field": {`{"keep":"7","extra":1}`, "application/json", http.StatusBadRequest, "bad_request"},
		"bad keep":      {`{"keep":"2"}`, "application/json", http.StatusBadRequest, "bad_keep"},
		"empty keep":    {`{}`, "application/json", http.StatusBadRequest, "bad_keep"},
		"huge body":     {`{"keep":"` + strings.Repeat("7", 5000) + `"}`, "application/json", http.StatusBadRequest, "bad_request"},
		"trailing data": {`{"keep":"7"} {"keep":"1"}`, "application/json", http.StatusBadRequest, "bad_request"},
	} {
		w := r.do(t, http.MethodPatch, "/api/files/"+f.ID, strings.NewReader(tc.body), tc.ct)
		if w.Code != tc.code || errorCode(t, w) != tc.want {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	type settingsCase struct {
		body string
		want string
	}
	for name, tc := range map[string]settingsCase{
		"bad keep":      {`{"defaultKeep":"2"}`, "bad_keep"},
		"empty keep":    {`{"defaultKeep":""}`, "bad_keep"},
		"unknown field": {`{"defaultKeep":"7","x":1}`, "bad_request"},
		"not json":      {`nope`, "bad_request"},
	} {
		w := r.do(t, http.MethodPatch, "/api/settings", strings.NewReader(tc.body), "application/json")
		if w.Code != http.StatusBadRequest || errorCode(t, w) != tc.want {
			t.Errorf("settings %s: %d %s", name, w.Code, w.Body)
		}
	}
}

func TestDownloadGoneFromDisk(t *testing.T) {
	r := newFilesRig(t)
	w := uploadReq(t, r, "/api/files", "a.txt", []byte("x"))
	var f library.File
	decode(t, w, &f)
	if err := os.Remove(filepath.Join(r.dir, "files", f.ID)); err != nil {
		t.Fatal(err)
	}
	if w = r.do(t, http.MethodGet, "/api/files/"+f.ID+"/download", nil, ""); w.Code != http.StatusNotFound {
		t.Fatalf("missing file: %d %s", w.Code, w.Body)
	}
}

func TestUploadCancelledIsATimeout(t *testing.T) {
	r := newFilesRig(t)
	body, ct := multipartBody(t, "file", "a.txt", []byte("data"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/files", body)
	req.Host = apiHost
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Origin", "https://"+apiHost)
	w := httptest.NewRecorder()
	r.handler.ServeHTTP(w, req)
	if w.Code != http.StatusRequestTimeout || errorCode(t, w) != "timeout" {
		t.Fatalf("cancelled upload %d %s", w.Code, w.Body)
	}
	if entries, _ := os.ReadDir(filepath.Join(r.dir, "files", ".incoming")); len(entries) != 0 {
		t.Fatalf("staging left behind: %v", entries)
	}
}

func TestFilesBehindTheGuards(t *testing.T) {
	r := newFilesRig(t)
	body, ct := multipartBody(t, "file", "a.txt", []byte("x"))
	type guardCase struct {
		method, target, host, origin string
		body                         io.Reader
		want                         int
	}
	for name, tc := range map[string]guardCase{
		"rebinding host on list":     {http.MethodGet, "/api/files", "evil.example", "", nil, http.StatusMisdirectedRequest},
		"rebinding host on download": {http.MethodGet, "/api/files/abc/download", "evil.example", "", nil, http.StatusMisdirectedRequest},
		"cross-site upload":          {http.MethodPost, "/api/files", apiHost, "https://evil.example", body, http.StatusForbidden},
		"sibling app upload":         {http.MethodPost, "/api/files", apiHost, "https://box.example.ts.net:8893", body, http.StatusForbidden},
		"missing origin delete":      {http.MethodDelete, "/api/files/abc", apiHost, "", nil, http.StatusForbidden},
		"cross-site settings":        {http.MethodPatch, "/api/settings", apiHost, "https://evil.example", strings.NewReader(`{"defaultKeep":"1"}`), http.StatusForbidden},
	} {
		req := httptest.NewRequestWithContext(t.Context(), tc.method, tc.target, tc.body)
		req.Host = tc.host
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		if tc.method == http.MethodPost {
			req.Header.Set("Content-Type", ct)
		}
		w := httptest.NewRecorder()
		r.handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, w.Code, tc.want)
		}
	}
	// Through the real host, the same upload works.
	if w := r.do(t, http.MethodGet, "/api/files", nil, ""); w.Code != http.StatusOK {
		t.Fatalf("list through the guards: %d", w.Code)
	}
}

// deadlineRecorder records how often the handler slid the connection's deadlines.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	reads, writes int
}

func (d *deadlineRecorder) SetReadDeadline(time.Time) error  { d.reads++; return nil }
func (d *deadlineRecorder) SetWriteDeadline(time.Time) error { d.writes++; return nil }

func TestTransferDeadlinesSlidePerChunk(t *testing.T) {
	r := newFilesRig(t)

	// An upload fed one byte at a time must slide the read deadline on every read.
	payload, ct := multipartBody(t, "file", "slow.txt", []byte("hello"))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/files", iotest.OneByteReader(payload))
	req.Host = apiHost
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Origin", "https://"+apiHost)
	up := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.handler.ServeHTTP(up, req)
	if up.Code != http.StatusCreated {
		t.Fatalf("slow upload %d %s", up.Code, up.Body)
	}
	if up.reads < 10 {
		t.Errorf("read deadline slid %d times for a byte-at-a-time body", up.reads)
	}

	// A download big enough for several writes slides the write deadline on every chunk.
	big := bytes.Repeat([]byte("x"), 128<<10)
	w := uploadReq(t, r, "/api/files", "big.bin", big)
	var f library.File
	decode(t, w, &f)
	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/files/"+f.ID+"/download", nil)
	req.Host = apiHost
	down := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.handler.ServeHTTP(down, req)
	if down.Code != http.StatusOK || down.Body.Len() != len(big) {
		t.Fatalf("download %d, %d bytes", down.Code, down.Body.Len())
	}
	if down.writes < 3 { // one before the headers and at least one per chunk
		t.Errorf("write deadline slid %d times", down.writes)
	}
}

// diesAfter hands out its bytes and then fails the way a stalled connection's read deadline does.
type diesAfter struct {
	data []byte
	err  error
}

func (d *diesAfter) Read(p []byte) (int, error) {
	if len(d.data) == 0 {
		return 0, d.err
	}
	n := copy(p, d.data)
	d.data = d.data[n:]
	return n, nil
}

// A stalled upload is a 408, not a 500, and leaves nothing staged.
func TestUploadStalledMidFileIsATimeout(t *testing.T) {
	r := newFilesRig(t)
	payload, ct := multipartBody(t, "file", "slow.bin", bytes.Repeat([]byte("x"), 4096))
	half := payload.Bytes()[:payload.Len()/2]
	body := &diesAfter{data: half, err: &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/files", body)
	req.Host = apiHost
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Origin", "https://"+apiHost)
	w := httptest.NewRecorder()
	r.handler.ServeHTTP(w, req)
	if w.Code != http.StatusRequestTimeout || errorCode(t, w) != "timeout" {
		t.Fatalf("stalled upload %d %s", w.Code, w.Body)
	}
	if staged, _ := os.ReadDir(filepath.Join(r.dir, "files", ".incoming")); len(staged) != 0 {
		t.Fatalf("staging left behind: %v", staged)
	}
}

// A failure after a long upload still has a live write deadline to answer on.
func TestUploadFailureRefreshesTheWriteDeadline(t *testing.T) {
	r := newFilesRig(t, library.WithLimits(100, 150))
	payload, ct := multipartBody(t, "file", "big.bin", bytes.Repeat([]byte("x"), 101))
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/files", payload)
	req.Host = apiHost
	req.Header.Set("Content-Type", ct)
	req.Header.Set("Origin", "https://"+apiHost)
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	r.handler.ServeHTTP(w, req)
	if w.Code != http.StatusRequestEntityTooLarge || errorCode(t, w.ResponseRecorder) != "too_large" {
		t.Fatalf("over the cap: %d %s", w.Code, w.Body)
	}
	if w.writes == 0 {
		t.Error("the write deadline was not refreshed before the error reply")
	}
}
