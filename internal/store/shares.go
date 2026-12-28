package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Share is one link's record: the file it shares and its password hash, if any. The Worker keeps
// the copy; this row is how the server knows what to revoke or update.
type Share struct {
	ID                 string
	FileID             string
	CreatedAt          int64
	PasswordSalt       []byte
	PasswordHash       []byte
	PasswordIterations int
}

// AddShare records a new share, refusing if the file already has one.
func (s *Store) AddShare(ctx context.Context, sh Share) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin add share: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT id FROM shares WHERE file_id = ?`, sh.FileID).Scan(&existing)
	switch {
	case err == nil:
		return ErrExists
	case !errors.Is(err, sql.ErrNoRows):
		return fmt.Errorf("look up share: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO shares (id, file_id, created_at, password_salt, password_hash, password_iterations)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		sh.ID, sh.FileID, sh.CreatedAt, nullable(sh.PasswordSalt), nullable(sh.PasswordHash), nullInt(sh.PasswordIterations)); err != nil {
		return fmt.Errorf("add share: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit add share: %w", err)
	}
	return nil
}

// GetShareByFile returns the share for a file, or ErrNotFound.
func (s *Store) GetShareByFile(ctx context.Context, fileID string) (Share, error) {
	list, err := s.shares(ctx, `SELECT id, file_id, created_at, password_salt, password_hash, password_iterations FROM shares WHERE file_id = ?`, fileID)
	if err != nil {
		return Share{}, err
	}
	if len(list) == 0 {
		return Share{}, ErrNotFound
	}
	return list[0], nil
}

// ListShares returns every share row, oldest first.
func (s *Store) ListShares(ctx context.Context) ([]Share, error) {
	return s.shares(ctx, `SELECT id, file_id, created_at, password_salt, password_hash, password_iterations FROM shares ORDER BY created_at, rowid`)
}

// SetSharePassword stores a new password hash, or clears it when salt and hash are nil.
func (s *Store) SetSharePassword(ctx context.Context, fileID string, salt, hash []byte, iterations int) error {
	res, err := s.w.ExecContext(ctx,
		`UPDATE shares SET password_salt = ?, password_hash = ?, password_iterations = ? WHERE file_id = ?`,
		nullable(salt), nullable(hash), nullInt(iterations), fileID)
	if err != nil {
		return fmt.Errorf("write share password: %w", err)
	}
	return oneRow(res, "write share password")
}

// DeleteShare removes the share for a file, or ErrNotFound.
func (s *Store) DeleteShare(ctx context.Context, fileID string) error {
	res, err := s.w.ExecContext(ctx, `DELETE FROM shares WHERE file_id = ?`, fileID)
	if err != nil {
		return fmt.Errorf("delete share: %w", err)
	}
	return oneRow(res, "delete share")
}

// DeleteShareByID removes a share row by its own id, for retrying a revocation after the file is gone.
func (s *Store) DeleteShareByID(ctx context.Context, id string) error {
	res, err := s.w.ExecContext(ctx, `DELETE FROM shares WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete share: %w", err)
	}
	return oneRow(res, "delete share")
}

func (s *Store) shares(ctx context.Context, query string, args ...any) ([]Share, error) {
	rows, err := s.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("read shares: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Share
	for rows.Next() {
		var sh Share
		var salt, hash []byte
		var iter sql.NullInt64
		if err := rows.Scan(&sh.ID, &sh.FileID, &sh.CreatedAt, &salt, &hash, &iter); err != nil {
			return nil, fmt.Errorf("scan share: %w", err)
		}
		sh.PasswordSalt, sh.PasswordHash, sh.PasswordIterations = salt, hash, int(iter.Int64)
		out = append(out, sh)
	}
	return out, rows.Err()
}

func oneRow(res sql.Result, what string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// nullable turns an empty password part into SQL NULL, as the all-or-none CHECK expects.
func nullable(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return b
}

func nullInt(n int) any {
	if n == 0 {
		return nil
	}
	return n
}
