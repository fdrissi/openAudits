package storages_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/storage"
	"audit/internal/storages"
	"audit/internal/testkit"
)

const local = "local"

// kit is the sample company with an open audit, and a clock that only moves when a test moves it.
type kit struct {
	t                  *testing.T
	db                 *db.DB
	dir                string
	log                bytes.Buffer
	now                time.Time
	queue              *jobs.Queue
	audits             *audits.Service
	files              *files.Service
	storages           *storages.Service
	company, by, audit string
	questions          []string // each takes ten files
	other              testkit.Other
}

// silence is how long a test waits for a storage that says nothing. Every other test has the usual time, so that a busy
// computer does not look like a storage that is away.
const silence = 200 * time.Millisecond

func newKit(t *testing.T, wait ...time.Duration) *kit {
	t.Helper()
	k := &kit{t: t, now: testkit.Start, audit: testkit.NewID()}
	k.db, _, k.dir = testkit.SampleWithFiles(t)
	k.other = testkit.Elsewhere(t, k.db)
	log, clock := slog.New(slog.NewTextHandler(&k.log, nil)), func() time.Time { return k.now }
	k.queue = jobs.New(k.db, log, clock)
	k.files, k.storages = testkit.FilesIn(t, storages.Options{DB: k.db, Queue: k.queue, Dir: k.dir, Log: log, Now: clock, Wait: append(wait, 0)[0]})
	k.queue.Handle(audits.DropJob, k.files.Drop)
	k.audits = audits.New(k.db, log, clock)
	var site, version string
	for query, into := range map[string]*string{
		`SELECT id FROM companies WHERE name = 'Northside'`:                    &k.company,
		`SELECT id FROM users WHERE is_owner = 1`:                              &k.by,
		`SELECT id FROM sites WHERE code = 'HS'`:                               &site,
		`SELECT current_version_id FROM checklists WHERE name = 'Food safety'`: &version,
	} {
		k.scan(into, query)
	}
	var questions string
	k.scan(&questions, `SELECT group_concat(q.value ->> '$.id') FROM checklist_versions v, json_each(v.content, '$.sections') s, json_each(s.value, '$.groups') g, json_each(g.value, '$.questions') q WHERE v.id = ?`, version)
	k.questions = strings.Split(questions, ",")
	if _, err := k.audits.Save(t.Context(), k.me(), k.audit, model.AuditDetails{
		ChecklistVersionID: version, SiteID: site, AuditorID: k.by, Date: "2027-01-11", StartedAt: db.Time(k.now), Rev: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return k
}

func (k *kit) scan(into any, query string, args ...any) {
	k.t.Helper()
	if err := k.db.Read.QueryRowContext(k.t.Context(), query, args...).Scan(into); err != nil {
		k.t.Fatalf("%s: %v", query, err)
	}
}

func (k *kit) exec(query string, args ...any) {
	k.t.Helper()
	if _, err := k.db.Write.ExecContext(k.t.Context(), query, args...); err != nil {
		k.t.Fatalf("%s: %v", query, err)
	}
}

func (k *kit) count(query string, args ...any) (n int) {
	k.t.Helper()
	k.scan(&n, query, args...)
	return n
}

// work runs what is due after some time.
func (k *kit) work(after time.Duration) {
	k.t.Helper()
	k.now = k.now.Add(after)
	if err := k.queue.RunDue(k.t.Context()); err != nil {
		k.t.Fatal(err)
	}
}

// text is what the nth file of a test holds.
func text(n int) string { return fmt.Sprintf("the text of file %d", n) }

func hash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// me is the owner, as they ask for something.
func (k *kit) me() access.Person { return testkit.Who(k.t, k.db, k.by) }

// known tells the server about a file without its content, and send brings the content.
func (k *kit) known(n int) string {
	k.t.Helper()
	id := testkit.NewID()
	if _, err := k.audits.SaveFile(k.t.Context(), k.me(), id, model.FileDetails{
		AuditID: k.audit, QuestionID: k.questions[n/10], Kind: model.FileKindAttachment, Name: fmt.Sprintf("Bank Street %d.txt", n), Size: len(text(n)), SHA256: hash(text(n)), TakenAt: db.Time(k.now), Rev: 1,
	}); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *kit) send(id string, n int) error {
	_, err := k.files.Receive(k.t.Context(), k.me(), id, int64(len(text(n))), hash(text(n)), strings.NewReader(text(n)))
	return err
}

func (k *kit) add(n int) string {
	k.t.Helper()
	id := k.known(n)
	if err := k.send(id, n); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *kit) read(id string) (string, error) {
	content, err := k.files.Open(k.t.Context(), k.company, id, "full")
	if err != nil {
		return "", err
	}
	defer content.Close()
	data, err := io.ReadAll(content)
	return string(data), err
}

// opens checks that a file has its own content, and is in this storage.
func (k *kit) opens(id string, n int, in string) {
	k.t.Helper()
	if got, err := k.read(id); got != text(n) || err != nil {
		k.t.Errorf("file %d is %q, %v", n, got, err)
	}
	if at := k.at(id); at != in {
		k.t.Errorf("file %d is in %s, want %s", n, at, in)
	}
}

// at is the storage of a file, which its copies have to agree with.
func (k *kit) at(id string) string {
	k.t.Helper()
	var at string
	k.scan(&at, `SELECT group_concat(DISTINCT storage_id) FROM (SELECT storage_id FROM files WHERE id = ?1 UNION ALL SELECT storage_id FROM file_copies WHERE file_id = ?1)`, id)
	return at
}

func settings(at *testkit.S3Server) model.SaveStorage {
	return model.SaveStorage{
		Provider: model.StorageProviderMinIO, Name: "Our photos", KeyID: at.KeyID, Secret: at.Secret,
		StoragePlace: model.StoragePlace{Endpoint: at.URL, Region: at.Region, Bucket: at.Bucket, Folder: "audits", PathStyle: true},
	}
}

// bucket adds a bucket of its own, which is in use from then on.
func (k *kit) bucket() (*testkit.S3Server, string) {
	k.t.Helper()
	at, id := testkit.NewS3Server(k.t), testkit.NewID()
	if _, err := k.storages.Save(k.t.Context(), k.company, id, settings(at)); err != nil {
		k.t.Fatal(err)
	}
	return at, id
}

func (k *kit) list() model.Storages {
	k.t.Helper()
	list, err := k.storages.List(k.t.Context(), k.company)
	if err != nil {
		k.t.Fatal(err)
	}
	return list
}

func (k *kit) one(id string) model.Storage {
	k.t.Helper()
	list := k.list().Storages
	i := slices.IndexFunc(list, func(s model.Storage) bool { return s.ID == id })
	if i < 0 {
		k.t.Fatalf("%s is not in the list", id)
	}
	return list[i]
}

// refused checks that a person is told about one field, in words that hold no secret.
func refused(t *testing.T, step string, err error, field string) {
	t.Helper()
	var refusal *audits.Refusal
	if !errors.As(err, &refusal) || refusal.Fields[field] == "" {
		t.Errorf("%s: %v, want a refusal of %s", step, err, field)
		return
	}
	if said := fmt.Sprint(refusal.First, refusal.Fields); strings.Contains(said, testkit.S3Secret) || strings.Contains(said, "AWS4") {
		t.Errorf("%s says too much: %s", step, said)
	}
}

func TestANewStorage(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	before := k.add(1)
	if s := k.one(local); !s.Active || s.Files == 0 || s.Name != "This computer" {
		t.Errorf("at first %+v", s)
	}
	held := k.one(local).Files
	at, id := k.bucket()
	if keys := at.Keys(); len(keys) > 0 {
		t.Errorf("the test left %v", keys)
	}
	after := k.add(2)
	k.opens(before, 1, local)
	k.opens(after, 2, id)
	if s := k.one(id); !s.Active || s.Files != 1 || s.Bytes != int64(len(text(2))) || s.Secret != model.PasswordSaved || s.Name != "Our photos" || s.Folder != "audits" {
		t.Errorf("the new one %+v", s)
	}
	if s := k.one(local); s.Active || s.Files != held {
		t.Errorf("this computer %+v", s)
	}
	keys := at.Keys()
	if len(keys) != 1 || !strings.HasPrefix(keys[0], "audits/files/") || !strings.Contains(keys[0], after) || strings.Contains(keys[0], "Bank") {
		t.Errorf("keys %v", keys)
	}

	// The same request once more, as after a broken line.
	if _, err := k.storages.Save(t.Context(), k.company, id, settings(at)); err != nil {
		t.Errorf("a second time: %v", err)
	}
	if n := k.count(`SELECT count(*) FROM storages WHERE company_id = ?`, k.company); n != 1 {
		t.Errorf("%d storages", n)
	}
	// The other company has its own active one, and sees neither of these.
	if n := k.count(`SELECT count(*) FROM storages WHERE active = 1`); n != 2 {
		t.Errorf("%d are active, want one for each company", n)
	}

	var secret []byte
	k.scan(&secret, `SELECT secret FROM storages WHERE id = ?`, id)
	var row string
	k.scan(&row, `SELECT concat_ws(' ', id, name, provider, settings) FROM storages WHERE id = ?`, id)
	if len(secret) == 0 || bytes.Contains(secret, []byte(at.Secret)) || strings.Contains(row, at.Secret) || strings.Contains(k.log.String(), at.Secret) {
		t.Error("the secret key can be read")
	}
}

func TestOnlyWhatWorksIsSaved(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	at := testkit.NewS3Server(t)
	for step, c := range map[string]struct {
		change func(*model.SaveStorage)
		field  string
	}{
		"another key":    {func(s *model.SaveStorage) { s.KeyID = "TEST-OTHER" }, "secret"},
		"another secret": {func(s *model.SaveStorage) { s.Secret = "test-other" }, "secret"},
		"another bucket": {func(s *model.SaveStorage) { s.Bucket = "other-bucket" }, "bucket"},
		"another region": {func(s *model.SaveStorage) { s.Region = "us-east-1" }, "region"},
		"nobody there":   {func(s *model.SaveStorage) { s.Endpoint = "http://127.0.0.1:1" }, "endpoint"},
		"no encryption":  {func(s *model.SaveStorage) { s.Endpoint = "http://storage.example.com" }, "endpoint"},
		"no secret":      {func(s *model.SaveStorage) { s.Secret = "" }, "secret"},
		"this computer":  {func(s *model.SaveStorage) { s.Provider = model.StorageProviderLocal }, "provider"},
	} {
		in := settings(at)
		c.change(&in)
		refused(t, "test with "+step, k.storages.Test(t.Context(), k.company, testkit.NewID(), in), c.field)
		_, err := k.storages.Save(t.Context(), k.company, testkit.NewID(), in)
		refused(t, "save with "+step, err, c.field)
	}
	for provider, says := range map[model.StorageProvider]bool{model.StorageProviderBackblaze: true, model.StorageProviderMinIO: false} {
		in := settings(at)
		in.Provider, in.Secret = provider, "test-other"
		var refusal *audits.Refusal
		if err := k.storages.Test(t.Context(), k.company, testkit.NewID(), in); !errors.As(err, &refusal) ||
			strings.Contains(refusal.First, "master app key") != says || strings.Contains(refusal.Fields["secret"], "master app key") != says {
			t.Errorf("a wrong key of %s: %+v", provider, err)
		}
	}
	if err := k.storages.Test(t.Context(), k.company, testkit.NewID(), settings(at)); err != nil {
		t.Errorf("a test of the right values: %v", err)
	}
	if list := k.list().Storages; len(list) != 1 || !list[0].Active {
		t.Errorf("something was saved: %+v", list)
	}
	if strings.Contains(k.log.String(), at.Secret) || strings.Contains(k.log.String(), "AWS4") {
		t.Error("the log says too much")
	}
}

func TestChangeAStorage(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	at, id := k.bucket()
	photo := k.add(1)
	save := func(id string, change func(*model.SaveStorage)) error {
		in := settings(at)
		in.Secret = ""
		change(&in)
		_, err := k.storages.Save(t.Context(), k.company, id, in)
		return err
	}
	if err := save(id, func(s *model.SaveStorage) { s.Name = "Another name" }); err != nil || k.one(id).Name != "Another name" {
		t.Errorf("another name: %v, %+v", err, k.one(id))
	}
	for step, change := range map[string]func(*model.SaveStorage){
		"endpoint":   func(s *model.SaveStorage) { s.Endpoint = "http://127.0.0.1:2" },
		"region":     func(s *model.SaveStorage) { s.Region = "eu-west-1" },
		"bucket":     func(s *model.SaveStorage) { s.Bucket = "another" },
		"folder":     func(s *model.SaveStorage) { s.Folder = "" },
		"path style": func(s *model.SaveStorage) { s.PathStyle = false },
		"provider":   func(s *model.SaveStorage) { s.Provider = model.StorageProviderOther },
	} {
		refused(t, "another "+step, save(id, func(s *model.SaveStorage) { change(s); s.Secret = at.Secret }), "endpoint")
	}
	refused(t, "the same bucket once more", save(testkit.NewID(), func(s *model.SaveStorage) { s.Secret = at.Secret }), "bucket")

	// A new key. The saved secret is never used with it.
	at.Lock()
	at.KeyID, at.Secret = "TEST-NEW-KEY-NOT-REAL", "test-new-secret-that-is-not-real"
	at.Unlock()
	if _, err := k.read(photo); err == nil {
		t.Error("the old key still works")
	}
	refused(t, "a new key without its secret", save(id, func(*model.SaveStorage) {}), "secret")
	refused(t, "a new key with a wrong secret", save(id, func(s *model.SaveStorage) { s.Secret = "test-wrong" }), "secret")
	if err := save(id, func(s *model.SaveStorage) { s.Secret = at.Secret }); err != nil {
		t.Fatal(err)
	}
	k.opens(photo, 1, id)
	if s := k.one(id); s.KeyID != at.KeyID || !s.Active {
		t.Errorf("after the new key %+v", s)
	}
}

func TestUseAnother(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	first, firstID := k.bucket()
	_, secondID := k.bucket()
	active := func(want string) {
		t.Helper()
		for _, s := range k.list().Storages {
			if s.Active != (s.ID == want) {
				t.Errorf("%s is active: %v, want %s", s.ID, s.Active, want)
			}
		}
	}
	active(secondID)
	for _, id := range []string{local, local, firstID, firstID, secondID} {
		if _, err := k.storages.Use(t.Context(), k.company, id); err != nil {
			t.Fatal(err)
		}
		active(id)
	}
	first.Break(func(string, string) testkit.S3Fault { return testkit.S3Fault{Status: 403, Code: "AccessDenied"} })
	_, err := k.storages.Use(t.Context(), k.company, firstID)
	refused(t, "one that does not work", err, "keyId")
	active(secondID)
}

func TestRemoveAStorage(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	at, id := k.bucket()
	photo := k.add(1)
	remove := func() error {
		_, err := k.storages.Remove(t.Context(), k.company, id)
		return err
	}
	refused(t, "the one in use", remove(), "id")
	if _, err := k.storages.Use(t.Context(), k.company, local); err != nil {
		t.Fatal(err)
	}
	refused(t, "one with files", remove(), "id")
	_, err := k.storages.Remove(t.Context(), k.company, local)
	refused(t, "this computer", err, "id")

	if err := k.audits.RemoveFile(t.Context(), k.me(), photo); err != nil {
		t.Fatal(err)
	}
	refused(t, "one with a removed file that is still there", remove(), "id")
	k.work(0)
	if keys := at.Keys(); len(keys) > 0 {
		t.Errorf("still there: %v", keys)
	}
	for range 2 {
		if err := remove(); err != nil {
			t.Fatal(err)
		}
	}
	if n := k.count(`SELECT count(*) FROM storages WHERE id = ? AND secret IS NULL AND settings = '{}'`, id); n != 1 {
		t.Error("something of it is left")
	}
	if list := k.list().Storages; len(list) != 1 {
		t.Errorf("list %+v", list)
	}
	if _, err := k.storages.Use(t.Context(), k.company, id); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("use after it was removed: %v", err)
	}
	if _, err := k.storages.Save(t.Context(), k.company, id, settings(at)); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("save after it was removed: %v", err)
	}
	// The same bucket can come back as a new one.
	if _, err := k.storages.Save(t.Context(), k.company, testkit.NewID(), settings(at)); err != nil {
		t.Error(err)
	}
}

