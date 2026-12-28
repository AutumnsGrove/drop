package config_test

import (
	"testing"

	"github.com/AutumnsGrove/parcel/internal/config"
)

func from(m map[string]string) (config.Config, error) {
	return config.From(func(k string) string { return m[k] })
}

func TestDefaults(t *testing.T) {
	c, err := from(nil)
	if err != nil || c.Addr != "127.0.0.1:8904" || len(c.FrameOrigins) != 0 {
		t.Fatalf("got %+v %v", c, err)
	}
}

func TestLists(t *testing.T) {
	c, err := from(map[string]string{
		"PARCEL_ALLOWED_HOSTS": " Box.ts.net , ",
		"PARCEL_FRAME_ORIGINS": "https://box.ts.net:8903",
	})
	if err != nil || len(c.AllowedHosts) != 1 || c.AllowedHosts[0] != "box.ts.net" || len(c.FrameOrigins) != 1 {
		t.Fatalf("got %+v %v", c, err)
	}
}

func TestWorkerSettings(t *testing.T) {
	c, err := from(map[string]string{
		"PARCEL_WORKER_URL":    "https://share.example.test/",
		"PARCEL_WORKER_SECRET": "s3cret",
	})
	if err != nil || c.WorkerURL != "https://share.example.test" || c.WorkerSecret != "s3cret" {
		t.Fatalf("got %+v %v", c, err)
	}
	// Loopback http is allowed for local development against wrangler.
	if c, err := from(map[string]string{
		"PARCEL_WORKER_URL":    "http://127.0.0.1:8787",
		"PARCEL_WORKER_SECRET": "dev",
	}); err != nil || c.WorkerURL != "http://127.0.0.1:8787" {
		t.Fatalf("loopback worker: %+v %v", c, err)
	}
}

func TestRefuses(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"all interfaces":        {"PARCEL_ADDR": "0.0.0.0:1"},
		"empty host":            {"PARCEL_ADDR": ":1"},
		"not an address":        {"PARCEL_ADDR": "nonsense"},
		"wildcard origin":       {"PARCEL_FRAME_ORIGINS": "https://*.ts.net"},
		"header trick":          {"PARCEL_FRAME_ORIGINS": "https://a; script-src *"},
		"plain http":            {"PARCEL_FRAME_ORIGINS": "http://box"},
		"worker without secret": {"PARCEL_WORKER_URL": "https://share.example.test"},
		"secret without worker": {"PARCEL_WORKER_SECRET": "s"},
		"worker plain http":     {"PARCEL_WORKER_URL": "http://share.example.test", "PARCEL_WORKER_SECRET": "s"},
		"worker with userinfo":  {"PARCEL_WORKER_URL": "https://u:p@share.example.test", "PARCEL_WORKER_SECRET": "s"},
		"worker with query":     {"PARCEL_WORKER_URL": "https://share.example.test?x=1", "PARCEL_WORKER_SECRET": "s"},
	} {
		if _, err := from(m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
