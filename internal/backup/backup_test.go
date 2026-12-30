package backup

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/files"
	"audit/internal/model"
	"audit/internal/seed"
	"audit/internal/testkit"
)

type kit struct {
	*testing.T
	dir             string
	db              *db.DB
	audits          *audits.Service
	files           *files.Service
	who             access.Person
	audit, question string
}

// newKit has the sample data in one folder, as the app has it, and an audit in progress.
func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{T: t, dir: filepath.Join(t.TempDir(), "data"), audit: testkit.NewID()}
	var err error
	if k.db, err = db.Open(t.Context(), k.dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { k.db.Close() })
	if _, err := k.db.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	k.files = testkit.Files(t, k.db, k.dir)
	if _, err := seed.Run(t.Context(), k.db, k.files, testkit.Password, testkit.Start); err != nil {
		t.Fatal(err)
	}
	k.audits = audits.New(k.db, slog.New(slog.DiscardHandler), func() time.Time { return testkit.Start })
	k.who = testkit.Who(t, k.db, k.text(k.db, `SELECT id FROM users WHERE is_owner`))
	site := k.text(k.db, `SELECT id FROM sites WHERE code = 'HS'`)
	version := k.text(k.db, `SELECT current_version_id FROM checklists WHERE name = 'Food safety'`)
	k.question = k.text(k.db, `SELECT content ->> '$.sections[0].groups[0].questions[0].id' FROM checklist_versions WHERE id = '`+version+`'`)
	if _, err := k.audits.Save(t.Context(), k.who, k.audit, model.AuditDetails{ChecklistVersionID: version, SiteID: site, AuditorID: k.who.ID, Date: "2027-01-11", StartedAt: db.Time(testkit.Start), Rev: 1}); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k *kit) text(from *db.DB, query string) string {
	k.Helper()
	var text string
	if err := from.Read.QueryRowContext(k.Context(), query).Scan(&text); err != nil {
		k.Fatal(err)
	}
	return text
}

// add adds a document to the audit, which is quicker than a photo and kept in the same way.
func (k *kit) add(ctx context.Context, n int) (string, error) {
	id, body := testkit.NewID(), fmt.Appendf(nil, "a,b\n%d,2\n", n)
	sum := sha256.Sum256(body)
	hash := hex.EncodeToString(sum[:])
	if _, err := k.audits.SaveFile(ctx, k.who, id, model.FileDetails{
		AuditID: k.audit, QuestionID: k.question, Kind: model.FileKindAttachment, Name: fmt.Sprintf("list %04d.csv", n), Size: len(body), SHA256: hash, TakenAt: db.Time(testkit.Start), Rev: 1,
	}); err != nil {
		return "", err
	}
	_, err := k.files.Receive(ctx, k.who, id, int64(len(body)), hash, bytes.NewReader(body))
	return id, err
}

func (k *kit) drop(ctx context.Context, id string) error {
	if err := k.audits.RemoveFile(ctx, k.who, id); err != nil {
		return err
	}
	payload, err := json.Marshal(audits.DropPayload{CompanyID: k.who.CompanyID, FileIDs: []string{id}})
	if err != nil {
		return err
	}
	return k.files.Drop(ctx, payload)
}

// restored puts a backup into a new folder and opens it.
func (k *kit) restored(file string) (string, *db.DB, Contents) {
	k.Helper()
	dir := filepath.Join(k.TempDir(), "restored")
	has, err := Restore(k.Context(), file, dir)
	if err != nil {
		k.Fatal(err)
	}
	if got := names(k.T, dir); !slices.Equal(got, []string{databaseName, storageName}) {
		k.Errorf("the restored folder has %v", got)
	}
	database, err := db.Open(k.Context(), dir)
	if err != nil {
		k.Fatal(err)
	}
	k.Cleanup(func() { database.Close() })
	return dir, database, has
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, entry := range entries {
		out = append(out, entry.Name())
	}
	return out
}

