// Package store is the SQLite database: append-only migrations, file records, settings and the
// pre-update snapshot.
//
// One writer connection (serialised, IMMEDIATE transactions) and a pool of query-only readers, so a
// slow read can never hold up a write or a health check (house sheet 2.4, trap 22).
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // pure Go SQLite, so CGO stays off
)

// ErrNotFound means no such row, or the row has expired.
var ErrNotFound = errors.New("not found")

// ErrCap means adding the row would take the total past the byte cap.
var ErrCap = errors.New("cap reached")

// ErrExists means a row with that key is already there.
var ErrExists = errors.New("already exists")

// Store owns the database.
type Store struct {
	w *sql.DB // the one writer
	r *sql.DB // query-only readers
}

// File is one uploaded file's record. ExpiresAt is Unix seconds, nil when kept until deleted.
type File struct {
	ID        string
	Name      string
	Size      int64
	CreatedAt int64
	ExpiresAt *int64
}

// migrations are positional and append only. Never edit one that has shipped.
var migrations = []string{
	`CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL) STRICT`,
	`CREATE TABLE files (
		id TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 64),
		name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 255),
		size INTEGER NOT NULL CHECK (size >= 0 AND size <= 2147483648),
		created_at INTEGER NOT NULL,
		expires_at INTEGER
	) STRICT`,
	`CREATE INDEX files_expires_at ON files(expires_at) WHERE expires_at IS NOT NULL`,
	`CREATE TABLE shares (
		id TEXT PRIMARY KEY CHECK (length(id) = 26),
		file_id TEXT NOT NULL UNIQUE CHECK (length(file_id) BETWEEN 1 AND 64),
		created_at INTEGER NOT NULL,
		password_salt BLOB,
		password_hash BLOB,
		password_iterations INTEGER,
		CHECK ((password_salt IS NULL AND password_hash IS NULL AND password_iterations IS NULL)
			OR (password_salt IS NOT NULL AND password_hash IS NOT NULL AND password_iterations IS NOT NULL))
	) STRICT`,
}

// Open creates the file private to its owner and brings it up to date.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("make data directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the operator's own data directory
	switch {
	case err == nil:
		_ = f.Close()
	case !errors.Is(err, fs.ErrExist):
		return nil, fmt.Errorf("create database: %w", err)
	}
	w, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// One writer, serialised: two writers would only fight over the lock.
	w.SetMaxOpenConns(1)
	s := &Store{w: w}
	if err = s.migrate(ctx); err != nil {
		_ = w.Close()
		return nil, err
	}
	r, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)&_pragma=query_only(1)")
	if err != nil {
		_ = w.Close()
		return nil, fmt.Errorf("open reader pool: %w", err)
	}
	r.SetMaxOpenConns(4)
	s.r = r
	return s, nil
}

// Close releases the database.
func (s *Store) Close() error { return errors.Join(s.w.Close(), s.r.Close()) }

// Version is the number of migrations applied.
func (s *Store) Version(ctx context.Context) (int, error) { return version(ctx, s.r) }

func version(ctx context.Context, db *sql.DB) (int, error) {
	var v int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return v, nil
}

func (s *Store) migrate(ctx context.Context) error {
	have, err := version(ctx, s.w)
	if err != nil {
		return err
	}
	if have > len(migrations) {
		return fmt.Errorf("the database is at version %d, newer than this build (%d)", have, len(migrations))
	}
	for i := have; i < len(migrations); i++ {
		tx, err := s.w.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", i+1, err)
		}
		_, err = tx.ExecContext(ctx, migrations[i])
		if err == nil {
			// PRAGMA takes no placeholder; the value is a loop counter.
			_, err = tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1))
		}
		if err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", i+1, err)
		}
	}
	return nil
}

