package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/storage"
	"audit/internal/testkit"
)

// quick is how long the tests let a storage stand still.
const quick = 300 * time.Millisecond

func bucket(at *testkit.S3Server, change func(*storage.S3Options)) *storage.S3 {
	o := storage.S3Options{Endpoint: at.URL, Region: at.Region, Bucket: at.Bucket, PathStyle: true, KeyID: at.KeyID, Secret: at.Secret, Wait: quick}
	if change != nil {
		change(&o)
	}
	return storage.NewS3(o)
}

// drivers are the same storage from the outside, whatever is behind it.
func drivers(t *testing.T) map[string]storage.Storage {
	local, err := storage.OpenLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { local.Close() })
	return map[string]storage.Storage{
		"local":              local,
		"bucket":             bucket(testkit.NewS3Server(t), nil),
		"folder of a bucket": bucket(testkit.NewS3Server(t), func(o *storage.S3Options) { o.Folder = "audits/photos" }),
	}
}

func get(s storage.Storage, key string) ([]byte, error) {
	file, err := s.Get(context.Background(), key)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func TestEveryDriver(t *testing.T) {
	t.Parallel()
	for name, s := range drivers(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			const key = "files/ab/one/full-X.jpg"
			large := bytes.Repeat([]byte("a large photo "), 200_000)
			for _, body := range [][]byte{[]byte("first"), []byte("second time"), {}, large} {
				if err := s.Put(ctx, key, bytes.NewReader(body), int64(len(body)), "image/jpeg"); err != nil {
					t.Fatal(err)
				}
				got, err := get(s, key)
				if err != nil || !bytes.Equal(got, body) {
					t.Errorf("%d bytes came back as %d, %v", len(body), len(got), err)
				}
				if info, err := s.Stat(ctx, key); err != nil || info.Size != int64(len(body)) {
					t.Errorf("stat: %+v, %v", info, err)
				}
			}
			for range 2 { // a second time there is nothing to delete, which is fine
				if err := s.Delete(ctx, key); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := get(s, key); !errors.Is(err, storage.ErrNotFound) {
				t.Errorf("get after delete: %v", err)
			}
			if _, err := s.Stat(ctx, key); !errors.Is(err, storage.ErrNotFound) {
				t.Errorf("stat after delete: %v", err)
			}

			for _, size := range []int64{4, 6} {
				if err := s.Put(ctx, key, strings.NewReader("short"), size, ""); err == nil {
					t.Errorf("5 bytes were taken for %d", size)
				}
			}
			if _, err := s.Stat(ctx, key); !errors.Is(err, storage.ErrNotFound) {
				t.Errorf("a file with the wrong size was kept: %v", err)
			}
			for _, bad := range []string{"", ".", "..", "secret", "../outside/secret", "files/../../outside/secret", "/etc/passwd", "files//x"} {
				if err := s.Put(ctx, bad, strings.NewReader("x"), 1, ""); err == nil {
					t.Errorf("put %q worked", bad)
				}
				if _, err := get(s, bad); err == nil {
					t.Errorf("get %q worked", bad)
				}
				if s.Delete(ctx, bad) == nil {
					t.Errorf("delete %q worked", bad)
				}
			}
			ended, end := context.WithCancel(ctx)
			end()
			if err := s.Put(ended, key, strings.NewReader("x"), 1, ""); !errors.Is(err, context.Canceled) {
				t.Errorf("put for a request that ended: %v", err)
			}

			if err := storage.Check(ctx, s); err != nil {
				t.Errorf("check: %v", err)
			}
		})
	}
}

func TestCheckLeavesNothing(t *testing.T) {
	t.Parallel()
	at := testkit.NewS3Server(t)
	if err := storage.Check(t.Context(), bucket(at, func(o *storage.S3Options) { o.Folder = "audits" })); err != nil {
		t.Fatal(err)
	}
	if left := at.Keys(); len(left) > 0 {
		t.Errorf("left %v", left)
	}
	at.Lock()
	defer at.Unlock()
	if len(at.Requests) != 3 || !strings.HasPrefix(at.Requests[0], "PUT audits/test/") || !strings.HasPrefix(at.Requests[1], "GET ") || !strings.HasPrefix(at.Requests[2], "DELETE ") {
		t.Errorf("requests %v", at.Requests)
	}
}

