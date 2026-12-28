package store_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AutumnsGrove/parcel/internal/store"
)

func TestVerifyCountsAndRefusesCorruption(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if err := s.AddFile(ctx, store.File{ID: "a", Name: "notes.txt", Size: 5, CreatedAt: 1}, 100); err != nil {
		t.Fatal(err)
	}
	if err := s.AddFile(ctx, store.File{ID: "b", Name: "photo.jpg", Size: 9, CreatedAt: 2}, 100); err != nil {
		t.Fatal(err)
	}
	if err := s.AddShare(ctx, store.Share{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaa", FileID: "a", CreatedAt: 3}); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(t.TempDir(), "snapshot.db")
	if err := s.Snapshot(ctx, snap); err != nil {
		t.Fatal(err)
	}
	c, err := store.Verify(ctx, snap)
	if err != nil || c.Files != 2 || c.Shares != 1 {
		t.Fatalf("verify snapshot: %+v %v", c, err)
	}
	ids, err := store.SnapshotFileIDs(ctx, snap)
	if err != nil || len(ids) != 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("snapshot file ids: %v %v", ids, err)
	}
	if _, err := store.SnapshotFileIDs(ctx, filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("file ids of a missing snapshot passed")
	}

	// A missing file is an error, not an empty counts.
	if _, err := store.Verify(ctx, filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Fatal("a missing file verified")
	}
	// Garbage is refused.
	bad := filepath.Join(t.TempDir(), "bad.db")
	if err := os.WriteFile(bad, []byte("this is not a database, not even slightly"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Verify(ctx, bad); err == nil {
		t.Fatal("garbage verified")
	}
	// A real SQLite file that is not ours fails cleanly at the counts.
	empty := filepath.Join(t.TempDir(), "empty.db")
	if err := os.WriteFile(empty, []byte{}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Verify(ctx, empty); err == nil {
		t.Fatal("an empty file verified")
	}
}
