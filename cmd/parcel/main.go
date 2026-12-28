// Command parcel serves Parcel. "serve" runs it, "healthcheck" asks a running one whether it is up
// (a distroless image has no curl), "snapshot" copies the database before an update and "doctor"
// checks the install.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/AutumnsGrove/parcel/internal/config"
	"github.com/AutumnsGrove/parcel/internal/library"
	"github.com/AutumnsGrove/parcel/internal/server"
	"github.com/AutumnsGrove/parcel/internal/share"
	"github.com/AutumnsGrove/parcel/internal/store"
	"github.com/AutumnsGrove/parcel/internal/update"
	"github.com/AutumnsGrove/parcel/internal/version"
	"github.com/AutumnsGrove/parcel/internal/webui"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Getenv, os.Stdout)
	stop()
	if err != nil {
		slog.Error("parcel", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	cfg, err := config.From(getenv)
	if err != nil {
		return err
	}
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "serve":
		return serve(ctx, cfg)
	case "healthcheck":
		return healthcheck(ctx, cfg.Addr)
	case "snapshot":
		return snapshot(ctx, cfg, args[1:], out)
	case "verify":
		return verifyDB(ctx, args[1:], out)
	case "doctor":
		return doctor(ctx, cfg, time.Now(), out)
	default:
		return fmt.Errorf("unknown command %q: use serve, healthcheck, snapshot, verify or doctor", cmd)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	db, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	web, err := webui.FS()
	if err != nil {
		return fmt.Errorf("open embedded app: %w", err)
	}
	var opts []library.Option
	if cfg.WorkerURL != "" {
		opts = append(opts, library.WithSharing(share.NewClient(cfg.WorkerURL, cfg.WorkerSecret)))
	}
	files, err := library.New(db, cfg.DataDir, opts...)
	if err != nil {
		return err
	}
	if err := files.CleanOrphans(ctx); err != nil {
		return fmt.Errorf("clean up files: %w", err)
	}
	go files.Run(ctx, time.Minute)
	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: server.New(server.Config{
			AllowedHosts: cfg.AllowedHosts,
			FrameOrigins: cfg.FrameOrigins,
			Version:      version.Version,
			Web:          web,
			Update:       update.Dir(cfg.UpdateDir),
			Files:        files,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "addr", cfg.Addr, "version", version.Version)

	select {
	case err := <-failed:
		return fmt.Errorf("listen: %w", err)
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shut down: %w", err)
	}
	return nil
}

func healthcheck(ctx context.Context, addr string) error {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("read address: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort("127.0.0.1", port)+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("probe: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("probe: status %d", res.StatusCode)
	}
	return nil
}

// snapshot writes a consistent copy of the database with VACUUM INTO, then checks it before
// reporting success. The default path is the watcher's pre-update.db; -out names a path inside
// the data directory (the nightly backup uses backups/nightly.db so the two never collide).
func snapshot(ctx context.Context, cfg config.Config, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	rel := fs.String("out", filepath.Join("backups", "pre-update.db"), "snapshot path inside the data directory")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("snapshot: unexpected argument %q", fs.Arg(0))
	}
	clean := filepath.Clean(*rel)
	if filepath.IsAbs(clean) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("snapshot: -out must stay inside the data directory")
	}
	dest := filepath.Join(cfg.DataDir, clean)
	db, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return err
	}
	if serr := db.Snapshot(ctx, dest); serr != nil {
		_ = db.Close()
		return serr
	}
	_ = db.Close()
	c, err := store.Verify(ctx, dest)
	if err != nil {
		return fmt.Errorf("verify snapshot: %w", err)
	}
	_, _ = fmt.Fprintf(out, "snapshot ok: %s (%d file(s), %d share(s))\n", clean, c.Files, c.Shares)
	return nil
}

// verifyDB checks a SQLite snapshot and prints its record counts, or with -ids the file ids one
// per line (what the backup script mirrors). It never modifies the file.
func verifyDB(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	ids := fs.Bool("ids", false, "print file ids, one per line")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("verify: %w", err)
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("verify: use parcel verify [-ids] <database path>")
	}
	path := fs.Arg(0)
	if *ids {
		list, err := store.SnapshotFileIDs(ctx, path)
		if err != nil {
			return fmt.Errorf("verify %s: %w", path, err)
		}
		for _, id := range list {
			_, _ = fmt.Fprintln(out, id)
		}
		return nil
	}
	c, err := store.Verify(ctx, path)
	if err != nil {
		return fmt.Errorf("verify %s: %w", path, err)
	}
	_, _ = fmt.Fprintf(out, "ok: %d file(s), %d share(s)\n", c.Files, c.Shares)
	return nil
}

// doctor prints one line per check and fails if any did. It never prints a value from .env.
func doctor(ctx context.Context, cfg config.Config, now time.Time, out io.Writer) error {
	failed := 0
	report := func(name string, err error) {
		if err != nil {
			failed++
			_, _ = fmt.Fprintf(out, "FAIL %s: %v\n", name, err)
			return
		}
		_, _ = fmt.Fprintf(out, "ok   %s\n", name)
	}
	report("listens on loopback", nil) // config.From refused anything else already
	db, err := store.Open(ctx, cfg.DatabasePath())
	report("data directory and database", err)
	if err == nil {
		_ = db.Close()
		info, statErr := os.Stat(cfg.DatabasePath())
		if statErr == nil && info.Mode().Perm()&0o077 != 0 {
			statErr = fmt.Errorf("mode is %o, run chmod 600", info.Mode().Perm())
		}
		report("database is private", statErr)
	}
	report("update watcher", update.Dir(cfg.UpdateDir).Alive(now))
	// The nightly backup's heartbeat: none yet is a warning (a fresh box has not had its first
	// night), an unreadable or stale one is a failure.
	at, ok, herr := backupHeartbeat(cfg.DataDir)
	switch {
	case herr != nil:
		report("backup heartbeat", herr)
	case !ok:
		_, _ = fmt.Fprintf(out, "warn backup heartbeat: none yet: the nightly backup has not run on this box\n")
	case now.Sub(at) > 48*time.Hour:
		report("backup heartbeat", fmt.Errorf("last backup was %s ago; check parcel-backup.timer and the backup log", now.Sub(at).Round(time.Hour)))
	default:
		_, _ = fmt.Fprintf(out, "ok   backup heartbeat (last backup %s ago)\n", now.Sub(at).Round(time.Minute))
	}
	if failed > 0 {
		return fmt.Errorf("%d check(s) failed", failed)
	}
	return nil
}

// backupHeartbeat reads data/backups/heartbeat, the UTC stamp the backup script writes on success.
func backupHeartbeat(dataDir string) (at time.Time, ok bool, err error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "backups", "heartbeat"))
	if errors.Is(err, os.ErrNotExist) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("read heartbeat: %w; check the data directory", err)
	}
	at, err = time.Parse(time.RFC3339, strings.TrimSpace(string(raw)))
	if err != nil {
		return time.Time{}, false, fmt.Errorf("unreadable timestamp: %w", err)
	}
	return at, true, nil
}
