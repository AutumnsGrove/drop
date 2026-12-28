package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/AutumnsGrove/parcel/internal/store"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(t.Context(), t.TempDir()+"/parcel.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func at(n int64) *int64 { return &n }

func TestFilesHappyRoute(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	old := store.File{ID: "a", Name: "notes.txt", Size: 10, CreatedAt: 100}
	recent := store.File{ID: "b", Name: "photo.zip", Size: 20, CreatedAt: 200, ExpiresAt: at(1000)}
	for _, f := range []store.File{old, recent} {
		if err := s.AddFile(ctx, f, 1000); err != nil {
			t.Fatal(err)
		}
	}
	// Reads see writes through the reader pool, newest first, and expired rows are left out.
	list, err := s.ListFiles(ctx, 500)
	if err != nil || len(list) != 2 || list[0].ID != "b" || list[1].ID != "a" {
		t.Fatalf("list %+v %v", list, err)
	}
	got, err := s.GetFile(ctx, "a", 500)
	if err != nil || got.Name != "notes.txt" || got.ExpiresAt != nil {
		t.Fatalf("get %+v %v", got, err)
	}
	if list, err = s.ListFiles(ctx, 1000); err != nil || len(list) != 1 || list[0].ID != "a" {
		t.Fatalf("at expiry %+v %v", list, err)
	}
	if _, err = s.GetFile(ctx, "b", 1000); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("expired get: %v", err)
	}
	if err = s.SetExpiry(ctx, "a", at(2000)); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetFile(ctx, "a", 1500); err != nil || got.ExpiresAt == nil || *got.ExpiresAt != 2000 {
		t.Fatalf("after set expiry %+v %v", got, err)
	}
	if err = s.SetExpiry(ctx, "a", nil); err != nil {
		t.Fatal(err)
	}
	if got, err = s.GetFile(ctx, "a", 99999); err != nil || got.ExpiresAt != nil {
		t.Fatalf("after keeping %+v %v", got, err)
	}
	used, err := s.UsedBytes(ctx)
	if err != nil || used != 30 {
		t.Fatalf("used %d %v", used, err)
	}
	ids, err := s.ExpiredFileIDs(ctx, 1000)
	if err != nil || len(ids) != 1 || ids[0] != "b" {
		t.Fatalf("expired ids %v %v", ids, err)
	}
	if ids, err = s.ExpiredFileIDs(ctx, 999); err != nil || len(ids) != 0 {
		t.Fatalf("expired ids early %v %v", ids, err)
	}
	if err = s.DeleteFile(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if ids, err := s.FileIDs(ctx); err != nil || len(ids) != 1 || !ids["a"] {
		t.Fatalf("ids %v %v", ids, err)
	}
}

