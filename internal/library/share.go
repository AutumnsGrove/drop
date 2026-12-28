package library

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"
	"unicode/utf8"

	"github.com/AutumnsGrove/parcel/internal/store"
)

// Share link limits and timeouts. The Worker enforces the same caps (worker/src/validate.ts).
const (
	// DefaultPasswordIterations is the PBKDF2-SHA256 work factor for link passwords (D26).
	DefaultPasswordIterations = 600_000
	// MaxPasswordBytes is the longest link password accepted, in bytes.
	MaxPasswordBytes  = 256
	passwordSaltBytes = 16
	passwordHashBytes = 32
	metaTimeout       = 20 * time.Second
	fileTimeout       = 2 * time.Hour
	deleteTimeout     = 30 * time.Second
)

// Sharing errors the HTTP layer turns into status codes.
var (
	// ErrSharingOff means PARCEL_WORKER_URL and PARCEL_WORKER_SECRET are not both set.
	ErrSharingOff = errors.New("sharing is not configured")
	// ErrNoShare means the file has no share link.
	ErrNoShare = errors.New("this file is not shared")
	// ErrBadPassword means the password is empty where one is needed, too long or not UTF-8.
	ErrBadPassword = errors.New("the password is not usable")
)

// ShareInfo is the live link for a file, as the API and the screen see it.
type ShareInfo struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	HasPassword bool   `json:"hasPassword"`
	CreatedAt   int64  `json:"createdAt"`
}

// linkMeta is the record the Worker stores and validates (worker/src/validate.ts).
type linkMeta struct {
	V        int           `json:"v"`
	Name     string        `json:"name"`
	Size     int64         `json:"size"`
	Created  int64         `json:"created"`
	Expires  *int64        `json:"expires"`
	Password *linkPassword `json:"password,omitempty"`
}

type linkPassword struct {
	Salt       string `json:"salt"`
	Hash       string `json:"hash"`
	Iterations int    `json:"iterations"`
}

// Sharing reports whether the share Worker is configured.
func (l *Library) Sharing() bool { return l.client != nil }

// CreateShare puts a copy of the file on the Worker and records the link. A file has at most one
// share; asking again returns the existing one and created=false. password may be empty (D6).
func (l *Library) CreateShare(ctx context.Context, fileID, password string) (info ShareInfo, created bool, err error) {
	if l.client == nil {
		return ShareInfo{}, false, ErrSharingOff
	}
	if err = checkPassword(password); err != nil {
		return ShareInfo{}, false, err
	}
	now := l.now()
	row, err := l.store.GetFile(ctx, fileID, now.Unix())
	if errors.Is(err, store.ErrNotFound) {
		return ShareInfo{}, false, ErrNotFound
	}
	if err != nil {
		return ShareInfo{}, false, err
	}
	if existing, gerr := l.store.GetShareByFile(ctx, fileID); gerr == nil {
		return l.shareInfo(existing), false, nil
	} else if !errors.Is(gerr, store.ErrNotFound) {
		return ShareInfo{}, false, gerr
	}
	id, err := l.newID()
	if err != nil {
		return ShareInfo{}, false, err
	}
	salt, hash, err := hashPassword(password, l.passwordIterations)
	if err != nil {
		return ShareInfo{}, false, err
	}
	iterations := 0
	if len(hash) > 0 {
		iterations = l.passwordIterations
	}
	rec := file(row)
	pw := passwordOf(salt, hash, iterations)

	// The record goes first so the Worker has somewhere to put the file; a partial upload is
	// removed again on any failure below.
	if err = l.putMeta(ctx, id, rec, now.Unix(), pw); err != nil {
		l.discardShare(ctx, id)
		return ShareInfo{}, false, err
	}
	sum, size, err := hashFile(l.path(fileID))
	if err != nil {
		l.discardShare(ctx, id)
		if errors.Is(err, os.ErrNotExist) {
			return ShareInfo{}, false, ErrNotFound
		}
		return ShareInfo{}, false, err
	}
	if size != row.Size {
		l.discardShare(ctx, id)
		return ShareInfo{}, false, fmt.Errorf("share: file size changed on disk")
	}
	fileCtx, cancel := context.WithTimeout(ctx, fileTimeout)
	err = l.client.Put(fileCtx, "/api/shares/"+id+"/file", "application/octet-stream", sum, size, func() (io.ReadCloser, error) {
		return os.Open(l.path(fileID)) //nolint:gosec // our own data directory
	})
	cancel()
	if err != nil {
		l.discardShare(ctx, id)
		return ShareInfo{}, false, err
	}
	sh := store.Share{
		ID: id, FileID: fileID, CreatedAt: now.Unix(),
		PasswordSalt: salt, PasswordHash: hash, PasswordIterations: iterations,
	}
	if err := l.store.AddShare(ctx, sh); err != nil {
		l.discardShare(ctx, id)
		if errors.Is(err, store.ErrExists) {
			// Another request made the link first; keep that one.
			if existing, getErr := l.store.GetShareByFile(ctx, fileID); getErr == nil {
				return l.shareInfo(existing), false, nil
			}
		}
		return ShareInfo{}, false, err
	}
	return l.shareInfo(sh), true, nil
}

