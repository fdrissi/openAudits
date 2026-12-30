package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audit/internal/config"
)

const secret = "0123456789abcdef0123456789abcdef"

func load(t *testing.T, env map[string]string, file string) config.Config {
	t.Helper()
	for _, name := range []string{"ADDR", "DATA_DIR", "APP_SECRET", "APP_ENV", "APP_URL", "ALLOW_REMOTE", "SEED_PASSWORD", "CHROME_PATH", "TEST_CLOCK"} {
		t.Setenv(name, env[name])
	}
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestLoad(t *testing.T) {
	c := load(t, map[string]string{"DATA_DIR": "from-env"}, "# settings\nDATA_DIR=from-file\n\nAPP_SECRET = \"a=b\"\n")
	if c.DataDir != "from-env" || c.Secret != "a=b" || c.Addr != "127.0.0.1:8080" || c.URL != "http://127.0.0.1:8080" {
		t.Errorf("DataDir %q, Addr %q, URL %q, secret read right: %v", c.DataDir, c.Addr, c.URL, c.Secret == "a=b")
	}
}

func TestClock(t *testing.T) {
	if away := time.Until(load(t, nil, "").Now()).Abs(); away > time.Minute {
		t.Errorf("without a setting the clock is %v away", away)
	}
	now := load(t, map[string]string{"TEST_CLOCK": "2030-01-19T08:00:00Z"}, "").Now
	first := now()
	if ran := first.Sub(time.Date(2030, 1, 19, 8, 0, 0, 0, time.UTC)); ran < 0 || ran > time.Minute || !now().After(first) {
		t.Errorf("it began %v after the time that was set, or stands still", ran)
	}
	for env, ok := range map[string]bool{"test": true, "development": true, "production": false, "prod": false} {
		t.Setenv("APP_ENV", env)
		if _, err := config.Load(filepath.Join(t.TempDir(), ".env")); (err == nil) != ok || (err != nil && !strings.Contains(err.Error(), "TEST_CLOCK is for tests")) {
			t.Errorf("with APP_ENV %s: %v", env, err)
		}
	}
	t.Setenv("TEST_CLOCK", "tomorrow")
	if _, err := config.Load(filepath.Join(t.TempDir(), ".env")); err == nil || !strings.Contains(err.Error(), "TEST_CLOCK must be") {
		t.Errorf("got %v", err)
	}
}

func TestBadLineDoesNotShowItsText(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte("ADDR=127.0.0.1:1\nsecret-text\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(path); err == nil || !strings.Contains(err.Error(), "line 2") || strings.Contains(err.Error(), "secret-text") {
		t.Errorf("got %v", err)
	}
}

func TestCheckServe(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"ready":            {map[string]string{"APP_SECRET": secret}, ""},
		"IPv6 loopback":    {map[string]string{"APP_SECRET": secret, "ADDR": "[::1]:8080"}, ""},
		"no secret":        {nil, "APP_SECRET is not set"},
		"short secret":     {map[string]string{"APP_SECRET": "short"}, "too short"},
		"open to others":   {map[string]string{"APP_SECRET": secret, "ADDR": "0.0.0.0:8080"}, "ALLOW_REMOTE=1"},
		"open on any":      {map[string]string{"APP_SECRET": secret, "ADDR": ":8080"}, "ALLOW_REMOTE=1"},
		"allowed":          {map[string]string{"APP_SECRET": secret, "ADDR": "0.0.0.0:8080", "ALLOW_REMOTE": "1"}, ""},
		"address, no port": {map[string]string{"APP_SECRET": secret, "ADDR": "127.0.0.1", "APP_URL": "http://127.0.0.1"}, "ADDR must be"},
		"clock of a test":  {map[string]string{"APP_SECRET": secret, "TEST_CLOCK": "2030-01-19T08:00:00Z"}, ""},
		"clock for others": {map[string]string{"APP_SECRET": secret, "TEST_CLOCK": "2030-01-19T08:00:00Z", "APP_URL": "https://a.example"}, "TEST_CLOCK is for tests"},
		"URL with a path":  {map[string]string{"APP_SECRET": secret, "APP_URL": "https://a.example/audits"}, "APP_URL must be"},
	} {
		t.Run(name, func(t *testing.T) {
			err := load(t, c.env, "").CheckServe()
			if (err == nil) != (c.want == "") || (err != nil && !strings.Contains(err.Error(), c.want)) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestPrintURL(t *testing.T) {
	for name, c := range map[string]struct {
		env  map[string]string
		want string
	}{
		"usual":            {nil, "http://127.0.0.1:8080"},
		"while developing": {map[string]string{"APP_URL": "http://127.0.0.1:5173"}, "http://127.0.0.1:5173"},
		"public name":      {map[string]string{"APP_URL": "https://audits.example.com", "ADDR": "0.0.0.0:9000"}, "http://127.0.0.1:9000"},
		"one address":      {map[string]string{"APP_URL": "https://audits.example.com", "ADDR": "10.0.0.5:9000"}, "http://10.0.0.5:9000"},
	} {
		t.Run(name, func(t *testing.T) {
			if u, err := load(t, c.env, "").PrintURL(); err != nil || u.String() != c.want {
				t.Errorf("got %v %v, want %s", u, err, c.want)
			}
		})
	}
}