// Each thing that goes wrong is named with its step, and nothing says the secret.
func TestWhatGoesWrong(t *testing.T) {
	t.Parallel()
	always := func(fault testkit.S3Fault) func(string, string) testkit.S3Fault {
		return func(string, string) testkit.S3Fault { return fault }
	}
	on := func(method string, fault testkit.S3Fault) func(string, string) testkit.S3Fault {
		return func(m, _ string) testkit.S3Fault {
			if m == method {
				return fault
			}
			return testkit.S3Fault{}
		}
	}
	for name, c := range map[string]struct {
		change func(*storage.S3Options)
		fault  func(method, key string) testkit.S3Fault
		step   storage.Step
		kind   storage.Kind
		code   string
	}{
		"wrong key id":              {change: func(o *storage.S3Options) { o.KeyID = "TEST-OTHER" }, step: storage.Writing, kind: storage.WrongKey, code: "InvalidAccessKeyId"},
		"wrong secret":              {change: func(o *storage.S3Options) { o.Secret = "test-other" }, step: storage.Writing, kind: storage.WrongKey, code: "SignatureDoesNotMatch"},
		"wrong bucket":              {change: func(o *storage.S3Options) { o.Bucket = "other-bucket" }, step: storage.Writing, kind: storage.NoBucket, code: "NoSuchBucket"},
		"wrong region":              {change: func(o *storage.S3Options) { o.Region = "us-east-1" }, step: storage.Writing, kind: storage.WrongRegion, code: "AuthorizationHeaderMalformed"},
		"nobody there":              {change: func(o *storage.S3Options) { o.Endpoint = "http://127.0.0.1:1" }, step: storage.Writing, kind: storage.NoAnswer},
		"no encryption, not here":   {change: func(o *storage.S3Options) { o.Endpoint = "http://192.0.2.1" }, step: storage.Writing, kind: storage.NoAnswer},
		"403 while writing":         {fault: on("PUT", testkit.S3Fault{Status: 403, Code: "AccessDenied"}), step: storage.Writing, kind: storage.Denied, code: "AccessDenied"},
		"403 while reading":         {fault: on("GET", testkit.S3Fault{Status: 403, Code: "AccessDenied"}), step: storage.Reading, kind: storage.Denied, code: "AccessDenied"},
		"403 while deleting":        {fault: on("DELETE", testkit.S3Fault{Status: 403, Code: "AccessDenied"}), step: storage.Deleting, kind: storage.Denied, code: "AccessDenied"},
		"404 while reading":         {fault: on("GET", testkit.S3Fault{Status: 404, Code: "NoSuchKey"}), step: storage.Reading, kind: storage.Changed},
		"500":                       {fault: always(testkit.S3Fault{Status: 500, Code: "InternalError"}), step: storage.Writing, kind: storage.Failed, code: "InternalError"},
		"503 with a code of theirs": {fault: always(testkit.S3Fault{Status: 503, Code: "key " + testkit.S3Secret}), step: storage.Writing, kind: storage.Failed, code: "HTTP 503"},
		"wrong clock":               {fault: always(testkit.S3Fault{Status: 403, Code: "RequestTimeTooSkewed"}), step: storage.Writing, kind: storage.WrongClock, code: "RequestTimeTooSkewed"},
		"no answer to a write":      {fault: on("PUT", testkit.S3Fault{Silent: true}), step: storage.Writing, kind: storage.NoAnswer},
		"no answer to a read":       {fault: on("GET", testkit.S3Fault{Silent: true}), step: storage.Reading, kind: storage.NoAnswer},
		"no answer to a delete":     {fault: on("DELETE", testkit.S3Fault{Silent: true}), step: storage.Deleting, kind: storage.NoAnswer},
		"cut in the middle":         {fault: on("GET", testkit.S3Fault{Cut: true}), step: storage.Reading, kind: storage.Cut},
		"another file":              {fault: on("GET", testkit.S3Fault{Other: []byte("something else")}), step: storage.Reading, kind: storage.Changed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			at := testkit.NewS3Server(t)
			at.Break(c.fault)
			err := storage.Check(t.Context(), bucket(at, c.change))
			var problem *storage.Problem
			if !errors.As(err, &problem) || problem.Step != c.step || problem.Kind != c.kind || problem.Code != c.code {
				t.Fatalf("got %+v, want %s %s %s", err, c.step, c.kind, c.code)
			}
			for _, text := range []string{err.Error(), problem.Reason()} {
				if strings.Contains(text, testkit.S3Secret) || strings.Contains(text, at.URL) || strings.Contains(text, "AWS4") {
					t.Errorf("it says too much: %s", text)
				}
			}
			if !strings.HasSuffix(problem.Reason(), ".") {
				t.Errorf("reason %q", problem.Reason())
			}
		})
	}
}

// A redirect would take the signature to another address.
func TestRedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	asked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	defer other.Close()
	for _, status := range []int{301, 302, 307, 308} {
		at := testkit.NewS3Server(t)
		at.Break(func(string, string) testkit.S3Fault {
			return testkit.S3Fault{Status: status, Code: "PermanentRedirect", Location: other.URL + "/audit-photos/x"}
		})
		var problem *storage.Problem
		if err := storage.Check(t.Context(), bucket(at, nil)); !errors.As(err, &problem) || problem.Kind != storage.WrongRegion {
			t.Errorf("%d: %v", status, err)
		}
	}
	if asked {
		t.Error("the other address was asked")
	}
}

