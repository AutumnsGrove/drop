package store_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/AutumnsGrove/parcel/internal/store"
)

func TestSharesStore(t *testing.T) {
	s := open(t)
	ctx := t.Context()
	sh := store.Share{ID: "aaaaaaaaaaaaaaaaaaaaaaaaaa", FileID: "file-1", CreatedAt: 100}
	if err := s.AddShare(ctx, sh); err != nil {
		t.Fatal(err)
	}
	// One share per file.
	if err := s.AddShare(ctx, store.Share{ID: "bbbbbbbbbbbbbbbbbbbbbbbbbb", FileID: "file-1", CreatedAt: 101}); !errors.Is(err, store.ErrExists) {
		t.Fatalf("second share: %v", err)
	}
	got, err := s.GetShareByFile(ctx, "file-1")
	if err != nil || got.ID != sh.ID || len(got.PasswordHash) != 0 || got.PasswordIterations != 0 {
		t.Fatalf("get %+v %v", got, err)
	}
	if _, gerr := s.GetShareByFile(ctx, "nope"); !errors.Is(gerr, store.ErrNotFound) {
		t.Fatalf("missing: %v", gerr)
	}
	if serr := s.SetSharePassword(ctx, "file-1", []byte("salty"), []byte("hashy"), 1000); serr != nil {
		t.Fatal(serr)
	}
	got, _ = s.GetShareByFile(ctx, "file-1")
	if !bytes.Equal(got.PasswordSalt, []byte("salty")) || !bytes.Equal(got.PasswordHash, []byte("hashy")) || got.PasswordIterations != 1000 {
		t.Fatalf("after password %+v", got)
	}
	if serr := s.SetSharePassword(ctx, "nope", nil, nil, 0); !errors.Is(serr, store.ErrNotFound) {
		t.Fatalf("password on missing share: %v", serr)
	}
	list, err := s.ListShares(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list %+v %v", list, err)
	}
	// Clearing the password stores NULLs again, which the CHECK accepts.
	if serr := s.SetSharePassword(ctx, "file-1", nil, nil, 0); serr != nil {
		t.Fatal(serr)
	}
	got, _ = s.GetShareByFile(ctx, "file-1")
	if got.PasswordSalt != nil || got.PasswordIterations != 0 {
		t.Fatalf("after clear %+v", got)
	}
	if err := s.DeleteShare(ctx, "file-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteShare(ctx, "file-1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	// DeleteShareByID works by the share's own id.
	if err := s.AddShare(ctx, store.Share{ID: "cccccccccccccccccccccccccc", FileID: "file-2", CreatedAt: 102}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteShareByID(ctx, "cccccccccccccccccccccccccc"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetShareByFile(ctx, "file-2"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("after delete by id: %v", err)
	}
}