// rows returns every row of every table with its number, by table.
func (k *kit) rows(from *db.DB) map[string][]string {
	k.Helper()
	tables, err := from.Read.QueryContext(k.Context(), `SELECT name, sql LIKE '%WITHOUT ROWID%' FROM sqlite_schema WHERE type = 'table' AND name <> 'sqlite_stat1' ORDER BY name`)
	if err != nil {
		k.Fatal(err)
	}
	defer tables.Close()
	out := map[string][]string{}
	for tables.Next() {
		var table string
		var plain bool
		if err := tables.Scan(&table, &plain); err != nil {
			k.Fatal(err)
		}
		number := `rowid`
		if plain {
			number = `0`
		}
		rows, err := from.Read.QueryContext(k.Context(), `SELECT `+number+`, * FROM "`+table+`"`)
		if err != nil {
			k.Fatal(err)
		}
		defer rows.Close()
		columns, err := rows.Columns()
		if err != nil {
			k.Fatal(err)
		}
		out[table] = nil
		for rows.Next() {
			values, into := make([]any, len(columns)), make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			if err := rows.Scan(into...); err != nil {
				k.Fatal(err)
			}
			out[table] = append(out[table], fmt.Sprintf("%#v", values))
		}
		if err := rows.Err(); err != nil {
			k.Fatal(err)
		}
	}
	return out
}

