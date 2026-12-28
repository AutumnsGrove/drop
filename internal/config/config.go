// Package config reads the settings from the environment.
package config

import (
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
)

// Config is what the binary needs to run.
type Config struct {
	Addr      string
	DataDir   string
	UpdateDir string
	// AllowedHosts are names accepted besides loopback, without ports.
	AllowedHosts []string
	// FrameOrigins may show this app in a frame, for example Atrium. Empty means nobody.
	FrameOrigins []string
	// WorkerURL and WorkerSecret reach the share Worker. Both empty means sharing is off.
	WorkerURL    string
	WorkerSecret string
}

// DatabasePath is the one database file. The update watcher restores a snapshot over it.
func (c Config) DatabasePath() string { return filepath.Join(c.DataDir, "parcel.db") }

// From reads PARCEL_* variables and refuses to listen anywhere but loopback.
func From(getenv func(string) string) (Config, error) {
	or := func(key, fallback string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return fallback
	}
	c := Config{
		Addr:      or("PARCEL_ADDR", "127.0.0.1:8904"),
		DataDir:   or("PARCEL_DATA_DIR", "data"),
		UpdateDir: or("PARCEL_UPDATE_DIR", "update-signal"),
	}
	host, _, err := net.SplitHostPort(c.Addr)
	if ip := net.ParseIP(host); err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
		return Config{}, fmt.Errorf("PARCEL_ADDR %q must be a loopback address: tailscale serve is the way in", c.Addr)
	}
	for _, h := range list(getenv("PARCEL_ALLOWED_HOSTS")) {
		c.AllowedHosts = append(c.AllowedHosts, strings.ToLower(h))
	}
	for _, o := range list(getenv("PARCEL_FRAME_ORIGINS")) {
		// An origin goes into a response header, so only a plain https origin is accepted.
		if !strings.HasPrefix(o, "https://") || strings.ContainsAny(o[len("https://"):], "/;, '\"*") {
			return Config{}, fmt.Errorf("PARCEL_FRAME_ORIGINS: %q is not an https origin", o)
		}
		c.FrameOrigins = append(c.FrameOrigins, o)
	}
	c.WorkerURL = strings.TrimRight(getenv("PARCEL_WORKER_URL"), "/")
	c.WorkerSecret = getenv("PARCEL_WORKER_SECRET")
	if (c.WorkerURL == "") != (c.WorkerSecret == "") {
		return Config{}, fmt.Errorf("set both PARCEL_WORKER_URL and PARCEL_WORKER_SECRET, or neither")
	}
	if c.WorkerURL != "" {
		u, err := url.Parse(c.WorkerURL)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
			(u.Scheme != "https" && (u.Scheme != "http" || !loopbackHost(u.Hostname()))) || u.Host == "" {
			return Config{}, fmt.Errorf("PARCEL_WORKER_URL must be an https address (http only for loopback)")
		}
	}
	return c, nil
}

func loopbackHost(host string) bool {
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func list(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
