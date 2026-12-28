package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
)

// Counts are what a snapshot claims to hold: the records a restore would bring back.
type Counts struct {
	Files  int
	Shares int
}

// Verify opens a SQLite file read-only, runs PRAGMA integrity_check on it and counts the records.
// It is what `parcel snapshot` checks before reporting success, and what `parcel verify` and the
// backup script use on a snapshot before trusting or uploading it.
func Verify(ctx context.Context, path string) (Counts, error) {
	if _, err := os.Stat(path); err != nil {
		return Counts{}, fmt.Errorf("open snapshot: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		return Counts{}, fmt.Errorf("open snapshot: %w", err)
	}
	defer func() { _ = db.Close() }()

	rows, err := db.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return Counts{}, fmt.Errorf("integrity check: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return Counts{}, fmt.Errorf("integrity check: %w", err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		return Counts{}, fmt.Errorf("integrity check: %w", err)
	}
	if len(lines) != 1 || lines[0] != "ok" {
		return Counts{}, fmt.Errorf("integrity check: %s", strings.Join(lines, "; "))
	}
	var c Counts
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM files`).Scan(&c.Files); err != nil {
		return Counts{}, fmt.Errorf("count files: %w", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM shares`).Scan(&c.Shares); err != nil {
		return Counts{}, fmt.Errorf("count shares: %w", err)
	}
	return c, nil
}

// SnapshotFileIDs returns every file id recorded in a snapshot, sorted. The backup script uses it
// as the exact set of files the night's snapshot names: it uploads those files, keeps them in the
// remote mirror, and only removes remote files outside that set, so a file deleted after the
// snapshot cannot leave the newest snapshot without its bytes.
func SnapshotFileIDs(ctx context.Context, path string) ([]string, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("open snapshot: %w", err)
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=query_only(1)")
	if err != nil {
		return nil, fmt.Errorf("open snapshot: %w", err)
	}
	defer func() { _ = db.Close() }()
	rows, err := db.QueryContext(ctx, `SELECT id FROM files ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list snapshot files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan snapshot file: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list snapshot files: %w", err)
	}
	return ids, nil
}