func TestStoragesOfAnotherCompany(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	ctx, at := t.Context(), testkit.NewS3Server(t)
	photo := k.add(1)
	for name, do := range map[string]func() error{
		"save":   func() error { _, err := k.storages.Save(ctx, k.company, k.other.Storage, settings(at)); return err },
		"test":   func() error { return k.storages.Test(ctx, k.company, k.other.Storage, settings(at)) },
		"use":    func() error { _, err := k.storages.Use(ctx, k.company, k.other.Storage); return err },
		"remove": func() error { _, err := k.storages.Remove(ctx, k.company, k.other.Storage); return err },
		"move":   func() error { _, err := k.storages.StartMove(ctx, k.company, k.other.Storage); return err },
		"local":  func() error { return k.storages.Test(ctx, k.company, local, settings(at)) },
	} {
		if err := do(); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	at.Lock()
	if len(at.Requests) > 0 {
		t.Errorf("asked %v", at.Requests)
	}
	at.Unlock()
	if len(k.list().Storages) != 1 {
		t.Errorf("list %+v", k.list().Storages)
	}
	// Even a row that points there by mistake opens nothing.
	k.exec(`UPDATE file_copies SET storage_id = ? WHERE file_id = ?`, k.other.Storage, photo)
	if _, err := k.read(photo); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a file in the storage of another company: %v", err)
	}
}