// SetSharePassword sets or clears (empty password) the link's password. It updates the Worker
// first, so a refused update leaves the server's copy as it was.
func (l *Library) SetSharePassword(ctx context.Context, fileID, password string) (ShareInfo, error) {
	if l.client == nil {
		return ShareInfo{}, ErrSharingOff
	}
	if err := checkPassword(password); err != nil {
		return ShareInfo{}, err
	}
	sh, err := l.store.GetShareByFile(ctx, fileID)
	if errors.Is(err, store.ErrNotFound) {
		return ShareInfo{}, ErrNoShare
	}
	if err != nil {
		return ShareInfo{}, err
	}
	row, err := l.store.GetFile(ctx, fileID, l.now().Unix())
	if errors.Is(err, store.ErrNotFound) {
		return ShareInfo{}, ErrNotFound
	}
	if err != nil {
		return ShareInfo{}, err
	}
	salt, hash, err := hashPassword(password, l.passwordIterations)
	if err != nil {
		return ShareInfo{}, err
	}
	iterations := 0
	if len(hash) > 0 {
		iterations = l.passwordIterations
	}
	oldMeta := linkPasswordOf(sh)
	if err := l.putMeta(ctx, sh.ID, file(row), sh.CreatedAt, passwordOf(salt, hash, iterations)); err != nil {
		return ShareInfo{}, err
	}
	if serr := l.store.SetSharePassword(ctx, fileID, salt, hash, iterations); serr != nil {
		// Restore even if the request context that triggered this failure is already done.
		restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), metaTimeout)
		defer cancel()
		if restoreErr := l.putMeta(restoreCtx, sh.ID, file(row), sh.CreatedAt, oldMeta); restoreErr != nil {
			slog.Error("restore share record", "err", restoreErr)
		}
		return ShareInfo{}, serr
	}
	sh.PasswordSalt, sh.PasswordHash, sh.PasswordIterations = salt, hash, iterations
	return l.shareInfo(sh), nil
}

// RevokeShare removes the link's copy from the Worker and then its record. If the Worker cannot
// be reached the record stays, so the revocation can be retried.
func (l *Library) RevokeShare(ctx context.Context, fileID string) error {
	if l.client == nil {
		return ErrSharingOff
	}
	sh, err := l.store.GetShareByFile(ctx, fileID)
	if errors.Is(err, store.ErrNotFound) {
		return ErrNoShare
	}
	if err != nil {
		return err
	}
	if err := l.deleteRemote(ctx, sh.ID); err != nil {
		return err
	}
	return l.store.DeleteShare(ctx, fileID)
}

// shareInfo is the API shape for a row.
func (l *Library) shareInfo(sh store.Share) ShareInfo {
	url := ""
	if l.client != nil {
		url = l.client.Link(sh.ID)
	}
	return ShareInfo{ID: sh.ID, URL: url, HasPassword: len(sh.PasswordHash) > 0, CreatedAt: sh.CreatedAt}
}

