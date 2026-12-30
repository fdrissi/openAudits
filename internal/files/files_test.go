package files_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/jpeg"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/files"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/testkit"
)

type kit struct {
	t                            *testing.T
	db                           *db.DB
	audits                       *audits.Service
	files                        *files.Service
	dir                          string
	company, by, audit, question string
	other                        testkit.Other
	before                       int // how many files the sample has in the storage
}

func newKit(t *testing.T) *kit {
	t.Helper()
	k := &kit{t: t, audit: testkit.NewID()}
	k.db, k.files, k.dir = testkit.SampleWithFiles(t)
	k.other = testkit.Elsewhere(t, k.db)
	k.audits = audits.New(k.db, slog.New(slog.DiscardHandler), func() time.Time { return testkit.Start })
	var site, version string
	for query, into := range map[string]*string{
		`SELECT id FROM companies WHERE name = 'Northside'`:                    &k.company,
		`SELECT id FROM users WHERE is_owner = 1`:                              &k.by,
		`SELECT id FROM sites WHERE code = 'HS'`:                               &site,
		`SELECT current_version_id FROM checklists WHERE name = 'Food safety'`: &version,
		`SELECT content ->> '$.sections[0].groups[0].questions[0].id' FROM checklist_versions v JOIN checklists c ON c.current_version_id = v.id WHERE c.name = 'Food safety'`: &k.question,
	} {
		if err := k.db.Read.QueryRowContext(t.Context(), query).Scan(into); err != nil {
			t.Fatal(err)
		}
	}
	details := model.AuditDetails{ChecklistVersionID: version, SiteID: site, AuditorID: k.by, Date: "2027-01-11", StartedAt: db.Time(testkit.Start), Rev: 1}
	if _, err := k.audits.Save(t.Context(), k.me(), k.audit, details); err != nil {
		t.Fatal(err)
	}
	k.before = k.stored()
	return k
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// me is the owner, as they ask for something.
func (k *kit) me() access.Person { return testkit.Who(k.t, k.db, k.by) }

// known tells the server about a file and returns its id.
func (k *kit) known(kind model.FileKind, name string, data []byte) string {
	k.t.Helper()
	id := testkit.NewID()
	if _, err := k.audits.SaveFile(k.t.Context(), k.me(), id, model.FileDetails{
		AuditID: k.audit, QuestionID: k.question, Kind: kind, Name: name, Size: len(data), SHA256: hash(data), TakenAt: db.Time(testkit.Start), Rev: 1,
	}); err != nil {
		k.t.Fatal(err)
	}
	return id
}

func (k *kit) receive(id string, data []byte) (model.AuditFile, error) {
	return k.files.Receive(k.t.Context(), k.me(), id, int64(len(data)), hash(data), bytes.NewReader(data))
}

func (k *kit) count(folder string) int {
	k.t.Helper()
	n := 0
	if err := filepath.WalkDir(filepath.Join(k.dir, folder), func(_ string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			n++
		}
		return err
	}); err != nil {
		k.t.Fatal(err)
	}
	return n
}

func (k *kit) stored() int { return k.count("storage") }

// clean checks that nothing is left behind: no file half received, and only the copies that should be there.
func (k *kit) clean(step string, copies int) {
	k.t.Helper()
	if n := k.count("incoming"); n != 0 {
		k.t.Errorf("%s: %d files are left half received", step, n)
	}
	if n := k.stored() - k.before; n != copies {
		k.t.Errorf("%s: %d copies are stored, want %d", step, n, copies)
	}
}

func (k *kit) read(id, copy string) (files.Content, []byte) {
	k.t.Helper()
	content, err := k.files.Open(k.t.Context(), k.company, id, copy)
	if err != nil {
		k.t.Fatal(err)
	}
	defer content.Close()
	data, err := io.ReadAll(content)
	if err != nil || int64(len(data)) != content.Size {
		k.t.Fatalf("%d bytes of %d, %v", len(data), content.Size, err)
	}
	return content, data
}

