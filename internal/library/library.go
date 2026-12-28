// Package library keeps uploaded files: the bytes on disk and the records in the database.
//
// A file is stored at data/files/<id>, where the id is 128 random bits (D13); the name the person gave
// it lives only in the record. An upload is streamed to data/files/.incoming, synced, linked into place
// without overwriting, and only then recorded. Deletion drops the record first and the bytes second,
// so a crash in between leaves an orphan that CleanOrphans removes at the next start, never a ghost
// record.
package library

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AutumnsGrove/parcel/internal/share"
	"github.com/AutumnsGrove/parcel/internal/store"
)

const (
	// MaxFileBytes is the per-file cap (D9).
	MaxFileBytes int64 = 2 << 30
	// TotalBytes is the cap on all files together (D9).
	TotalBytes int64 = 35 << 30
	// MaxNameBytes is the longest display name kept, in bytes.
	MaxNameBytes = 255
)

// Errors the HTTP layer turns into status codes.
var (
	ErrTooLarge    = errors.New("the file is larger than the limit")
	ErrFull        = errors.New("there is no room left")
	ErrInvalidName = errors.New("the file name is not usable")
	ErrInvalidKeep = errors.New("the keep choice is not one of 1, 7, 30 or keep")
	ErrNotFound    = errors.New("no such file")
)

// Keep is how long a file stays: one day, a week, a month or until deleted.
type Keep string

const (
	// KeepDay keeps a file for one day.
	KeepDay Keep = "1"
	// KeepWeek keeps a file for seven days.
	KeepWeek Keep = "7"
	// KeepMonth keeps a file for thirty days.
	KeepMonth Keep = "30"
	// KeepForever keeps a file until it is deleted.
	KeepForever Keep = "keep"
	// DefaultKeep is what a new upload gets when it does not pick (D7).
	DefaultKeep = KeepWeek
)

// Valid reports whether k is one of the four choices.
func (k Keep) Valid() bool {
	switch k {
	case KeepDay, KeepWeek, KeepMonth, KeepForever:
		return true
	}
	return false
}

// Expiry is the Unix second the file expires at, or nil for KeepForever.
func (k Keep) Expiry(now time.Time) *int64 {
	var days int
	switch k {
	case KeepDay:
		days = 1
	case KeepWeek:
		days = 7
	case KeepMonth:
		days = 30
	default:
		return nil
	}
	at := now.Add(time.Duration(days) * 24 * time.Hour).Unix()
	return &at
}

// ParseKeep reads one of "1", "7", "30" or "keep".
func ParseKeep(s string) (Keep, error) {
	k := Keep(s)
	if !k.Valid() {
		return "", ErrInvalidKeep
	}
	return k, nil
}