// The photo stays on the phone, which tries again. It never goes somewhere else without being told.
func TestTheActiveStorageDoesNotWork(t *testing.T) {
	t.Parallel()
	k := newKit(t, silence)
	at, id := k.bucket()
	for name, fault := range map[string]testkit.S3Fault{
		"no answer": {Silent: true}, "a fault": {Status: 500, Code: "InternalError"}, "a key without rights": {Status: 403, Code: "AccessDenied"},
	} {
		at.Break(func(string, string) testkit.S3Fault { return fault })
		photo := k.known(1)
		var problem *storage.Problem
		if err := k.send(photo, 1); !errors.As(err, &problem) {
			t.Errorf("%s: %v", name, err)
		}
		if n := k.count(`SELECT count(*) FROM file_copies WHERE file_id = ?`, photo); n != 0 {
			t.Errorf("%s: %d copies", name, n)
		}
		at.Break(nil)
		if err := k.send(photo, 1); err != nil {
			t.Fatal(err)
		}
		k.opens(photo, 1, id)
	}
	// Copies that may have arrived are deleted, and the ones in use are not.
	k.work(time.Hour)
	if n := len(at.Keys()); n != 3 {
		t.Errorf("%d files in the bucket", n)
	}
	if n := k.count(`SELECT count(*) FROM jobs WHERE kind = 'drop-copies' AND done_at IS NULL`); n != 0 {
		t.Errorf("%d jobs are left", n)
	}
}