func TestPhoto(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	// Held on its side, with the place where it was taken.
	data := testkit.WithExif(testkit.JPEG(t, 2400, 1200), 6)
	id := k.known(model.FileKindPhoto, "../../evil.jpg"[6:], data)
	for range 2 { // sent twice
		got, err := k.receive(id, data)
		if err != nil || got.Width != 1200 || got.Height != 2400 || got.Type != "image/jpeg" || got.SHA256 != hash(data) {
			t.Fatalf("got %+v, %v, want it upright", got, err)
		}
	}
	k.clean("sent twice", 3)
	for copy, height := range map[string]int{"full": 2400, "report": 1600, "thumb": 320} {
		content, out := k.read(id, copy)
		config, err := jpeg.DecodeConfig(bytes.NewReader(out))
		if err != nil || config.Height != height || content.Type != "image/jpeg" {
			t.Errorf("%s: %+v, %v, want a height of %d", copy, config, err, height)
		}
		if bytes.Contains(out, []byte("Exif")) {
			t.Errorf("%s still says where it was taken", copy)
		}
	}
	for _, wrong := range []string{"", "original", "../full"} {
		if _, err := k.files.Open(t.Context(), k.company, id, wrong); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("copy %q: %v", wrong, err)
		}
	}
	if _, err := k.files.OpenFor(t.Context(), k.company, testkit.NewID(), id, "full"); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a photo came with another audit: %v", err)
	}
	var key string
	if err := k.db.Read.QueryRowContext(t.Context(), `SELECT key FROM file_copies WHERE file_id = ? AND copy = 'full'`, id).Scan(&key); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(key, "evil") || !strings.Contains(key, id) {
		t.Errorf("key %q", key)
	}
}

