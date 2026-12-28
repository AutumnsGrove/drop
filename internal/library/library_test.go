package library_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AutumnsGrove/parcel/internal/library"
	"github.com/AutumnsGrove/parcel/internal/store"
)

var noon = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

type rig struct {
	lib *library.Library
	st  *store.Store
	dir string
	now time.Time
}

func newRig(t *testing.T, opts ...library.Option) *rig {
	t.Helper()
	r := &rig{dir: t.TempDir(), now: noon}
	st, err := store.Open(t.Context(), filepath.Join(r.dir, "parcel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r.st = st
	all := append([]library.Option{
		library.WithClock(func() time.Time { return r.now }),
		library.WithIDs(counter()),
	}, opts...)
	lib, err := library.New(st, r.dir, all...)
	if err != nil {
		t.Fatal(err)
	}
	r.lib = lib
	return r
}

func counter() func() (string, error) {
	n := 0
	return func() (string, error) {
		n++
		return "id" + string(rune('a'+n-1)), nil
	}
}

func upload(t *testing.T, lib *library.Library, name string, body string, keep library.Keep) (library.File, error) {
	t.Helper()
	return lib.Upload(t.Context(), name, keep, strings.NewReader(body))
}

func TestCleanName(t *testing.T) {
	long := strings.Repeat("a", library.MaxNameBytes+1)
	for _, tc := range []struct {
		name, in, want string
	}{
		{"happy plain", "notes.txt", "notes.txt"},
		{"happy folders dropped", "dir/sub/photo.jpg", "photo.jpg"},
		{"happy windows path", `C:\Users\me\a.pdf`, "a.pdf"},
		{"happy trimmed", "  spaced.txt\t", "spaced.txt"},
		{"happy unicode", "ünïcode-日本語.txt", "ünïcode-日本語.txt"},
		{"happy dots inside", "archive.tar.gz", "archive.tar.gz"},
		{"bad empty", "", ""},
		{"bad spaces", "   ", ""},
		{"bad dot", ".", ""},
		{"bad dotdot", "..", ""},
		{"bad trailing slash", "dir/", ""},
		{"bad null", "a\x00b", ""},
		{"bad newline", "a\nb", ""},
		{"bad del", "a\x7fb", ""},
		{"bad invalid utf8", string([]byte{0xff, 0xfe, 'a'}), ""},
		{"bad too long", long, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := library.CleanName(tc.in)
			if tc.want == "" {
				if !errors.Is(err, library.ErrInvalidName) {
					t.Fatalf("%q gave %q %v, want ErrInvalidName", tc.in, got, err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("%q gave %q %v, want %q", tc.in, got, err, tc.want)
			}
		})
	}
}

func TestParseKeep(t *testing.T) {
	for in, want := range map[string]library.Keep{"1": "1", "7": "7", "30": "30", "keep": "keep"} {
		got, err := library.ParseKeep(in)
		if err != nil || got != want {
			t.Errorf("%q gave %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", " ", "2", "0", "07", "KEEP", "forever", "999999999999999999999"} {
		if _, err := library.ParseKeep(bad); !errors.Is(err, library.ErrInvalidKeep) {
			t.Errorf("%q accepted: %v", bad, err)
		}
	}
}

func TestKeepExpiry(t *testing.T) {
	day := int64(24 * 60 * 60)
	for keep, want := range map[library.Keep]int64{
		"1":    noon.Unix() + day,
		"7":    noon.Unix() + 7*day,
		"30":   noon.Unix() + 30*day,
		"keep": 0,
	} {
		got := keep.Expiry(noon)
		if want == 0 {
			if got != nil {
				t.Errorf("%s gave %d, want nil", keep, *got)
			}
			continue
		}
		if got == nil || *got != want {
			t.Errorf("%s gave %v, want %d", keep, got, want)
		}
	}
}

func TestUploadListOpenDeleteHappy(t *testing.T) {
	r := newRig(t)
	f, err := upload(t, r.lib, "notes.txt", "hello world", "")
	if err != nil {
		t.Fatal(err)
	}
	week := int64(7 * 24 * 3600)
	if f.Name != "notes.txt" || f.Size != 11 || f.AddedAt != noon.Unix() || f.ExpiresAt == nil || *f.ExpiresAt != noon.Unix()+week {
		t.Fatalf("record %+v", f)
	}
	info, err := os.Stat(filepath.Join(r.dir, "files", f.ID))
	if err != nil || info.Mode().Perm() != 0o600 || info.Size() != 11 {
		t.Fatalf("file on disk %v %v", info, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(r.dir, "files", ".incoming")); len(entries) != 0 {
		t.Fatalf("staging left behind: %v", entries)
	}
	list, err := r.lib.List(t.Context())
	if err != nil || len(list) != 1 || list[0].ID != f.ID {
		t.Fatalf("list %+v %v", list, err)
	}
	got, body, err := r.lib.Open(t.Context(), f.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(body)
	_ = body.Close()
	if err != nil || string(raw) != "hello world" || got.Name != "notes.txt" {
		t.Fatalf("opened %q %+v %v", raw, got, err)
	}
	if err := r.lib.Delete(t.Context(), f.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "files", f.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file still on disk: %v", err)
	}
	if _, _, err := r.lib.Open(t.Context(), f.ID); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("open after delete: %v", err)
	}
	if err := r.lib.Delete(t.Context(), f.ID); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
}

func TestListOrderAndEmptyJSON(t *testing.T) {
	r := newRig(t)
	list, err := r.lib.List(t.Context())
	if err != nil || list == nil {
		t.Fatalf("empty list %v %v", list, err)
	}
	if raw, _ := json.Marshal(list); string(raw) != "[]" {
		t.Fatalf("empty list JSON %s", raw)
	}
	var ids []string
	for _, name := range []string{"a", "b", "c"} {
		f, err := upload(t, r.lib, name, name, "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, f.ID)
		r.now = r.now.Add(time.Minute)
	}
	list, _ = r.lib.List(t.Context())
	if len(list) != 3 || list[0].ID != ids[2] || list[2].ID != ids[0] {
		t.Fatalf("order %+v", list)
	}
}

func TestUploadWholeFileNameAndUnicode(t *testing.T) {
	r := newRig(t)
	f, err := upload(t, r.lib, "../photos/Été 2026 (1).jpg", strings.Repeat("x", 128), "")
	if err != nil || f.Name != "Été 2026 (1).jpg" {
		t.Fatalf("got %+v %v", f, err)
	}
}

func TestUploadBadRoutes(t *testing.T) {
	r := newRig(t, library.WithLimits(100, 150))
	if _, err := upload(t, r.lib, "..", "x", ""); !errors.Is(err, library.ErrInvalidName) {
		t.Fatalf("bad name: %v", err)
	}
	if _, err := upload(t, r.lib, "a.txt", "x", "sometimes"); !errors.Is(err, library.ErrInvalidKeep) {
		t.Fatalf("bad keep: %v", err)
	}
	if _, err := upload(t, r.lib, "big.bin", strings.Repeat("x", 101), ""); !errors.Is(err, library.ErrTooLarge) {
		t.Fatalf("over per-file cap: %v", err)
	}
	if _, err := upload(t, r.lib, "ok.txt", strings.Repeat("x", 80), ""); err != nil {
		t.Fatal(err)
	}
	// 80 + 80 is over the 150 total even though each is under the 100 per-file cap.
	if _, err := upload(t, r.lib, "second.txt", strings.Repeat("x", 80), ""); !errors.Is(err, library.ErrFull) {
		t.Fatalf("over total: %v", err)
	}
	// A file that fits exactly is still accepted.
	if _, err := upload(t, r.lib, "fits.txt", strings.Repeat("x", 70), ""); err != nil {
		t.Fatal(err)
	}
	list, _ := r.lib.List(t.Context())
	if len(list) != 2 {
		t.Fatalf("records %+v", list)
	}
	files, _ := os.ReadDir(filepath.Join(r.dir, "files"))
	if len(files) != 3 { // two files plus .incoming
		t.Fatalf("disk left behind: %v", files)
	}
	if staged, _ := os.ReadDir(filepath.Join(r.dir, "files", ".incoming")); len(staged) != 0 {
		t.Fatalf("staging left behind: %v", staged)
	}
}

type failingReader struct{ n int }

func (f *failingReader) Read(p []byte) (int, error) {
	if f.n <= 0 {
		return 0, errors.New("connection dropped")
	}
	n := min(len(p), f.n)
	f.n -= n
	return n, nil
}

func TestUploadSadRoutes(t *testing.T) {
	r := newRig(t)
	if _, err := r.lib.Upload(t.Context(), "drop.bin", "", &failingReader{n: 50}); err == nil {
		t.Fatal("dropped upload accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.lib.Upload(ctx, "cancel.bin", "", strings.NewReader("data")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled upload: %v", err)
	}
	if staged, _ := os.ReadDir(filepath.Join(r.dir, "files", ".incoming")); len(staged) != 0 {
		t.Fatalf("staging left behind: %v", staged)
	}
	if list, _ := r.lib.List(t.Context()); len(list) != 0 {
		t.Fatalf("records left behind: %+v", list)
	}
}

func TestUploadWontOverwriteAnExistingFile(t *testing.T) {
	r := newRig(t)
	same := func() (string, error) { return "same", nil }
	lib, err := library.New(r.st, r.dir, library.WithClock(func() time.Time { return r.now }), library.WithIDs(same))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = upload(t, lib, "one.txt", "first", ""); err != nil {
		t.Fatal(err)
	}
	if _, err = upload(t, lib, "two.txt", "second", ""); err == nil {
		t.Fatal("a duplicate id overwrote a file")
	}
	_, body, err := lib.Open(t.Context(), "same")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(body)
	_ = body.Close()
	if string(raw) != "first" {
		t.Fatalf("contents changed to %q", raw)
	}
}

func TestDefaultKeep(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	if k, err := r.lib.DefaultKeep(ctx); err != nil || k != library.KeepWeek {
		t.Fatalf("default %q %v", k, err)
	}
	if err := r.lib.SetDefaultKeep(ctx, "nope"); !errors.Is(err, library.ErrInvalidKeep) {
		t.Fatalf("bad default accepted: %v", err)
	}
	if err := r.lib.SetDefaultKeep(ctx, "30"); err != nil {
		t.Fatal(err)
	}
	f, err := upload(t, r.lib, "a.txt", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := f.ExpiresAt; got == nil || *got != noon.Unix()+30*24*3600 {
		t.Fatalf("expiry from default %v", got)
	}
	one, err := upload(t, r.lib, "b.txt", "x", "1")
	if err != nil {
		t.Fatal(err)
	}
	if got := one.ExpiresAt; got == nil || *got != noon.Unix()+24*3600 {
		t.Fatalf("explicit keep overridden by default %v", got)
	}
	// A bad value written by hand falls back to the default instead of breaking uploads.
	if err := r.st.SetSetting(ctx, "default_keep", "weird"); err != nil {
		t.Fatal(err)
	}
	if k, err := r.lib.DefaultKeep(ctx); err != nil || k != library.KeepWeek {
		t.Fatalf("broken setting %q %v", k, err)
	}
}

func TestSetKeepCountsFromNow(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	f, err := upload(t, r.lib, "a.txt", "x", "7")
	if err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(3 * 24 * time.Hour)
	got, err := r.lib.SetKeep(ctx, f.ID, "30")
	if err != nil {
		t.Fatal(err)
	}
	// Counted from the moment picked (now), not from upload time.
	if want := r.now.Unix() + 30*24*3600; got.ExpiresAt == nil || *got.ExpiresAt != want {
		t.Fatalf("expiry %v want %d", got.ExpiresAt, want)
	}
	if got, err = r.lib.SetKeep(ctx, f.ID, "keep"); err != nil || got.ExpiresAt != nil {
		t.Fatalf("keep %+v %v", got, err)
	}
	if _, err := r.lib.SetKeep(ctx, f.ID, "2"); !errors.Is(err, library.ErrInvalidKeep) {
		t.Fatalf("bad keep: %v", err)
	}
	if _, err := r.lib.SetKeep(ctx, "missing", "7"); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	// An expired file is gone even if the sweep has not run yet.
	r.now = r.now.Add(time.Hour)
	if _, err := r.lib.SetKeep(ctx, f.ID, "1"); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(25 * time.Hour)
	if _, err := r.lib.SetKeep(ctx, f.ID, "1"); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("expired: %v", err)
	}
}

func TestExpiryAndSweep(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	short, err := upload(t, r.lib, "short.txt", "x", "1")
	if err != nil {
		t.Fatal(err)
	}
	long, err := upload(t, r.lib, "long.txt", "y", "keep")
	if err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(2 * 24 * time.Hour)
	list, _ := r.lib.List(ctx)
	if len(list) != 1 || list[0].ID != long.ID {
		t.Fatalf("list after expiry %+v", list)
	}
	if _, _, err := r.lib.Open(ctx, short.ID); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("open expired: %v", err)
	}
	if n, err := r.lib.Sweep(ctx); err != nil || n != 1 {
		t.Fatalf("sweep removed %d, %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "files", short.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired file still on disk: %v", err)
	}
	if ids, _ := r.st.FileIDs(ctx); len(ids) != 1 || !ids[long.ID] {
		t.Fatalf("records after sweep %v", ids)
	}
	if n, err := r.lib.Sweep(ctx); err != nil || n != 0 {
		t.Fatalf("second sweep %d %v", n, err)
	}
}

func TestOpenMissingFileDropsTheGhostRecord(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	f, err := upload(t, r.lib, "gone.txt", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.dir, "files", f.ID)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.lib.Open(ctx, f.ID); !errors.Is(err, library.ErrNotFound) {
		t.Fatalf("open missing: %v", err)
	}
	if ids, _ := r.st.FileIDs(ctx); len(ids) != 0 {
		t.Fatalf("ghost record kept: %v", ids)
	}
}

func TestOpenRefusesHostileIDs(t *testing.T) {
	r := newRig(t)
	for _, id := range []string{"", "../../etc/passwd", "a/b", "id1\x00"} {
		if _, _, err := r.lib.Open(t.Context(), id); !errors.Is(err, library.ErrNotFound) {
			t.Errorf("%q gave %v", id, err)
		}
	}
}

func TestCleanOrphans(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	f, err := upload(t, r.lib, "kept.txt", "x", "")
	if err != nil {
		t.Fatal(err)
	}
	stray := filepath.Join(r.dir, "files", "stray")
	part := filepath.Join(r.dir, "files", ".incoming", "upload-1.part")
	for _, p := range []string{stray, part} {
		if err := os.WriteFile(p, []byte("junk"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.lib.CleanOrphans(ctx); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{stray, part} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s kept: %v", p, err)
		}
	}
	if _, err := os.Stat(filepath.Join(r.dir, "files", f.ID)); err != nil {
		t.Fatalf("recorded file removed: %v", err)
	}
}

func TestUsedBytes(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	if used, err := r.lib.Used(ctx); err != nil || used != 0 {
		t.Fatalf("empty %d %v", used, err)
	}
	for _, body := range []string{"12345", "123"} {
		if _, err := upload(t, r.lib, "a.txt", body, "1"); err != nil {
			t.Fatal(err)
		}
	}
	if used, err := r.lib.Used(ctx); err != nil || used != 8 {
		t.Fatalf("used %d %v", used, err)
	}
	// Expired but not yet swept still takes space.
	r.now = r.now.Add(2 * 24 * time.Hour)
	if used, err := r.lib.Used(ctx); err != nil || used != 8 {
		t.Fatalf("used with expired %d %v", used, err)
	}
}

func TestEmptyFileIsAllowed(t *testing.T) {
	r := newRig(t)
	f, err := upload(t, r.lib, "empty.txt", "", "")
	if err != nil || f.Size != 0 {
		t.Fatalf("empty upload %+v %v", f, err)
	}
}

func TestUploadEnforcesTheDefaultLimits(t *testing.T) {
	// The shipped constants, not the test rig's: 2 GB per file and 35 GB total (D9, D13).
	if library.MaxFileBytes != 2<<30 || library.TotalBytes != 35<<30 {
		t.Fatalf("limits are %d and %d", library.MaxFileBytes, library.TotalBytes)
	}
}

func FuzzCleanName(f *testing.F) {
	for _, seed := range []string{"notes.txt", "dir/a", `a\b`, "..", "", "a\x00b", "ünï.txt", strings.Repeat("x", 300)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		name, err := library.CleanName(raw)
		if err != nil {
			return
		}
		if name == "" || name == "." || name == ".." || len(name) > library.MaxNameBytes {
			t.Fatalf("%q became %q", raw, name)
		}
		if strings.ContainsAny(name, "/\\\x00\n\r") {
			t.Fatalf("%q became %q", raw, name)
		}
		again, err := library.CleanName(name)
		if err != nil || again != name {
			t.Fatalf("cleaning %q again gave %q %v", name, again, err)
		}
	})
}

func FuzzParseKeep(f *testing.F) {
	for _, seed := range []string{"1", "7", "30", "keep", "", "2", "KEEP", strings.Repeat("9", 100)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		k, err := library.ParseKeep(raw)
		if err != nil {
			return
		}
		if !k.Valid() {
			t.Fatalf("%q accepted as %q, which is not valid", raw, k)
		}
		if got := k.Expiry(noon); (k == library.KeepForever) != (got == nil) {
			t.Fatalf("%q expiry %v", k, got)
		}
	})
}

// A cancelled context in the middle of a slow upload leaves nothing behind.
func TestUploadCancelledMidStream(t *testing.T) {
	r := newRig(t)
	ctx, cancel := context.WithCancel(t.Context())
	pr, pw := io.Pipe()
	go func() {
		_, _ = pw.Write(bytes.Repeat([]byte("x"), 10))
		cancel()
		_, _ = pw.Write(bytes.Repeat([]byte("y"), 10))
		_ = pw.Close()
	}()
	_, err := r.lib.Upload(ctx, "slow.bin", "", pr)
	if err == nil {
		t.Fatal("cancelled upload accepted")
	}
	if staged, _ := os.ReadDir(filepath.Join(r.dir, "files", ".incoming")); len(staged) != 0 {
		t.Fatalf("staging left behind: %v", staged)
	}
}

// Run sweeps once at start, before the first ticker tick (D16).
func TestRunSweepsAtStart(t *testing.T) {
	r := newRig(t)
	short, err := upload(t, r.lib, "short.txt", "x", "1")
	if err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(2 * 24 * time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.lib.Run(ctx, time.Hour)
	}()
	waitFor(t, func() bool {
		ids, _ := r.st.FileIDs(t.Context())
		return len(ids) == 0
	})
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop when cancelled")
	}
	if _, err := os.Stat(filepath.Join(r.dir, "files", short.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired bytes still there: %v", err)
	}
}

// waitFor polls a condition a goroutine is expected to reach; the deadline keeps a stuck test failing
// instead of hanging.
func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(time.Millisecond)
	}
}