// putMeta stores the link record on the Worker.
func (l *Library) putMeta(ctx context.Context, id string, rec File, created int64, pw *linkPassword) error {
	meta := linkMeta{V: 1, Name: rec.Name, Size: rec.Size, Created: created, Expires: rec.ExpiresAt, Password: pw}
	data, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("encode share: %w", err)
	}
	callCtx, cancel := context.WithTimeout(ctx, metaTimeout)
	defer cancel()
	return l.client.PutBytes(callCtx, "/api/shares/"+id, "application/json", data)
}

// deleteRemote asks the Worker to remove a link's objects.
func (l *Library) deleteRemote(ctx context.Context, id string) error {
	callCtx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()
	return l.client.DeleteShare(callCtx, id)
}

// discardShare is the best-effort cleanup of a half-made link.
func (l *Library) discardShare(ctx context.Context, id string) {
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deleteTimeout)
	defer cancel()
	if err := l.client.DeleteShare(cleanupCtx, id); err != nil {
		slog.Error("clean up partial share", "err", err)
	}
}

// sweepShares retries the remote removal for share rows whose file is already gone.
func (l *Library) sweepShares(ctx context.Context) error {
	shares, err := l.store.ListShares(ctx)
	if err != nil {
		return err
	}
	if len(shares) == 0 || l.client == nil {
		return nil
	}
	known, err := l.store.FileIDs(ctx)
	if err != nil {
		return err
	}
	var firstErr error
	for _, sh := range shares {
		if known[sh.FileID] {
			continue
		}
		if err := l.deleteRemote(ctx, sh.ID); err != nil {
			firstErr = errors.Join(firstErr, err)
			continue
		}
		if err := l.store.DeleteShareByID(ctx, sh.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			firstErr = errors.Join(firstErr, err)
		}
	}
	return firstErr
}

// removeShareForFile deletes the share row and its Worker copy, if it has one.
func (l *Library) removeShareForFile(ctx context.Context, fileID string) error {
	sh, err := l.store.GetShareByFile(ctx, fileID)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if l.client == nil {
		return ErrSharingOff
	}
	if err := l.deleteRemote(ctx, sh.ID); err != nil {
		return err
	}
	return l.store.DeleteShare(ctx, fileID)
}

// checkPassword accepts anything short enough, and an empty password means "no password".
func checkPassword(password string) error {
	if password == "" {
		return nil
	}
	if len(password) > MaxPasswordBytes || !utf8.ValidString(password) {
		return ErrBadPassword
	}
	return nil
}

// hashPassword turns a password into a salted PBKDF2-SHA256 hash. Empty means none, all nil.
func hashPassword(password string, iterations int) (salt, hash []byte, err error) {
	if password == "" {
		return nil, nil, nil
	}
	if cerr := checkPassword(password); cerr != nil {
		return nil, nil, cerr
	}
	if iterations < 1000 || iterations > 2_000_000 {
		return nil, nil, fmt.Errorf("share: password iterations %d out of range", iterations)
	}
	salt = make([]byte, passwordSaltBytes)
	if _, rerr := rand.Read(salt); rerr != nil {
		return nil, nil, fmt.Errorf("read random salt: %w", rerr)
	}
	hash, err = pbkdf2.Key(sha256.New, password, salt, iterations, passwordHashBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("derive password: %w", err)
	}
	return salt, hash, nil
}

func passwordOf(salt, hash []byte, iterations int) *linkPassword {
	if len(hash) == 0 {
		return nil
	}
	return &linkPassword{
		Salt:       base64.StdEncoding.EncodeToString(salt),
		Hash:       base64.StdEncoding.EncodeToString(hash),
		Iterations: iterations,
	}
}

func linkPasswordOf(sh store.Share) *linkPassword {
	return passwordOf(sh.PasswordSalt, sh.PasswordHash, sh.PasswordIterations)
}

// hashFile returns the hex SHA-256 and size of a stored file.
func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path) //nolint:gosec // our own data directory
	if err != nil {
		return "", 0, fmt.Errorf("open file: %w", err)
	}
	defer func() { _ = f.Close() }()
	sum := sha256.New()
	n, err := io.Copy(sum, f)
	if err != nil {
		return "", 0, fmt.Errorf("read file: %w", err)
	}
	return hex.EncodeToString(sum.Sum(nil)), n, nil
}
