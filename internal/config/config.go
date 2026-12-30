// Package config reads the settings from the environment and the .env file.
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config holds the settings. Its secrets must never reach a log.
type Config struct {
	Addr         string
	DataDir      string
	Secret       string
	Env          string
	URL          string
	AllowRemote  bool
	SeedPassword string
	// ChromePath names the browser that makes the PDFs. Empty means the installed one.
	ChromePath string
	// Now is the clock of the app. TEST_CLOCK sets it to another time at the start, from where it runs on.
	Now func() time.Time
	// testClock reports whether it was set.
	testClock bool
}

const minSecret = 32

// Load reads the settings. The environment wins over the .env file at envFile, which may be missing.
func Load(envFile string) (Config, error) {
	file, err := readEnvFile(envFile)
	if err != nil {
		return Config{}, err
	}
	get := func(name, fallback string) string {
		if v, ok := os.LookupEnv(name); ok && v != "" {
			return v
		}
		if v := file[name]; v != "" {
			return v
		}
		return fallback
	}
	c := Config{
		Addr:         get("ADDR", "127.0.0.1:8080"),
		DataDir:      get("DATA_DIR", "data"),
		Secret:       get("APP_SECRET", ""),
		Env:          get("APP_ENV", "development"),
		AllowRemote:  get("ALLOW_REMOTE", "") == "1",
		SeedPassword: get("SEED_PASSWORD", ""),
		ChromePath:   get("CHROME_PATH", ""),
	}
	c.URL = strings.TrimSuffix(get("APP_URL", "http://"+c.Addr), "/")
	c.Now = time.Now
	if text := get("TEST_CLOCK", ""); text != "" {
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return Config{}, errors.New("TEST_CLOCK must be a time such as 2027-01-19T08:00:00Z")
		}
		if c.Env != "development" && c.Env != "test" {
			return Config{}, errors.New("TEST_CLOCK is for tests. Take it away, or set APP_ENV to development or test")
		}
		ahead := time.Until(at)
		c.Now, c.testClock = func() time.Time { return time.Now().Add(ahead) }, true
	}
	return c, nil
}

// CheckServe says why the server must not start with these settings, if it must not.
func (c Config) CheckServe() error {
	if c.Secret == "" {
		return errors.New("APP_SECRET is not set. Run make setup, or put a long random value in .env")
	}
	if len(c.Secret) < minSecret {
		return fmt.Errorf("APP_SECRET is too short. Use at least %d characters", minSecret)
	}
	if u, err := url.Parse(c.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" {
		return errors.New("APP_URL must be an address such as https://audits.example.com, with no path")
	}
	if u, _ := url.Parse(c.URL); c.testClock && !loopback(u.Hostname()) {
		return errors.New("TEST_CLOCK is for tests on this computer. Take it away to serve " + c.URL)
	}
	host, _, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return fmt.Errorf("ADDR must be a host and a port, such as 127.0.0.1:8080: %w", err)
	}
	if !loopback(host) && !c.AllowRemote {
		return fmt.Errorf("ADDR %s can be reached from other computers. Set ALLOW_REMOTE=1 if you mean that", c.Addr)
	}
	return nil
}

// PrintURL is where our own Chrome reaches the app: the app's own address when that is on this computer, or
// else the port the server listens on.
func (c Config) PrintURL() (*url.URL, error) {
	u, err := url.Parse(c.URL)
	if err != nil {
		return nil, err
	}
	if loopback(u.Hostname()) {
		return u, nil
	}
	host, port, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return nil, err
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return &url.URL{Scheme: "http", Host: net.JoinHostPort(host, port)}, nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

// Secure reports whether people reach the app over https.
func (c Config) Secure() bool {
	return strings.HasPrefix(c.URL, "https://")
}

func readEnvFile(path string) (map[string]string, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	values := map[string]string{}
	lines := bufio.NewScanner(file)
	for n := 1; lines.Scan(); n++ {
		line := strings.TrimSpace(lines.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			// The line itself may be a secret, so only its number is given.
			return nil, fmt.Errorf("%s line %d is not NAME=value", path, n)
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		values[strings.TrimSpace(name)] = value
	}
	return values, lines.Err()
}