func office(t *testing.T, names ...string) []byte {
	t.Helper()
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	for _, name := range names {
		if _, err := w.Create(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestDocuments(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	const word, excel = "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	docx := office(t, "[Content_Types].xml", "word/document.xml")
	for _, c := range []struct {
		name string
		data []byte
		want string // empty when it is refused
	}{
		{"a.pdf", []byte("%PDF-1.7\n"), "application/pdf"},
		{"a.docx", docx, word},
		{"a.xlsx", office(t, "[Content_Types].xml", "xl/workbook.xml"), excel},
		{"a.csv", []byte("a;b\n1;2\n"), "text/csv; charset=utf-8"},
		{"a.txt", []byte("Kühl"), "text/plain; charset=utf-8"},
		{"a.pdf", []byte("only a name"), ""},
		{"a.docx", office(t, "word/document.xml", "word/vbaProject.bin"), ""},
		{"a.docx", office(t, "readme.txt"), ""},
		{"a.txt", []byte("MZ\x00\x01"), ""},
		{"a.html", []byte("<script>alert(1)</script>"), ""},
		{"a.svg", []byte("<svg/>"), ""},
		{"a.exe", []byte("MZ\x00\x01"), ""},
	} {
		before := k.stored() - k.before
		id := k.known(model.FileKindAttachment, c.name, c.data)
		got, err := k.receive(id, c.data)
		if c.want == "" {
			var refusal *audits.Refusal
			if !errors.As(err, &refusal) || refusal.Fields["content"] == "" {
				t.Errorf("%s of %d bytes: %+v, %v, want it refused", c.name, len(c.data), got, err)
			}
			k.clean(c.name, before)
		} else if err != nil || got.Type != c.want {
			t.Errorf("%s: %q, %v, want %q", c.name, got.Type, err, c.want)
		} else if content, data := k.read(id, "full"); !bytes.Equal(data, c.data) || content.Name != c.name {
			t.Errorf("%s came back as something else", c.name)
		}
		if err := k.audits.RemoveFile(t.Context(), k.me(), id); err != nil {
			t.Fatal(err)
		}
	}
}

// breaks is a line that ends half way.
type breaks struct{ io.Reader }

func (b breaks) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err == io.EOF {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

func TestRefusedContent(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	data := testkit.JPEG(t, 64, 64)
	id := k.known(model.FileKindPhoto, "a.jpg", data)
	for name, c := range map[string]struct {
		length int64
		hash   string
		body   io.Reader
	}{
		"another hash in the header": {int64(len(data)), hash(nil), bytes.NewReader(data)},
		"another length":             {int64(len(data)) + 1, hash(data), bytes.NewReader(data)},
		"other bytes":                {int64(len(data)), hash(data), bytes.NewReader(make([]byte, len(data)))},
		"too short":                  {-1, hash(data), bytes.NewReader(data[:20])},
		"too long":                   {-1, hash(data), io.MultiReader(bytes.NewReader(data), strings.NewReader("more"))},
		"a line that breaks":         {int64(len(data)), hash(data), breaks{bytes.NewReader(data[:20])}},
	} {
		if _, err := k.files.Receive(t.Context(), k.me(), id, c.length, c.hash, c.body); !errors.Is(err, files.ErrMismatch) {
			t.Errorf("%s: %v, want it to be sent again", name, err)
		}
		k.clean(name, 0)
	}
	text := []byte("a text file with the name of a photo")
	renamed := k.known(model.FileKindPhoto, "b.jpg", text)
	var refusal *audits.Refusal
	if _, err := k.receive(renamed, text); !errors.As(err, &refusal) || !strings.Contains(refusal.First, "not a photo") {
		t.Errorf("a renamed text file: %v", err)
	}
	k.clean("a renamed text file", 0)
	// The one that failed before still arrives.
	if _, err := k.receive(id, data); err != nil {
		t.Error(err)
	}
	k.clean("after all", 3)
	for name, unknown := range map[string]string{"nobody's": testkit.NewID(), "of another company": k.other.File, "not an id": "x"} {
		if _, err := k.receive(unknown, data); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := k.files.Open(t.Context(), k.company, unknown, "full"); !errors.Is(err, audits.ErrNotFound) {
			t.Errorf("open %s: %v", name, err)
		}
	}
}

// takeAway removes the audit while the bytes are still coming in.
type takeAway struct {
	io.Reader
	do func()
}

func (r *takeAway) Read(p []byte) (int, error) {
	if r.do != nil {
		r.do()
		r.do = nil
	}
	return r.Reader.Read(p)
}

func TestLateForARemovedAudit(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	data := testkit.JPEG(t, 64, 64)
	first, second := k.known(model.FileKindPhoto, "a.jpg", data), k.known(model.FileKindPhoto, "b.jpg", data)
	if _, err := k.receive(first, data); err != nil {
		t.Fatal(err)
	}
	k.clean("before", 3)
	body := &takeAway{Reader: bytes.NewReader(data), do: func() {
		if err := k.audits.Delete(t.Context(), k.me(), k.audit); err != nil {
			t.Error(err)
		}
	}}
	if _, err := k.files.Receive(t.Context(), k.me(), second, int64(len(data)), hash(data), body); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("while it was removed: %v", err)
	}
	k.clean("while it was removed", 3) // the first one waits for the job
	if _, err := k.receive(first, data); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("after it was removed: %v", err)
	}
	if _, err := k.files.Open(t.Context(), k.company, first, "full"); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a photo of a removed audit opens: %v", err)
	}

	queue := jobs.New(k.db, slog.New(slog.DiscardHandler), func() time.Time { return testkit.Start.Add(time.Minute) })
	queue.Handle(audits.DropJob, k.files.Drop)
	if err := queue.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	k.clean("after the job", 0)
	// The same job once more, as after a crash, and one for files that are still in use.
	for _, id := range []string{first, k.other.File} {
		if err := k.files.Drop(t.Context(), []byte(`{"companyId":"`+k.company+`","fileIds":["`+id+`"]}`)); err != nil {
			t.Error(err)
		}
	}
	k.clean("after the job ran twice", 0)
}

func TestTheSameFileAtTheSameTime(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	data := testkit.JPEG(t, 64, 64)
	id := k.known(model.FileKindPhoto, "a.jpg", data)
	body := &takeAway{Reader: bytes.NewReader(data), do: func() {
		if _, err := k.receive(id, data); !errors.Is(err, files.ErrBusy) {
			t.Errorf("a second try next to the first: %v", err)
		}
	}}
	if _, err := k.files.Receive(t.Context(), k.me(), id, int64(len(data)), hash(data), body); err != nil {
		t.Error(err)
	}
	k.clean("two at once", 3)
}

func TestStopWhileItArrives(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	data := testkit.JPEG(t, 64, 64)
	id := k.known(model.FileKindPhoto, "a.jpg", data)
	ctx, stop := context.WithCancel(t.Context())
	if _, err := k.files.Receive(ctx, k.me(), id, int64(len(data)), hash(data), &takeAway{Reader: bytes.NewReader(data), do: stop}); err == nil {
		t.Error("a request that ended was taken in")
	}
	k.clean("a request that ended", 0)
}

func TestStartClearsWhatWasHalfReceived(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	left := filepath.Join(dir, "incoming", "left")
	if err := errors.Join(os.MkdirAll(filepath.Dir(left), 0o700), os.WriteFile(left, []byte("half"), 0o600)); err != nil {
		t.Fatal(err)
	}
	testkit.Files(t, testkit.Database(t), dir)
	if _, err := os.Stat(left); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file of an earlier run is still there: %v", err)
	}
}