func TestListTieOrderIsNewestFirst(t *testing.T) {
	s := open(t)
	for _, id := range []string{"a", "b", "c"} {
		if err := s.AddFile(t.Context(), store.File{ID: id, Name: id, Size: 1, CreatedAt: 50}, 1000); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListFiles(t.Context(), 10)
	if err != nil || len(list) != 3 || list[0].ID != "c" || list[2].ID != "a" {
		t.Fatalf("tie order %+v %v", list, err)
	}
}

func TestFilesBadAndSadRoutes(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if err := s.AddFile(ctx, store.File{ID: "a", Name: "one", Size: 60, CreatedAt: 1}, 100); err != nil {
		t.Fatal(err)
	}
	// The cap covers the sum of the rows, not the new one alone.
	if err := s.AddFile(ctx, store.File{ID: "b", Name: "big", Size: 41, CreatedAt: 2}, 100); !errors.Is(err, store.ErrCap) {
		t.Fatalf("over the cap: %v", err)
	}
	// Two rows of 50 and 50 fit exactly, but a third does not.
	if err := s.AddFile(ctx, store.File{ID: "c", Name: "fits", Size: 40, CreatedAt: 3}, 100); err != nil {
		t.Fatal(err)
	}
	// The database refuses a row bigger than the per-file cap even if the caller forgets to.
	if err := s.AddFile(ctx, store.File{ID: "d", Name: "huge", Size: 2<<30 + 1, CreatedAt: 4}, 1<<40); err == nil || errors.Is(err, store.ErrCap) {
		t.Fatalf("over the per-file cap: %v", err)
	}
	// A bad row in the middle leaves nothing behind.
	if err := s.AddFile(ctx, store.File{ID: "", Name: "blank", Size: 1, CreatedAt: 5}, 1000); err == nil {
		t.Fatal("empty id accepted")
	}
	if list, _ := s.ListFiles(ctx, 10); len(list) != 2 {
		t.Fatalf("rows after failed add: %+v", list)
	}
	// A cancelled context is refused, not partially written.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.AddFile(cancelled, store.File{ID: "z", Name: "z", Size: 1, CreatedAt: 6}, 1000); err == nil {
		t.Fatal("cancelled add accepted")
	}
	for name, err := range map[string]error{
		"get missing":     func() error { _, err := s.GetFile(ctx, "nope", 10); return err }(),
		"set expiry gone": s.SetExpiry(ctx, "nope", at(5)),
		"delete missing":  s.DeleteFile(ctx, "nope"),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if ids, err := s.ExpiredFileIDs(ctx, 10); err != nil || len(ids) != 0 {
		t.Fatalf("expired %v %v", ids, err)
	}
	if _, err := s.GetFile(cancelled, "a", 10); err == nil {
		t.Fatal("cancelled read accepted")
	}
}

func TestSettingRoundTrip(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	if _, ok, err := s.Setting(ctx, "default_keep"); err != nil || ok {
		t.Fatalf("absent setting %v %v", ok, err)
	}
	for _, want := range []string{"7", "30"} {
		if err := s.SetSetting(ctx, "default_keep", want); err != nil {
			t.Fatal(err)
		}
		if got, ok, err := s.Setting(ctx, "default_keep"); err != nil || !ok || got != want {
			t.Fatalf("got %q %v %v, want %q", got, ok, err, want)
		}
	}
}

func TestDeleteExpiredFileOnlyTakesExpiredRows(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	for _, f := range []store.File{
		{ID: "gone", Name: "gone", Size: 1, CreatedAt: 1, ExpiresAt: at(100)},
		{ID: "kept", Name: "kept", Size: 1, CreatedAt: 2},
		{ID: "later", Name: "later", Size: 1, CreatedAt: 3, ExpiresAt: at(500)},
	} {
		if err := s.AddFile(ctx, f, 1000); err != nil {
			t.Fatal(err)
		}
	}
	if gone, err := s.DeleteExpiredFile(ctx, "gone", 100); err != nil || !gone {
		t.Fatalf("expired delete %v %v", gone, err)
	}
	if gone, err := s.DeleteExpiredFile(ctx, "gone", 100); err != nil || gone {
		t.Fatalf("second delete %v %v", gone, err)
	}
	// A keep change pushed the expiry out after a sweep listed the id: the row must stay.
	if gone, err := s.DeleteExpiredFile(ctx, "later", 499); err != nil || gone {
		t.Fatalf("not yet expired %v %v", gone, err)
	}
	if gone, err := s.DeleteExpiredFile(ctx, "kept", 10_000); err != nil || gone {
		t.Fatalf("kept forever %v %v", gone, err)
	}
	if _, err := s.GetFile(ctx, "later", 499); err != nil {
		t.Fatalf("row deleted early: %v", err)
	}
	if _, err := s.GetFile(ctx, "kept", 10_000); err != nil {
		t.Fatalf("kept row deleted: %v", err)
	}
	if gone, err := s.DeleteExpiredFile(ctx, "later", 500); err != nil || !gone {
		t.Fatalf("expired at last %v %v", gone, err)
	}
}
