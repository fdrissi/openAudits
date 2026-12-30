package backup

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"audit/internal/db"
	"audit/internal/storage"
)

var errDamaged = errors.New("this is not a whole backup of the app. It was cut off or changed, or it is another file. Nothing was written")

// Restore puts a backup into the data folder dir, which must be empty or not there. The database comes last, so a folder
// that has it is complete.
func Restore(ctx context.Context, file, dir string) (out Contents, err error) {
	source, err := os.Open(file)
	if err != nil {
		return out, err
	}
	defer source.Close()
	entries, err := os.ReadDir(dir)
	missing := errors.Is(err, fs.ErrNotExist)
	if err != nil && !missing {
		return out, err
	}
	if len(entries) > 0 {
		return out, fmt.Errorf("%s is not empty: it has %s. A backup is only put into an empty folder. Move what is there somewhere else, or name another folder in DATA_DIR", dir, entries[0].Name())
	}
	archive, err := check(source)
	if err != nil {
		return out, err
	}

	half := filepath.Join(dir, "restoring")
	if err := os.MkdirAll(half, 0o700); err != nil {
		return out, err
	}
	defer func() {
		os.RemoveAll(half)
		if err != nil {
			os.RemoveAll(filepath.Join(dir, storageName))
			if missing {
				os.Remove(dir)
			}
		}
	}()
	if err := unpackDatabase(archive, half); err != nil {
		return out, err
	}
	if err := known(ctx, half); err != nil {
		return out, err
	}
	if out, _, err = describe(ctx, half); err != nil {
		return out, err
	}
	if out.Lost, err = unpackFiles(ctx, archive, source, half); err != nil {
		return out, err
	}
	return out, errors.Join(os.Rename(filepath.Join(half, storageName), filepath.Join(dir, storageName)), os.Rename(filepath.Join(half, databaseName), filepath.Join(dir, databaseName)))
}

// check opens a backup when every byte of it is as it was written.
func check(file *os.File) (*zip.Reader, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	end := make([]byte, len(mark)+hashLength)
	if !info.Mode().IsRegular() || info.Size() < int64(len(end)) {
		return nil, errDamaged
	}
	if _, err := file.ReadAt(end, info.Size()-int64(len(end))); err != nil {
		return nil, err
	}
	if string(end[:len(mark)]) != mark {
		return nil, errDamaged
	}
	sum, err := sumOf(file)
	if err != nil {
		return nil, err
	}
	if sum != string(end[len(mark):]) {
		return nil, errDamaged
	}
	return zip.NewReader(file, info.Size())
}

func unpackDatabase(archive *zip.Reader, dir string) error {
	from, err := archive.Open(databaseName)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenFile(filepath.Join(dir, databaseName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, to.Sync(), to.Close())
}

// known refuses a database that a newer version of the app made.
func known(ctx context.Context, dir string) error {
	database, err := db.Open(ctx, dir)
	if err != nil {
		return err
	}
	defer database.Close()
	has, knows, err := database.Versions(ctx)
	if err == nil && has > knows {
		err = errors.New("this backup is of a newer version of the app. Restore it with that version or a later one. Nothing was written")
	}
	return err
}

func unpackFiles(ctx context.Context, archive *zip.Reader, source io.ReaderAt, dir string) (lost []string, err error) {
	database, err := db.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	files, err := inFolder(ctx, database)
	if err := errors.Join(err, database.Close()); err != nil {
		return nil, err
	}
	entries := map[string]*zip.File{}
	for _, entry := range archive.File {
		entries[entry.Name] = entry
	}
	to, err := storage.OpenLocal(filepath.Join(dir, storageName))
	if err != nil {
		return nil, err
	}
	defer to.Close()
	for _, f := range files {
		entry := entries[storageName+"/"+f.key]
		if entry == nil {
			lost = append(lost, f.key)
			continue
		}
		at, err := entry.DataOffset()
		if err != nil {
			return nil, err
		}
		size := int64(entry.UncompressedSize64)
		if err := to.Put(ctx, f.key, io.NewSectionReader(source, at, size), size, ""); err != nil {
			return nil, err
		}
	}
	return lost, nil
}
