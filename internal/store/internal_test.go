package store

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// pinned holds the digest of every migration that has shipped. A migration is append only:
// the way to change the schema is a new entry at the end, never an edit here.
var pinned = []string{
	"ab0bfc45de260c1c32d187e3d1a6aa85f027dd6245c921acd1313572652109e1",
	"938036c1510b4fbeaced0adc6840b42a0e0fcd09d5c2d3f43479f2fdf38fa10b",
	"45695f397570d5dfc3e1ddeb8cb6b926c90e7d0aa1de81c2b459a07545484a03",
	"b2ce09a726d035ac99586cc85b83b6ef4e1178f27416bd6f2a31ecff481508cd",
}

func TestMigrationsAreAppendOnly(t *testing.T) {
	if len(migrations) < len(pinned) {
		t.Fatalf("%d migrations, %d pinned", len(migrations), len(pinned))
	}
	for i, want := range pinned {
		sum := sha256.Sum256([]byte(migrations[i]))
		if got := hex.EncodeToString(sum[:]); got != want {
			t.Errorf("migration %d changed; append a new one instead (got %s)", i+1, got)
		}
	}
}

func TestReaderPoolRefusesWrites(t *testing.T) {
	s, err := Open(t.Context(), t.TempDir()+"/parcel.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if _, err := s.r.ExecContext(t.Context(), `INSERT INTO meta (key, value) VALUES ('x', 'y')`); err == nil {
		t.Fatal("the reader pool accepted a write")
	}
}