// AddFile records a file, refusing when the rows would add up to more than capBytes. The check and
// the insert share one write transaction, so two uploads cannot both slip past the meter.
func (s *Store) AddFile(ctx context.Context, f File, capBytes int64) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin add file: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var used int64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM files`).Scan(&used); err != nil {
		return fmt.Errorf("add up files: %w", err)
	}
	if used > capBytes || f.Size > capBytes-used {
		return ErrCap
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO files (id, name, size, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		f.ID, f.Name, f.Size, f.CreatedAt, f.ExpiresAt); err != nil {
		return fmt.Errorf("add file: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit add file: %w", err)
	}
	return nil
}

// ListFiles returns the unexpired files, newest first. Times are whole seconds, so uploads in the same
// second fall back to insertion order (rowid), which keeps the newest of them on top.
func (s *Store) ListFiles(ctx context.Context, now int64) ([]File, error) {
	return s.files(ctx, `SELECT id, name, size, created_at, expires_at FROM files
		WHERE expires_at IS NULL OR expires_at > ? ORDER BY created_at DESC, rowid DESC`, now)
}

// ExpiredFileIDs names the files whose time is up.
func (s *Store) ExpiredFileIDs(ctx context.Context, now int64) ([]string, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id FROM files WHERE expires_at IS NOT NULL AND expires_at <= ?`, now)
	if err != nil {
		return nil, fmt.Errorf("list expired files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan expired file: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetFile returns one unexpired file, or ErrNotFound.
func (s *Store) GetFile(ctx context.Context, id string, now int64) (File, error) {
	list, err := s.files(ctx, `SELECT id, name, size, created_at, expires_at FROM files
		WHERE id = ? AND (expires_at IS NULL OR expires_at > ?)`, id, now)
	if err != nil {
		return File{}, err
	}
	if len(list) == 0 {
		return File{}, ErrNotFound
	}
	return list[0], nil
}

// SetExpiry changes a file's expiry, nil to keep it until deleted.
func (s *Store) SetExpiry(ctx context.Context, id string, expiresAt *int64) error {
	return s.exec(ctx, `UPDATE files SET expires_at = ? WHERE id = ?`, expiresAt, id)
}

// DeleteFile removes a file's record.
func (s *Store) DeleteFile(ctx context.Context, id string) error {
	return s.exec(ctx, `DELETE FROM files WHERE id = ?`, id)
}

// DeleteExpiredFile removes a file's record only if it is still expired at now, and reports whether a
// row went. A sweep that listed the id a moment ago must not delete a file whose keep choice was
// pushed out in between.
func (s *Store) DeleteExpiredFile(ctx context.Context, id string, now int64) (bool, error) {
	res, err := s.w.ExecContext(ctx,
		`DELETE FROM files WHERE id = ? AND expires_at IS NOT NULL AND expires_at <= ?`, id, now)
	if err != nil {
		return false, fmt.Errorf("delete expired file: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("delete expired file: %w", err)
	}
	return n > 0, nil
}

// FileIDs is every record's id, for the start-up orphan sweep.
func (s *Store) FileIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT id FROM files`)
	if err != nil {
		return nil, fmt.Errorf("list file ids: %w", err)
	}
	defer func() { _ = rows.Close() }()
	ids := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan file id: %w", err)
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

// UsedBytes is the sum of every record, expired or not: none of it is free until it is swept.
func (s *Store) UsedBytes(ctx context.Context) (int64, error) {
	var used int64
	if err := s.r.QueryRowContext(ctx, `SELECT COALESCE(SUM(size), 0) FROM files`).Scan(&used); err != nil {
		return 0, fmt.Errorf("add up files: %w", err)
	}
	return used, nil
}

// Setting reads one value from meta. A missing key is ok=false, not an error.
func (s *Store) Setting(ctx context.Context, key string) (value string, ok bool, err error) {
	err = s.r.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read setting %s: %w", key, err)
	}
	return value, true, nil
}

// SetSetting writes one value to meta.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.w.ExecContext(ctx,
		`INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("write setting %s: %w", key, err)
	}
	return nil
}

func (s *Store) files(ctx context.Context, query string, args ...any) ([]File, error) {
	rows, err := s.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []File
	for rows.Next() {
		var f File
		if err := rows.Scan(&f.ID, &f.Name, &f.Size, &f.CreatedAt, &f.ExpiresAt); err != nil {
			return nil, fmt.Errorf("scan file: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	res, err := s.w.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("write files: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("write files: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Snapshot writes a consistent copy to path, replacing any earlier one.
func (s *Store) Snapshot(ctx context.Context, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("make backup directory: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("clear old snapshot: %w", err)
	}
	if _, err := s.w.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		return fmt.Errorf("protect snapshot: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("publish snapshot: %w", err)
	}
	return nil
}
