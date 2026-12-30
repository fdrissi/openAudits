package testkit

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"audit/internal/db"
	"audit/internal/files"
	"audit/internal/seed"
	"audit/internal/storages"
)

// folder has the files of a folder by their path in it.
type folder map[string][]byte

func (f folder) writeTo(dir string) error {
	for name, body := range f {
		path := filepath.Join(dir, name)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, body, 0o600)); err != nil {
			return err
		}
	}
	return nil
}

func readFolder(dir string) (folder, error) {
	f := folder{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err == nil {
			f[name], err = os.ReadFile(path)
		}
		return err
	})
	return f, err
}

// made is a database as every test starts with it, and what it keeps outside. Making one takes far longer than copying it.
type made struct{ database, kept folder }

var (
	empty  = sync.OnceValues(func() (made, error) { return makeOnce(false) })
	sample = sync.OnceValues(func() (made, error) { return makeOnce(true) })
)

func makeOnce(withSample bool) (m made, err error) {
	dir, err := os.MkdirTemp("", "testkit-*")
	if err != nil {
		return m, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	at, keptIn := filepath.Join(dir, "db"), filepath.Join(dir, "kept")
	if err := fill(at, keptIn, withSample); err != nil {
		return m, err
	}
	if m.database, err = readFolder(at); err != nil || !withSample {
		return m, err
	}
	m.kept, err = readFolder(keptIn)
	return m, err
}

func fill(at, keptIn string, withSample bool) (err error) {
	ctx := context.Background() // not that of the one test that comes first
	database, err := db.Open(ctx, at)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, database.Close()) }()
	if _, err := database.Migrate(ctx); err != nil || !withSample {
		return err
	}
	places, err := storages.New(storages.Options{DB: database, Dir: keptIn, Secret: Secret, Log: slog.New(slog.DiscardHandler), Now: time.Now})
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, places.Close()) }()
	kept, err := files.New(files.Options{DB: database, Storages: places, Dir: keptIn, Now: time.Now})
	if err != nil {
		return err
	}
	if _, err := seed.Run(ctx, database, kept, Password, Start); err != nil {
		return err
	}
	_, err = database.Write.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE password_hash <> ''`, lightHash())
	return err
}

// lightHash is Password with the smallest settings, which are part of a hash. With the full ones a race run spends most
// of its time on signing in. A password that a test sets, and an email that is not known, still take the full ones.
func lightHash() string {
	salt := []byte("salt for a test.")
	b64 := base64.RawStdEncoding.EncodeToString
	return fmt.Sprintf("$argon2id$v=%d$m=8,t=1,p=1$%s$%s", argon2.Version, b64(salt), b64(argon2.IDKey([]byte(Password), salt, 1, 8, 1, 32)))
}