// The phone gives up on a slow storage when the server has everything. The photo gets in all the same.
func TestThePhoneGivesUp(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	at, id := k.bucket()
	photo := k.known(1)
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	onPut(at, 1, leave)
	k.files.Receive(ctx, k.me(), photo, int64(len(text(1))), hash(text(1)), strings.NewReader(text(1)))
	if ctx.Err() == nil {
		t.Fatal("nobody left")
	}
	k.opens(photo, 1, id)
	k.nothingLeft("after that", at, id)
}

// What a bucket sends is checked before anybody sees it.
func TestHalfAFileIsNoFile(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	at, _ := k.bucket()
	photo := k.add(1)
	for name, c := range map[string]struct {
		fault testkit.S3Fault
		kind  storage.Kind
	}{
		"cut": {testkit.S3Fault{Cut: true}, storage.Cut}, "another": {testkit.S3Fault{Other: []byte(text(2))}, storage.Changed}, "shorter": {testkit.S3Fault{Other: []byte("the")}, storage.Changed},
		"longer": {testkit.S3Fault{Other: []byte(text(1) + "0")}, storage.Changed},
	} {
		at.Break(func(string, string) testkit.S3Fault { return c.fault })
		var problem *storage.Problem
		if got, err := k.read(photo); got != "" || !errors.As(err, &problem) || problem.Kind != c.kind {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	left, err := os.ReadDir(filepath.Join(k.dir, "fetched"))
	if err != nil || len(left) > 0 {
		t.Errorf("left %v, %v", left, err)
	}
}

// A storage that stands still takes 8 places at most, and gives them back.
func TestSlowReadsWaitForEachOther(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	at, _ := k.bucket()
	photo := k.add(1)
	most, now := 0, 0
	at.Break(func(method, _ string) testkit.S3Fault {
		at.Lock()
		now++
		most = max(most, now)
		at.Unlock()
		time.Sleep(20 * time.Millisecond)
		at.Lock()
		now--
		at.Unlock()
		return testkit.S3Fault{}
	})
	done := make(chan error)
	for range 30 {
		go func() { _, err := k.read(photo); done <- err }()
	}
	for range 30 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if most > 8 || most < 2 {
		t.Errorf("%d at once", most)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := k.files.Open(ctx, k.company, photo, "full"); !errors.Is(err, context.Canceled) {
		t.Errorf("for a person who left: %v", err)
	}
}

// Another APP_SECRET cannot read the saved keys. The page says so, and a key typed again works.
func TestAnotherAppSecret(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	at, id := k.bucket()
	photo := k.add(1)
	k.exec(`UPDATE storages SET secret = x'00112233' WHERE id = ?`, id)
	if s := k.one(id); s.Secret != model.PasswordLost {
		t.Errorf("%+v", s)
	}
	var problem *storage.Problem
	if _, err := k.read(photo); !errors.As(err, &problem) || problem.Kind != storage.Lost {
		t.Errorf("read: %v", err)
	}
	_, err := k.storages.Use(t.Context(), k.company, id)
	refused(t, "use", err, "secret")
	in := settings(at)
	in.Secret = ""
	_, err = k.storages.Save(t.Context(), k.company, id, in)
	refused(t, "save without a secret", err, "secret")
	if _, err := k.storages.Save(t.Context(), k.company, id, settings(at)); err != nil {
		t.Fatal(err)
	}
	k.opens(photo, 1, id)
}

// The person is done with a photo at once, also when its storage does not answer.
func TestRemoveAPhotoWhileItsStorageIsAway(t *testing.T) {
	t.Parallel()
	k := newKit(t, silence)
	at, id := k.bucket()
	photo, kept := k.add(1), k.add(2)
	at.Break(func(string, string) testkit.S3Fault { return testkit.S3Fault{Silent: true} })
	if err := k.audits.RemoveFile(t.Context(), k.me(), photo); err != nil {
		t.Fatal(err)
	}
	if _, err := k.read(photo); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("it still opens: %v", err)
	}
	if n := k.one(id).Files; n != 1 {
		t.Errorf("%d files are shown", n)
	}
	k.work(0)
	at.Break(nil)
	if n := len(at.Keys()); n != 2 {
		t.Errorf("%d files in the bucket", n)
	}
	k.work(time.Hour)
	if n := len(at.Keys()); n != 1 || k.count(`SELECT count(*) FROM file_copies WHERE file_id = ?`, photo) != 0 {
		t.Errorf("%d files in the bucket after the next try", n)
	}
	k.opens(kept, 2, id)
}
