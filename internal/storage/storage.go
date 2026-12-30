// Package storage keeps the bytes of files, in a folder or in a bucket. What they belong to is in the database.
package storage

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
)

var (
	ErrNotFound = errors.New("the storage has no file with this key")
	errBadKey   = errors.New("this key is not allowed")
)

// Info is what a storage says about a file without reading it.
type Info struct{ Size int64 }

// Storage keeps files by key, such as files/ab/<id>/thumb.jpg.
type Storage interface {
	// Put keeps the size bytes of r, which it may read more than once. What was there before under the key is
	// replaced, all at once.
	Put(ctx context.Context, key string, r io.ReadSeeker, size int64, contentType string) error
	// Get returns what is there. When it stops half way, reading ends in an error and not in io.EOF.
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete also works when there is nothing to delete.
	Delete(ctx context.Context, key string) error
	Stat(ctx context.Context, key string) (Info, error)
}

// Local keeps files in a folder. No key can reach outside it, not through a link either.
type Local struct{ root *os.Root }

// unfinished holds files that are being written.
const unfinished = "unfinished"

// OpenLocal opens the folder, makes it when it is not there, and clears what an earlier run left half written.
func OpenLocal(dir string) (*Local, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if err := errors.Join(root.RemoveAll(unfinished), root.Mkdir(unfinished, 0o700)); err != nil {
		root.Close()
		return nil, err
	}
	return &Local{root}, nil
}

func (l *Local) Close() error { return l.root.Close() }

func check(key string) error {
	if !filepath.IsLocal(key) || path.Clean(key) != key || path.Dir(key) == "." || path.Dir(key) == unfinished {
		return fmt.Errorf("%w: %q", errBadKey, key)
	}
	return nil
}

// sized goes back to the start of r, and makes sure that it holds size bytes.
func sized(r io.Seeker, size int64) error {
	has, err := r.Seek(0, io.SeekEnd)
	if err == nil && has != size {
		err = fmt.Errorf("got %d bytes instead of %d", has, size)
	}
	if err != nil {
		return err
	}
	_, err = r.Seek(0, io.SeekStart)
	return err
}

func (l *Local) Put(ctx context.Context, key string, r io.ReadSeeker, size int64, _ string) (err error) {
	if err := check(key); err != nil {
		return err
	}
	if err := sized(r, size); err != nil {
		return err
	}
	temporary := path.Join(unfinished, rand.Text())
	file, err := l.root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			l.root.Remove(temporary)
		}
	}()
	written, err := io.Copy(file, r)
	if err == nil && written != size {
		err = fmt.Errorf("got %d bytes instead of %d", written, size)
	}
	if err == nil {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close(), ctx.Err()); err != nil {
		return err
	}
	if err := l.root.MkdirAll(path.Dir(key), 0o700); err != nil {
		return err
	}
	return l.root.Rename(temporary, key)
}

func (l *Local) Get(_ context.Context, key string) (io.ReadCloser, error) {
	if err := check(key); err != nil {
		return nil, err
	}
	file, err := l.root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return file, err
}

func (l *Local) Delete(_ context.Context, key string) error {
	if err := check(key); err != nil {
		return err
	}
	if err := l.root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// The folder of the file goes with its last copy. While there are others this does nothing.
	l.root.Remove(path.Dir(key))
	return nil
}

func (l *Local) Stat(_ context.Context, key string) (Info, error) {
	if err := check(key); err != nil {
		return Info{}, err
	}
	info, err := l.root.Stat(key)
	if errors.Is(err, fs.ErrNotExist) {
		return Info{}, ErrNotFound
	}
	if err != nil {
		return Info{}, err
	}
	return Info{info.Size()}, nil
}
