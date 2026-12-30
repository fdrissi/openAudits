// Package backup makes one file of the database and the files that the app keeps on this computer, and puts it back in an
// empty folder. The file is an ordinary zip that ends with a check of itself.
package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"audit/internal/db"
)

const (
	databaseName = "audit.db"
	outsideName  = "outside.txt"
	storageName  = "storage"

	// The comment of the zip is the last thing in it: this text and the SHA-256 of everything before the hash.
	mark       = "Backup of the audit app, version 1. SHA-256 of all before: "
	hashLength = 2 * sha256.Size

	// rounds is how often the database is copied again because files went away meanwhile.
	rounds = 5
)

// Contents says what is in a backup, and what is not.
type Contents struct {
	// Files is how many files the folder of the app holds.
	Files int
	// Lost are copies of files that the database names and the folder does not have, or not as they were taken in.
	Lost []string
	// Outside are the storages of one's own, with how many files stay there.
	Outside []Outside
}

type Outside struct {
	Name  string
	Files int
}

// Make writes a new file with what is in the data folder dir. The app can go on meanwhile: the database is as it was at
// one moment, with every file that it named then.
func Make(ctx context.Context, dir, file string) (Contents, error) {
	if _, err := os.Stat(filepath.Join(dir, databaseName)); err != nil {
		return Contents{}, fmt.Errorf("there is no data in %s: %w", dir, err)
	}
	live, err := db.Open(ctx, dir)
	if err != nil {
		return Contents{}, err
	}
	defer live.Close()
	temporary, err := os.MkdirTemp(dir, "backup-*")
	if err != nil {
		return Contents{}, err
	}
	defer os.RemoveAll(temporary)

	target, err := os.OpenFile(file, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return Contents{}, fmt.Errorf("%s is already there. Choose another name", file)
	}
	if err != nil {
		return Contents{}, err
	}
	b := maker{live: live, folder: filepath.Join(dir, storageName), copied: filepath.Join(temporary, "copy"), zip: zip.NewWriter(target), has: map[string]bool{}}
	out, err := b.make(ctx)
	if err == nil {
		err = seal(target)
	}
	if err = errors.Join(err, target.Close()); err != nil {
		os.Remove(file)
		return Contents{}, err
	}
	return out, nil
}

type maker struct {
	live *db.DB
	// folder has the files, and copied gets the copy of the database.
	folder, copied string
	zip            *zip.Writer
	// has are the keys of the files that are in the zip.
	has map[string]bool
}

func (b *maker) make(ctx context.Context) (Contents, error) {
	lost, err := b.together(ctx)
	if err != nil {
		return Contents{}, err
	}
	out, outside, err := describe(ctx, b.copied)
	if err != nil {
		return out, err
	}
	out.Lost = lost
	if outside != "" {
		if err := b.add(outsideName, zip.Deflate, strings.NewReader(outside)); err != nil {
			return out, err
		}
	}
	database, err := os.Open(filepath.Join(b.copied, databaseName))
	if err != nil {
		return out, err
	}
	defer database.Close()
	if err := b.add(databaseName, zip.Deflate, database); err != nil {
		return out, err
	}
	if err := b.zip.SetComment(mark + strings.Repeat("0", hashLength)); err != nil {
		return out, err
	}
	return out, b.zip.Close()
}

func (b *maker) add(name string, method uint16, from io.Reader) error {
	entry, err := b.zip.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: time.Now()})
	if err == nil {
		_, err = io.Copy(entry, from)
	}
	return err
}

// together copies the database and the files so that they belong together. It returns the files that are lost.
func (b *maker) together(ctx context.Context) ([]string, error) {
	// Most files go in before the database is copied. Those that are deleted or moved afterwards are in already, so only the
	// few that come and go in between need another round.
	files, err := inFolder(ctx, b.live)
	if err != nil {
		return nil, err
	}
	if _, err := b.addFiles(ctx, files); err != nil {
		return nil, err
	}
	for range rounds {
		if err := b.copyDatabase(ctx); err != nil {
			return nil, err
		}
		lost, again, err := b.addRest(ctx)
		if err != nil || !again {
			return lost, err
		}
	}
	return nil, errors.New("files were moved or deleted all the time. Try again when that is done")
}