func TestCertificateThatNobodyKnows(t *testing.T) {
	t.Parallel()
	asked := false
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked = true }))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	at := storage.NewS3(storage.S3Options{Endpoint: server.URL, Region: "x", Bucket: "audit-photos", PathStyle: true, KeyID: testkit.S3KeyID, Secret: testkit.S3Secret, Wait: quick})
	var problem *storage.Problem
	if err := storage.Check(t.Context(), at); !errors.As(err, &problem) || problem.Kind != storage.BadCertificate || asked {
		t.Errorf("got %v, asked %v", err, asked)
	}
}

// A large photo on a slow line takes much longer than the wait, and arrives, as long as something moves.
func TestSlowIsNotBroken(t *testing.T) {
	t.Parallel()
	const wait = 900 * time.Millisecond
	at := testkit.NewS3Server(t)
	at.Break(func(string, string) testkit.S3Fault { return testkit.S3Fault{Drip: 25 * time.Millisecond} })
	s, photo := bucket(at, func(o *storage.S3Options) { o.Wait = wait }), bytes.Repeat([]byte("0123456789abcdef"), 256<<10)
	started := time.Now()
	if err := s.Put(t.Context(), "files/ab/one/full.jpg", bytes.NewReader(photo), int64(len(photo)), "image/jpeg"); err != nil {
		t.Fatalf("up: %v", err)
	}
	if took := time.Since(started); took < wait {
		t.Fatalf("it took only %s, so nothing was slow", took)
	}
	started = time.Now()
	got, err := get(s, "files/ab/one/full.jpg")
	if err != nil || !bytes.Equal(got, photo) {
		t.Fatalf("down: %d bytes, %v", len(got), err)
	}
	if took := time.Since(started); took < wait {
		t.Fatalf("it took only %s, so nothing was slow", took)
	}
	if n := len(at.Keys()); n != 1 {
		t.Errorf("%d files", n)
	}
	at.Lock()
	defer at.Unlock()
	if len(at.Requests) != 2 {
		t.Errorf("it was tried more than once: %v", at.Requests)
	}
}

// Someone who reads slowly is not a storage that stands still.
func TestSlowReader(t *testing.T) {
	t.Parallel()
	at, photo := testkit.NewS3Server(t), bytes.Repeat([]byte("x"), 1<<20)
	s := bucket(at, nil)
	if err := s.Put(t.Context(), "files/ab/one/full.jpg", bytes.NewReader(photo), int64(len(photo)), ""); err != nil {
		t.Fatal(err)
	}
	file, err := s.Get(t.Context(), "files/ab/one/full.jpg")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	time.Sleep(2 * quick)
	if got, err := io.ReadAll(file); err != nil || len(got) != len(photo) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
}

// What fails once and works then is no failure, and the file is sent again from its start.
func TestTriesAgain(t *testing.T) {
	t.Parallel()
	at := testkit.NewS3Server(t)
	tries := 0
	at.Break(func(string, string) testkit.S3Fault {
		if tries++; tries%2 == 1 {
			return testkit.S3Fault{Status: 500, Code: "InternalError"}
		}
		return testkit.S3Fault{}
	})
	s := bucket(at, nil)
	if err := s.Put(t.Context(), "files/ab/one/full.jpg", strings.NewReader("a photo"), 7, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := get(s, "files/ab/one/full.jpg"); string(got) != "a photo" || err != nil {
		t.Errorf("got %q, %v", got, err)
	}
	if keys := at.Keys(); !slices.Equal(keys, []string{"files/ab/one/full.jpg"}) {
		t.Errorf("keys %v", keys)
	}
}

// Keys come from the settings only, never from what else this computer has.
func TestNothingFromTheEnvironment(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "credentials")
	if err := os.WriteFile(file, []byte("[default]\naws_access_key_id = "+testkit.S3KeyID+"\naws_secret_access_key = "+testkit.S3Secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", file)
	t.Setenv("AWS_ACCESS_KEY_ID", testkit.S3KeyID)
	t.Setenv("AWS_SECRET_ACCESS_KEY", testkit.S3Secret)
	at := testkit.NewS3Server(t)
	var problem *storage.Problem
	if err := storage.Check(t.Context(), bucket(at, func(o *storage.S3Options) { o.Secret = "test-other" })); !errors.As(err, &problem) || problem.Kind != storage.WrongKey {
		t.Errorf("got %v", err)
	}
}
