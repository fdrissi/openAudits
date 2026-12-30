package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T, dir string) *Local {
	t.Helper()
	l, err := OpenLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func TestLocal(t *testing.T) {
	ctx, l := context.Background(), open(t, t.TempDir())
	const key = "files/ab/one/thumb.jpg"
	for _, body := range []string{"first", "second time"} {
		if err := l.Put(ctx, key, strings.NewReader(body), int64(len(body)), "image/jpeg"); err != nil {
			t.Fatal(err)
		}
		file, err := l.Get(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(file)
		file.Close()
		info, err := l.Stat(ctx, key)
		if string(got) != body || err != nil || info.Size != int64(len(body)) {
			t.Errorf("got %q, %v, %v", got, info, err)
		}
	}
	for range 2 { // a second time there is nothing to delete, which is fine
		if err := l.Delete(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := l.Get(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Errorf("get after delete: %v", err)
	}
	if _, err := l.Stat(ctx, key); !errors.Is(err, ErrNotFound) {
		t.Errorf("stat after delete: %v", err)
	}
}

func TestLocalKeepsNothingHalfWritten(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	l := open(t, dir)
	if err := l.Put(ctx, "files/ab/one/full.jpg", strings.NewReader("short"), 100, ""); err == nil {
		t.Error("a file that ends early was kept")
	}
	if _, err := l.Stat(ctx, "files/ab/one/full.jpg"); !errors.Is(err, ErrNotFound) {
		t.Errorf("stat: %v", err)
	}
	left, err := os.ReadDir(filepath.Join(dir, unfinished))
	if err != nil || len(left) > 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
	// As after a crash.
	if err := os.WriteFile(filepath.Join(dir, unfinished, "old"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	open(t, dir)
	if left, _ := os.ReadDir(filepath.Join(dir, unfinished)); len(left) > 0 {
		t.Errorf("left after opening again: %v", left)
	}
}

func TestLocalKeysStayInside(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	inside, outside := filepath.Join(dir, "inside"), filepath.Join(dir, "outside")
	l := open(t, inside)
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(inside, "link")); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", ".", "..", "secret", "../outside/secret", "files/../../outside/secret", outside + "/secret", "link/secret", "files//x", "unfinished/x"} {
		if err := l.Put(ctx, key, strings.NewReader("x"), 1, ""); err == nil {
			t.Errorf("put %q worked", key)
		}
		if file, err := l.Get(ctx, key); err == nil {
			file.Close()
			t.Errorf("get %q worked", key)
		}
		if _, err := l.Stat(ctx, key); err == nil {
			t.Errorf("stat %q worked", key)
		}
		if err := l.Delete(ctx, key); err == nil {
			t.Errorf("delete %q worked", key)
		}
	}
	if body, err := os.ReadFile(filepath.Join(outside, "secret")); err != nil || string(body) != "secret" {
		t.Errorf("the file outside changed: %q, %v", body, err)
	}
}