// addRest puts in what the copy of the database has and the zip has not. It returns the files that are lost, or that the
// database has to be copied again, because some went away since.
func (b *maker) addRest(ctx context.Context) (lost []string, again bool, err error) {
	copied, err := db.Open(ctx, b.copied)
	if err != nil {
		return nil, false, err
	}
	files, err := inFolder(ctx, copied)
	if err := errors.Join(err, copied.Close()); err != nil {
		return nil, false, err
	}
	missing, err := b.addFiles(ctx, files)
	if err != nil || len(missing) == 0 {
		return nil, false, err
	}
	var still int
	err = b.live.Read.QueryRowContext(ctx, `SELECT count(DISTINCT c.key)`+wanted+` AND c.key IN (SELECT value FROM json_each(?))`, db.List(missing)).Scan(&still)
	if err != nil || still < len(missing) {
		return nil, true, err
	}
	return missing, false, nil
}

// copyDatabase makes a copy of the database as it is at this moment, also while the app writes to it.
func (b *maker) copyDatabase(ctx context.Context) error {
	if err := errors.Join(os.RemoveAll(b.copied), os.Mkdir(b.copied, 0o700)); err != nil {
		return err
	}
	return b.live.CopyTo(ctx, filepath.Join(b.copied, databaseName))
}

// wanted are the copies of files in the folder of the app, without those of files that were taken away.
const wanted = ` FROM file_copies c JOIN files f ON f.id = c.file_id JOIN storages s ON s.id = c.storage_id
	WHERE s.provider = 'local' AND (f.archived_at IS NULL OR f.kept = 1)`

type fileCopy struct{ key, sha256 string }

func inFolder(ctx context.Context, database *db.DB) ([]fileCopy, error) {
	rows, err := database.Read.QueryContext(ctx, `SELECT DISTINCT c.key, c.sha256`+wanted+` ORDER BY c.key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var files []fileCopy
	for rows.Next() {
		var f fileCopy
		if err := rows.Scan(&f.key, &f.sha256); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, rows.Err()
}

// addFiles puts the files in that are not in yet. It returns the ones that the folder does not have as they should be.
func (b *maker) addFiles(ctx context.Context, files []fileCopy) (missing []string, err error) {
	if len(files) == 0 {
		return nil, nil
	}
	root, err := os.OpenRoot(b.folder)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	for _, f := range files {
		if b.has[f.key] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body, err := root.ReadFile(f.key)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if sum := sha256.Sum256(body); err != nil || hex.EncodeToString(sum[:]) != f.sha256 {
			missing = append(missing, f.key)
			continue
		}
		// Photos do not get smaller.
		if err := b.add(storageName+"/"+f.key, zip.Store, bytes.NewReader(body)); err != nil {
			return nil, err
		}
		b.has[f.key] = true
	}
	return missing, nil
}

// describe counts the files of the database in a folder, and lists those that are in a storage of one's own.
func describe(ctx context.Context, dir string) (Contents, string, error) {
	var out Contents
	database, err := db.Open(ctx, dir)
	if err != nil {
		return out, "", err
	}
	defer database.Close()
	if err := database.Read.QueryRowContext(ctx, `SELECT count(DISTINCT f.id)`+wanted).Scan(&out.Files); err != nil {
		return out, "", err
	}
	rows, err := database.Read.QueryContext(ctx,
		`SELECT s.id, s.name, f.id, f.name, c.key FROM file_copies c JOIN files f ON f.id = c.file_id JOIN storages s ON s.id = c.storage_id
		 WHERE s.provider <> 'local' AND (f.archived_at IS NULL OR f.kept = 1) ORDER BY s.name, s.id, f.id, c.copy`)
	if err != nil {
		return out, "", err
	}
	defer rows.Close()
	var list strings.Builder
	var storage, file string
	for rows.Next() {
		var storageID, storageName, fileID, name, key string
		if err := rows.Scan(&storageID, &storageName, &fileID, &name, &key); err != nil {
			return out, "", err
		}
		if storageID != storage {
			storage = storageID
			out.Outside = append(out.Outside, Outside{Name: storageName})
		}
		if fileID != file {
			file = fileID
			out.Outside[len(out.Outside)-1].Files++
		}
		fmt.Fprintf(&list, "%s\t%s\t%s\n", storageName, key, name)
	}
	return out, list.String(), rows.Err()
}

// seal replaces the zeros at the end of a file with the hash of all that is before them.
func seal(file *os.File) error {
	sum, err := sumOf(file)
	if err != nil {
		return err
	}
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if _, err := file.WriteAt([]byte(sum), size-hashLength); err != nil {
		return err
	}
	return file.Sync()
}

func sumOf(file *os.File) (string, error) {
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil {
		return "", err
	}
	sum := sha256.New()
	_, err = io.Copy(sum, io.NewSectionReader(file, 0, size-hashLength))
	return hex.EncodeToString(sum.Sum(nil)), err
}