// CleanName turns a client-supplied file name into something safe to show and keep. It drops any
// directory part (both slash styles), trims surrounding spaces and refuses names that are empty, a
// dot, contain control characters, are not UTF-8, or are too long.
func CleanName(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", ErrInvalidName
	}
	if i := strings.LastIndexAny(raw, `/\`); i >= 0 {
		raw = raw[i+1:]
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "." || raw == ".." || len(raw) > MaxNameBytes {
		return "", ErrInvalidName
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "", ErrInvalidName
		}
	}
	return raw, nil
}

// File is one file's record, as the API and the screen see it.
type File struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Size      int64      `json:"size"`
	AddedAt   int64      `json:"addedAt"`
	ExpiresAt *int64     `json:"expiresAt"`
	Share     *ShareInfo `json:"share"`
}

// Library is the files directory plus the store.
type Library struct {
	store              *store.Store
	files              string
	incoming           string
	maxFile            int64
	total              int64
	now                func() time.Time
	newID              func() (string, error)
	client             *share.Client
	passwordIterations int
}

// Option changes a Library at construction, for tests.
type Option func(*Library)

// WithClock replaces the wall clock.
func WithClock(now func() time.Time) Option { return func(l *Library) { l.now = now } }

// WithIDs replaces the id generator.
func WithIDs(newID func() (string, error)) Option { return func(l *Library) { l.newID = newID } }

// WithLimits replaces the two byte caps.
func WithLimits(maxFile, total int64) Option {
	return func(l *Library) { l.maxFile, l.total = maxFile, total }
}

// WithSharing connects the library to the share Worker. Nil leaves sharing off.
func WithSharing(c *share.Client) Option { return func(l *Library) { l.client = c } }

// WithPasswordIterations replaces the PBKDF2 work factor for link passwords, for tests.
func WithPasswordIterations(n int) Option {
	return func(l *Library) { l.passwordIterations = n }
}

// New makes the files directories under dataDir and returns the library.
func New(st *store.Store, dataDir string, opts ...Option) (*Library, error) {
	l := &Library{
		store:              st,
		files:              filepath.Join(dataDir, "files"),
		incoming:           filepath.Join(dataDir, "files", ".incoming"),
		maxFile:            MaxFileBytes,
		total:              TotalBytes,
		now:                time.Now,
		newID:              randomID,
		passwordIterations: DefaultPasswordIterations,
	}
	for _, o := range opts {
		o(l)
	}
	for _, d := range []string{l.files, l.incoming} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("make files directory: %w", err)
		}
	}
	return l, nil
}

func randomID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:])), nil
}

// List returns the unexpired files, newest first. It is never nil, so it marshals as [].
func (l *Library) List(ctx context.Context) ([]File, error) {
	rows, err := l.store.ListFiles(ctx, l.now().Unix())
	if err != nil {
		return nil, err
	}
	shares, err := l.store.ListShares(ctx)
	if err != nil {
		return nil, err
	}
	byFile := make(map[string]store.Share, len(shares))
	for _, sh := range shares {
		byFile[sh.FileID] = sh
	}
	out := make([]File, 0, len(rows))
	for _, r := range rows {
		f := file(r)
		if sh, ok := byFile[r.ID]; ok {
			info := l.shareInfo(sh)
			f.Share = &info
		}
		out = append(out, f)
	}
	return out, nil
}

// Upload streams r into a staged file and publishes it under name, kept as keep asks (empty means
// the stored default). Over the per-file cap it stops mid-stream with ErrTooLarge; over the total
// cap it refuses at the last step with ErrFull. Nothing is recorded or left on disk on any error.
func (l *Library) Upload(ctx context.Context, rawName string, keep Keep, r io.Reader) (File, error) {
	name, err := CleanName(rawName)
	if err != nil {
		return File{}, err
	}
	if keep == "" {
		if keep, err = l.DefaultKeep(ctx); err != nil {
			return File{}, err
		}
	} else if !keep.Valid() {
		return File{}, ErrInvalidKeep
	}
	// A cheap refusal when the meter is already full; the writer transaction enforces it for real (D14).
	used, err := l.store.UsedBytes(ctx)
	if err != nil {
		return File{}, err
	}
	if used >= l.total {
		return File{}, ErrFull
	}
	staged, size, err := l.stage(ctx, r)
	if err != nil {
		return File{}, err
	}
	return l.publish(ctx, staged, name, size, keep)
}

func (l *Library) stage(ctx context.Context, r io.Reader) (path string, size int64, err error) {
	f, err := os.CreateTemp(l.incoming, "upload-*.part")
	if err != nil {
		return "", 0, fmt.Errorf("stage upload: %w", err)
	}
	path = f.Name()
	discard := func() {
		_ = f.Close()
		_ = os.Remove(path)
	}
	n, err := io.Copy(f, &ctxReader{ctx: ctx, r: io.LimitReader(r, l.maxFile+1)})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		discard()
		return "", 0, fmt.Errorf("receive upload: %w", err)
	}
	if n > l.maxFile {
		discard()
		return "", 0, ErrTooLarge
	}
	if err := f.Sync(); err != nil {
		discard()
		return "", 0, fmt.Errorf("sync upload: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return "", 0, fmt.Errorf("close upload: %w", err)
	}
	return path, n, nil
}

func (l *Library) publish(ctx context.Context, staged, name string, size int64, keep Keep) (File, error) {
	id, err := l.newID()
	if err != nil {
		_ = os.Remove(staged)
		return File{}, err
	}
	final := l.path(id)
	// A hard link never replaces an existing file, so a repeated id fails instead of clobbering.
	if err := os.Link(staged, final); err != nil {
		_ = os.Remove(staged)
		return File{}, fmt.Errorf("place upload: %w", err)
	}
	_ = os.Remove(staged)
	// The link is a directory entry of its own: sync the files directory before the record commits,
	// or a power cut can keep the record and lose the doorway to its bytes.
	if err := syncDir(l.files); err != nil {
		_ = os.Remove(final)
		return File{}, fmt.Errorf("sync files directory: %w", err)
	}
	now := l.now()
	rec := File{ID: id, Name: name, Size: size, AddedAt: now.Unix(), ExpiresAt: keep.Expiry(now)}
	if err := l.store.AddFile(ctx, storeRow(rec), l.total); err != nil {
		_ = os.Remove(final)
		if errors.Is(err, store.ErrCap) {
			return File{}, ErrFull
		}
		return File{}, fmt.Errorf("record upload: %w", err)
	}
	return rec, nil
}

// Open returns an unexpired file's record and an open handle; the caller closes it. A record whose
// bytes have gone is dropped and reported as ErrNotFound.
func (l *Library) Open(ctx context.Context, id string) (File, *os.File, error) {
	row, err := l.store.GetFile(ctx, id, l.now().Unix())
	if errors.Is(err, store.ErrNotFound) {
		return File{}, nil, ErrNotFound
	}
	if err != nil {
		return File{}, nil, err
	}
	f, err := os.Open(l.path(row.ID))
	if errors.Is(err, fs.ErrNotExist) {
		_ = l.store.DeleteFile(ctx, row.ID)
		return File{}, nil, ErrNotFound
	}
	if err != nil {
		return File{}, nil, fmt.Errorf("open file: %w", err)
	}
	return file(row), f, nil
}

// Delete removes a file's record and then its bytes. A record that is already gone is ErrNotFound.
// A shared file's link is revoked first, so deleting never leaves a working link to a deleted file.
func (l *Library) Delete(ctx context.Context, id string) error {
	if err := l.removeShareForFile(ctx, id); err != nil {
		return err
	}
	err := l.store.DeleteFile(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := os.Remove(l.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove file: %w", err)
	}
	return nil
}

// SetKeep changes how long a file is kept, counting from now (D15). An expired file is ErrNotFound.
func (l *Library) SetKeep(ctx context.Context, id string, keep Keep) (File, error) {
	if !keep.Valid() {
		return File{}, ErrInvalidKeep
	}
	now := l.now()
	row, err := l.store.GetFile(ctx, id, now.Unix())
	if errors.Is(err, store.ErrNotFound) {
		return File{}, ErrNotFound
	}
	if err != nil {
		return File{}, err
	}
	// A shared link expires with its file, so the Worker's copy of the record follows the change.
	// Look it up before touching anything: a lookup error must leave the expiry alone.
	sh, shareErr := l.store.GetShareByFile(ctx, id)
	shared := shareErr == nil
	if shared && l.client == nil {
		return File{}, ErrSharingOff
	}
	if shareErr != nil && !errors.Is(shareErr, store.ErrNotFound) {
		return File{}, shareErr
	}
	at := keep.Expiry(now)
	old := row.ExpiresAt
	if serr := l.store.SetExpiry(ctx, row.ID, at); serr != nil {
		if errors.Is(serr, store.ErrNotFound) {
			return File{}, ErrNotFound
		}
		return File{}, serr
	}
	row.ExpiresAt = at
	rec := file(row)
	if shared {
		info := l.shareInfo(sh)
		rec.Share = &info
		if perr := l.putMeta(ctx, sh.ID, rec, sh.CreatedAt, linkPasswordOf(sh)); perr != nil {
			// The request may have been cancelled mid-call; the rollback must still happen.
			rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), metaTimeout)
			defer cancel()
			if rerr := l.store.SetExpiry(rollbackCtx, row.ID, old); rerr != nil {
				slog.Error("restore expiry", "err", rerr)
			}
			return File{}, perr
		}
	}
	return rec, nil
}

// Used is the sum of every record's size: space is not free until a file is swept.
func (l *Library) Used(ctx context.Context) (int64, error) { return l.store.UsedBytes(ctx) }

// Now is the clock's current Unix second, the same clock the records were stamped with.
func (l *Library) Now() int64 { return l.now().Unix() }

// Limits are the two byte caps in force.
type Limits struct {
	// MaxFile is the per-file cap.
	MaxFile int64
	// Total is the cap on all files together.
	Total int64
}

// Limits reports the caps in force, which are the shipped constants unless a test changed them.
func (l *Library) Limits() Limits { return Limits{MaxFile: l.maxFile, Total: l.total} }

const settingDefaultKeep = "default_keep"

// DefaultKeep is the keep choice new uploads get when they do not pick. A missing or unreadable
// setting falls back to KeepWeek rather than breaking uploads.
func (l *Library) DefaultKeep(ctx context.Context) (Keep, error) {
	v, ok, err := l.store.Setting(ctx, settingDefaultKeep)
	if err != nil {
		return "", err
	}
	if !ok || !Keep(v).Valid() {
		return DefaultKeep, nil
	}
	return Keep(v), nil
}

// SetDefaultKeep stores the keep choice new uploads get.
func (l *Library) SetDefaultKeep(ctx context.Context, keep Keep) error {
	if !keep.Valid() {
		return ErrInvalidKeep
	}
	return l.store.SetSetting(ctx, settingDefaultKeep, string(keep))
}

// Sweep deletes files whose time is up: the record first, then the bytes, so a crash between the
// two leaves an orphan rather than a ghost record. The delete only takes a row that is still expired,
// so a keep change made in between keeps its file. It returns how many were removed.
func (l *Library) Sweep(ctx context.Context) (int, error) {
	now := l.now().Unix()
	ids, err := l.store.ExpiredFileIDs(ctx, now)
	if err != nil {
		return 0, err
	}
	removed := 0
	var firstErr error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		gone, err := l.store.DeleteExpiredFile(ctx, id, now)
		if err != nil {
			firstErr = errors.Join(firstErr, err)
			continue
		}
		if !gone {
			continue
		}
		if err := os.Remove(l.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			firstErr = errors.Join(firstErr, fmt.Errorf("remove %s: %w", id, err))
		}
		removed++
		// A shared link stops with its file. If the Worker cannot be reached now, the share row
		// stays and sweepShares retries; the Worker also refuses the link past its own expiry.
		if err := l.removeShareForFile(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			firstErr = errors.Join(firstErr, err)
		}
	}
	if err := l.sweepShares(ctx); err != nil {
		firstErr = errors.Join(firstErr, err)
	}
	return removed, firstErr
}

// CleanOrphans removes leftover staged uploads and any file on disk with no record. It runs once at
// start, before anything is uploading.
func (l *Library) CleanOrphans(ctx context.Context) error {
	known, err := l.store.FileIDs(ctx)
	if err != nil {
		return err
	}
	staged, err := os.ReadDir(l.incoming)
	if err != nil {
		return fmt.Errorf("read staging directory: %w", err)
	}
	for _, e := range staged {
		if !e.IsDir() {
			_ = os.Remove(filepath.Join(l.incoming, e.Name()))
		}
	}
	entries, err := os.ReadDir(l.files)
	if err != nil {
		return fmt.Errorf("read files directory: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || known[e.Name()] {
			continue
		}
		if err := os.Remove(filepath.Join(l.files, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("remove orphan %s: %w", e.Name(), err)
		}
	}
	return nil
}

// Run sweeps once now, then every interval until ctx is done (D16). Start it in a goroutine after
// CleanOrphans.
func (l *Library) Run(ctx context.Context, every time.Duration) {
	l.sweepAndLog(ctx)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.sweepAndLog(ctx)
		}
	}
}

func (l *Library) sweepAndLog(ctx context.Context) {
	n, err := l.Sweep(ctx)
	if err != nil {
		slog.Error("sweep files", "err", err)
	}
	if n > 0 {
		slog.Info("expired files removed", "count", n)
	}
}

func (l *Library) path(id string) string { return filepath.Join(l.files, id) }

// syncDir flushes a directory's entries (a link or a remove) to disk.
func syncDir(path string) error {
	d, err := os.Open(path) //nolint:gosec // our own data directory
	if err != nil {
		return err
	}
	err = errors.Join(d.Sync(), d.Close())
	return err
}

func file(r store.File) File {
	return File{ID: r.ID, Name: r.Name, Size: r.Size, AddedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt}
}

func storeRow(f File) store.File {
	return store.File{ID: f.ID, Name: f.Name, Size: f.Size, CreatedAt: f.AddedAt, ExpiresAt: f.ExpiresAt}
}

// ctxReader stops a copy when the request is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
