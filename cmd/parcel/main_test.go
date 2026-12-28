package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AutumnsGrove/parcel/internal/config"
	"github.com/AutumnsGrove/parcel/internal/store"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestHealthcheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		ok     bool
	}{{"happy", http.StatusOK, true}, {"bad", http.StatusInternalServerError, false}} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.status) }))
			defer srv.Close()
			_, port, err := net.SplitHostPort(srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			if err := healthcheck(t.Context(), ":"+port); (err == nil) != tc.ok {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestSnapshotAndDoctor(t *testing.T) {
	dir := t.TempDir()
	getenv := env(map[string]string{
		"PARCEL_DATA_DIR":   filepath.Join(dir, "data"),
		"PARCEL_UPDATE_DIR": filepath.Join(dir, "signal"),
	})
	var out bytes.Buffer
	if err := run(t.Context(), []string{"snapshot"}, getenv, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data", "backups", "pre-update.db")); err != nil {
		t.Fatal(err)
	}
	// With no watcher heartbeat the doctor says so and fails.
	if err := run(t.Context(), []string{"doctor"}, getenv, &out); err == nil || !strings.Contains(out.String(), "FAIL update watcher") {
		t.Fatalf("got %v\n%s", err, out.String())
	}
	if err := run(t.Context(), []string{"nonsense"}, getenv, &out); err == nil {
		t.Fatal("an unknown command must fail")
	}
}

// serve cleans up and sweeps at start, before the first request is answered with anything else.
func TestServePreparesFilesAtStart(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	signal := filepath.Join(dir, "signal")

	db, err := store.Open(t.Context(), filepath.Join(data, "parcel.db"))
	if err != nil {
		t.Fatal(err)
	}
	expired := int64(2)
	if err = db.AddFile(t.Context(), store.File{ID: "expired", Name: "old.txt", Size: 1, CreatedAt: 1, ExpiresAt: &expired}, 100); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	for _, p := range []string{
		filepath.Join(data, "files", "expired"),
		filepath.Join(data, "files", "stray"),
		filepath.Join(data, "files", ".incoming", "upload-1.part"),
	} {
		if err = os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	cfg, err := config.From(env(map[string]string{
		"PARCEL_ADDR":       addr,
		"PARCEL_DATA_DIR":   data,
		"PARCEL_UPDATE_DIR": signal,
	}))
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, cfg) }()

	waitFor(t, func() bool {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+"/healthz", nil)
		if err != nil {
			return false
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		_ = res.Body.Close()
		return res.StatusCode == http.StatusOK
	})
	waitFor(t, func() bool {
		for _, p := range []string{
			filepath.Join(data, "files", "expired"),
			filepath.Join(data, "files", "stray"),
			filepath.Join(data, "files", ".incoming", "upload-1.part"),
		} {
			if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
				return false
			}
		}
		return true
	})

	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not stop on cancel")
	}
}

// waitFor polls a condition a goroutine is expected to reach; the deadline keeps a stuck test failing
// instead of hanging.
func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestSnapshotOutVerifyAndBackupHeartbeat(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "data")
	signal := filepath.Join(dir, "signal")
	getenv := env(map[string]string{
		"PARCEL_DATA_DIR":   data,
		"PARCEL_UPDATE_DIR": signal,
	})
	var out bytes.Buffer
	if err := run(t.Context(), []string{"snapshot", "-out", "backups/nightly.db"}, getenv, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "backups", "nightly.db")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "snapshot ok: backups/nightly.db (0 file(s), 0 share(s))") {
		t.Fatalf("snapshot said %q", out.String())
	}
	if err := run(t.Context(), []string{"snapshot"}, getenv, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(data, "backups", "pre-update.db")); err != nil {
		t.Fatal(err)
	}
	// -out cannot leave the data directory.
	for _, bad := range []string{"../escape.db", "/tmp/escape.db", ".", "backups/../../escape.db"} {
		if err := run(t.Context(), []string{"snapshot", "-out", bad}, getenv, &out); err == nil {
			t.Errorf("snapshot -out %q was accepted", bad)
		}
	}
	// verify prints the counts and refuses a missing or corrupt file.
	out.Reset()
	if err := run(t.Context(), []string{"verify", filepath.Join(data, "backups", "nightly.db")}, getenv, &out); err != nil || strings.TrimSpace(out.String()) != "ok: 0 file(s), 0 share(s)" {
		t.Fatalf("verify: %v %q", err, out.String())
	}
	if err := run(t.Context(), []string{"verify"}, getenv, &out); err == nil {
		t.Fatal("verify with no path was accepted")
	}
	if err := run(t.Context(), []string{"verify", filepath.Join(data, "missing.db")}, getenv, &out); err == nil {
		t.Fatal("verify of a missing file passed")
	}
	out.Reset()
	if err := run(t.Context(), []string{"verify", "-ids", filepath.Join(data, "backups", "nightly.db")}, getenv, &out); err != nil || strings.TrimSpace(out.String()) != "" {
		t.Fatalf("verify -ids on an empty library: %v %q", err, out.String())
	}

	// Doctor: with the watcher alive, a missing backup heartbeat is a warning, a fresh one is ok,
	// a stale or unreadable one is a failure.
	writeBeat := func(path string, raw string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeBeat(filepath.Join(signal, "heartbeat"), time.Now().UTC().Format(time.RFC3339)+"\n")
	out.Reset()
	if err := run(t.Context(), []string{"doctor"}, getenv, &out); err != nil || !strings.Contains(out.String(), "warn backup heartbeat: none yet") {
		t.Fatalf("missing backup heartbeat: %v\n%s", err, out.String())
	}
	writeBeat(filepath.Join(data, "backups", "heartbeat"), time.Now().UTC().Format(time.RFC3339)+"\n")
	out.Reset()
	if err := run(t.Context(), []string{"doctor"}, getenv, &out); err != nil || !strings.Contains(out.String(), "ok   backup heartbeat (last backup") {
		t.Fatalf("fresh backup heartbeat: %v\n%s", err, out.String())
	}
	writeBeat(filepath.Join(data, "backups", "heartbeat"), time.Now().Add(-72*time.Hour).UTC().Format(time.RFC3339)+"\n")
	out.Reset()
	if err := run(t.Context(), []string{"doctor"}, getenv, &out); err == nil || !strings.Contains(out.String(), "FAIL backup heartbeat") {
		t.Fatalf("stale backup heartbeat: %v\n%s", err, out.String())
	}
	writeBeat(filepath.Join(data, "backups", "heartbeat"), "not a timestamp\n")
	out.Reset()
	if err := run(t.Context(), []string{"doctor"}, getenv, &out); err == nil || !strings.Contains(out.String(), "FAIL backup heartbeat") {
		t.Fatalf("garbage backup heartbeat: %v\n%s", err, out.String())
	}
}