// stored returns the hash of every file in the storage of a folder.
func stored(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	root := filepath.Join(dir, storageName)
	if err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := os.ReadFile(path)
		sum := sha256.Sum256(body)
		key, _ := filepath.Rel(root, path)
		out[key] = hex.EncodeToString(sum[:])
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// whole checks that a database is sound and has all of its files, and no other ones.
func (k *kit) whole(dir string, database *db.DB) {
	k.Helper()
	if got := k.text(database, `SELECT group_concat(integrity_check) FROM pragma_integrity_check`); got != "ok" {
		k.Errorf("the database: %s", got)
	}
	if got := k.text(database, `SELECT count(*) FROM pragma_foreign_key_check`); got != "0" {
		k.Errorf("%s rows point to nothing", got)
	}
	rows, err := inFolder(k.Context(), database)
	if err != nil {
		k.Fatal(err)
	}
	want := map[string]string{}
	for _, f := range rows {
		want[f.key] = f.sha256
	}
	if got := stored(k.T, dir); !maps.Equal(got, want) {
		k.Errorf("%d files, want %d as the database says", len(got), len(want))
	}
}

func TestEveryRowAndFile(t *testing.T) {
	k := newKit(t)
	for n := range 5 {
		id, err := k.add(t.Context(), n)
		if err != nil {
			t.Fatal(err)
		}
		if n == 3 {
			// Its copies are still there, but nobody needs them any more.
			if err := k.audits.RemoveFile(t.Context(), k.who, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	file := filepath.Join(t.TempDir(), "a backup.zip")
	made, err := Make(t.Context(), k.dir, file)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("others can read the backup: %v, %v", info.Mode(), err)
	}
	dir, database, has := k.restored(file)
	if made.Files != has.Files || has.Files < 5 || len(made.Lost)+len(has.Lost)+len(made.Outside)+len(has.Outside) > 0 {
		t.Errorf("made %+v, restored %+v", made, has)
	}
	k.whole(dir, database)
	want, got := k.rows(k.db), k.rows(database)
	if len(want) < 40 || len(got) != len(want) {
		t.Errorf("%d tables, want %d", len(got), len(want))
	}
	for table, rows := range want {
		if !slices.Equal(got[table], rows) {
			t.Errorf("%s: %d rows are not the %d that were there", table, len(got[table]), len(rows))
		}
	}
	files := stored(t, k.dir)
	for key, hash := range stored(t, dir) {
		if files[key] != hash {
			t.Errorf("%s is another file", key)
		}
	}
	if left := names(t, k.dir); slices.ContainsFunc(left, func(name string) bool { return strings.HasPrefix(name, "backup-") }) {
		t.Errorf("left behind: %v", left)
	}
	// It can go straight on in the new folder.
	if applied, err := database.Migrate(t.Context()); err != nil || applied != 0 {
		t.Errorf("migrate: %d, %v", applied, err)
	}
}

// The app adds files and takes others away all the time.
func TestWhileTheAppWrites(t *testing.T) {
	k := newKit(t)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	begun := make(chan struct{})
	go func() {
		var kept []string
		for n := 1; ctx.Err() == nil; n++ {
			id, err := k.add(t.Context(), n)
			if err != nil {
				ended <- err
				return
			}
			// Every other one goes at once, and the rest a little later.
			kept = append(kept, id)
			if n%2 == 0 || len(kept) > 6 {
				at := 0
				if n%2 == 0 {
					at = len(kept) - 1
				}
				if err := k.drop(t.Context(), kept[at]); err != nil {
					ended <- err
					return
				}
				kept = slices.Delete(kept, at, at+1)
			}
			if n == 20 {
				close(begun)
			}
		}
		ended <- nil
	}()
	select {
	case <-begun:
	case err := <-ended:
		t.Fatal(err)
	}
	const added = `SELECT count(*) FROM files WHERE name LIKE 'list %'`
	var backups []string
	var least []string
	for n := range 5 {
		file := filepath.Join(t.TempDir(), fmt.Sprintf("%d.zip", n))
		least = append(least, k.text(k.db, `SELECT printf('%06d', (`+added+`))`))
		if _, err := Make(t.Context(), k.dir, file); err != nil {
			t.Fatal(err)
		}
		backups = append(backups, file)
	}
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	live := k.rows(k.db)
	for n, file := range backups {
		dir, database, has := k.restored(file)
		k.whole(dir, database)
		if len(has.Lost) > 0 {
			t.Errorf("backup %d lost %v", n, has.Lost)
		}
		// What was written before it began is in it, and nothing after a gap.
		if got := k.text(database, `SELECT printf('%06d', (`+added+`))`); got < least[n] {
			t.Errorf("backup %d has %s files, and there were %s before it", n, got, least[n])
		}
		if got := k.text(database, `SELECT max(name) = printf('list %04d.csv', count(*)) FROM files WHERE name LIKE 'list %'`); got != "1" {
			t.Errorf("backup %d has a gap", n)
		}
		rows := k.rows(database)
		for table := range live {
			if table != "files" && table != "file_copies" && table != "jobs" && table != "audits" && !slices.Equal(rows[table], live[table]) {
				t.Errorf("backup %d: %s has other rows", n, table)
			}
		}
	}
}

// A file that goes away between the copy of the database and its own copy asks for another round. One that is just not
// there does not.
func TestFilesThatGoAway(t *testing.T) {
	k := newKit(t)
	first, err := k.add(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := k.add(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	b := maker{live: k.db, folder: filepath.Join(k.dir, storageName), copied: filepath.Join(t.TempDir(), "copy"), zip: zip.NewWriter(&bytes.Buffer{}), has: map[string]bool{}}
	if err := b.copyDatabase(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := k.drop(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if lost, again, err := b.addRest(t.Context()); err != nil || !again || len(lost) > 0 {
		t.Errorf("one was deleted: %v, %v, %v", lost, again, err)
	}
	key := k.text(k.db, `SELECT key FROM file_copies WHERE file_id = '`+second+`'`)
	delete(b.has, key)
	if err := os.Remove(filepath.Join(k.dir, storageName, key)); err != nil {
		t.Fatal(err)
	}
	if err := b.copyDatabase(t.Context()); err != nil {
		t.Fatal(err)
	}
	if lost, again, err := b.addRest(t.Context()); err != nil || again || !slices.Equal(lost, []string{key}) {
		t.Errorf("one is not there: %v, %v, %v", lost, again, err)
	}
}

func TestWhatIsNotInIt(t *testing.T) {
	k := newKit(t)
	var ids, keys []string
	for n := range 4 {
		id, err := k.add(t.Context(), n)
		if err != nil {
			t.Fatal(err)
		}
		ids, keys = append(ids, id), append(keys, k.text(k.db, `SELECT key FROM file_copies WHERE file_id = '`+id+`'`))
	}
	if err := os.Remove(filepath.Join(k.dir, storageName, keys[0])); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(k.dir, storageName, keys[1]), []byte("something else"), 0o600); err != nil {
		t.Fatal(err)
	}
	bucket := testkit.NewID()
	for _, query := range []string{
		`INSERT INTO storages (id, company_id, provider, name, created_at) VALUES ('` + bucket + `', '` + k.who.CompanyID + `', 'other', 'Own bucket', '')`,
		`UPDATE file_copies SET storage_id = '` + bucket + `' WHERE file_id = '` + ids[2] + `'`,
	} {
		if _, err := k.db.Write.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(t.TempDir(), "backup.zip")
	made, err := Make(t.Context(), k.dir, file)
	if err != nil {
		t.Fatal(err)
	}
	_, _, has := k.restored(file)
	lost := slices.Sorted(slices.Values(keys[:2]))
	for step, c := range map[string]Contents{"made": made, "restored": has} {
		if !slices.Equal(c.Lost, lost) || !slices.Equal(c.Outside, []Outside{{"Own bucket", 1}}) {
			t.Errorf("%s: %+v", step, c)
		}
	}
	archive, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	list, err := fs.ReadFile(archive, outsideName)
	if want := "Own bucket\t" + keys[2] + "\tlist 0002.csv\n"; err != nil || string(list) != want {
		t.Errorf("the list has %q, %v", list, err)
	}
}

// Nothing is written when a backup is refused, neither in a folder that is not there nor in one with something in it.
func TestRefused(t *testing.T) {
	k := newKit(t)
	if _, err := k.add(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	place := t.TempDir()
	file := filepath.Join(place, "backup.zip")
	if _, err := Make(t.Context(), k.dir, file); err != nil {
		t.Fatal(err)
	}
	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	refused := func(step string, body []byte, want string) {
		t.Helper()
		bad, dir := filepath.Join(place, "bad.zip"), filepath.Join(place, "data")
		if err := os.WriteFile(bad, body, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(t.Context(), bad, dir); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%s: %v", step, err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: the folder was made", step)
		}
	}
	const damaged = "not a whole backup"
	refused("empty", nil, damaged)
	refused("another file", bytes.Repeat([]byte("text "), 1000), damaged)
	step := max(1, len(whole)/300)
	for at := 0; at < len(whole); at += step {
		changed := slices.Clone(whole)
		changed[at] ^= 1
		refused(fmt.Sprintf("byte %d changed", at), changed, damaged)
		refused(fmt.Sprintf("cut at %d", at), whole[:at], damaged)
	}
	refused("the last byte is gone", whole[:len(whole)-1], damaged)
	refused("one byte more", append(slices.Clone(whole), '0'), damaged)

	full := t.TempDir()
	if err := os.WriteFile(filepath.Join(full, "notes.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(t.Context(), file, full); err == nil || !strings.Contains(err.Error(), "is not empty: it has notes.txt") {
		t.Errorf("a folder with a file: %v", err)
	}
	if got := names(t, full); !slices.Equal(got, []string{"notes.txt"}) {
		t.Errorf("now it has %v", got)
	}
	before := k.rows(k.db)
	if _, err := Restore(t.Context(), file, k.dir); err == nil || !strings.Contains(err.Error(), "is not empty") {
		t.Errorf("a folder with data: %v", err)
	}
	if !maps.EqualFunc(before, k.rows(k.db), slices.Equal) {
		t.Error("the data is another one")
	}

	// An empty folder that is there is fine, and stays when the backup is refused.
	empty := t.TempDir()
	ended, end := context.WithCancel(t.Context())
	end()
	if _, err := Restore(ended, file, empty); err == nil || len(names(t, empty)) > 0 {
		t.Errorf("stopped by hand: %v, and the folder has %v", err, names(t, empty))
	}
	if _, err := Restore(t.Context(), file, empty); err != nil {
		t.Errorf("an empty folder: %v", err)
	}

	if _, err := k.db.Write.ExecContext(t.Context(), `INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, 1)`); err != nil {
		t.Fatal(err)
	}
	newer := filepath.Join(place, "newer.zip")
	if _, err := Make(t.Context(), k.dir, newer); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(newer)
	if err != nil {
		t.Fatal(err)
	}
	refused("of a newer version", body, "newer version of the app")
}

func TestNoBackup(t *testing.T) {
	k := newKit(t)
	place := t.TempDir()
	mine := filepath.Join(place, "mine.zip")
	if err := os.WriteFile(mine, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Make(t.Context(), k.dir, mine); err == nil || !strings.Contains(err.Error(), "already there") {
		t.Errorf("over a file: %v", err)
	}
	if body, err := os.ReadFile(mine); err != nil || string(body) != "mine" {
		t.Errorf("the file has %q, %v", body, err)
	}
	nowhere := filepath.Join(place, "nowhere")
	if _, err := Make(t.Context(), nowhere, filepath.Join(place, "b.zip")); err == nil || !strings.Contains(err.Error(), "there is no data in") {
		t.Errorf("without data: %v", err)
	}
	ended, end := context.WithCancel(t.Context())
	end()
	if _, err := Make(ended, k.dir, filepath.Join(place, "c.zip")); err == nil {
		t.Error("one that was stopped by hand was made")
	}
	if got := names(t, place); !slices.Equal(got, []string{"mine.zip"}) {
		t.Errorf("left behind: %v", got)
	}
}
