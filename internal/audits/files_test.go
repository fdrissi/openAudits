package audits_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

var someHash = strings.Repeat("ab", 32)

func photo(audit, question string, rev int) model.FileDetails {
	return model.FileDetails{
		AuditID: audit, QuestionID: question, Kind: model.FileKindPhoto, Name: "IMG_1.jpg", Size: 1000, SHA256: someHash, Width: 40, Height: 30,
		Marks: []model.Mark{}, TakenAt: db.Time(testkit.Start), Rev: rev,
	}
}

func (k *kit) file(id string, d model.FileDetails) {
	k.t.Helper()
	k.fileOf(k.me(), id, d)
}

func (k *kit) fileOf(who access.Person, id string, d model.FileDetails) {
	k.t.Helper()
	if _, err := k.audits.SaveFile(k.t.Context(), who, id, d); err != nil {
		k.t.Fatal(err)
	}
}

// arrive stands in for the bytes of a file.
func (k *kit) arrive(id string) {
	k.t.Helper()
	if _, err := k.db.Write.ExecContext(k.t.Context(), `UPDATE files SET stored_at = created_at, storage_id = 'local', type = 'image/jpeg' WHERE id = ?`, id); err != nil {
		k.t.Fatal(err)
	}
}

func TestSaveFileTwiceAndOutOfOrder(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	audit, id := k.start(), testkit.NewID()
	first, second := photo(audit, "plain", 1), photo(audit, "plain", 2)
	second.Marks = []model.Mark{{Kind: model.MarkKindPen, Colour: model.MarkColourRed, Points: [][]float64{{1, 2}, {3.5, 4}}}}
	for _, step := range []struct{ send, want model.FileDetails }{{first, first}, {first, first}, {second, second}, {first, second}} {
		if got, err := k.audits.SaveFile(t.Context(), k.me(), id, step.send); err != nil || !reflect.DeepEqual(got, step.want) {
			t.Errorf("got %+v, %v, want %+v", got, err, step.want)
		}
	}
	moved := second
	moved.QuestionID, moved.Rev = "comment", 3
	if _, err := k.audits.SaveFile(t.Context(), k.me(), id, moved); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a file moved to another question: %v", err)
	}
	// Once the bytes are there only what is drawn can change.
	k.arrive(id)
	drawn := photo(audit, "plain", 3)
	drawn.Width, drawn.Height = 1, 1
	if got, err := k.audits.SaveFile(t.Context(), k.me(), id, drawn); err != nil || got.Rev != 3 || len(got.Marks) != 0 || got.Width != 40 {
		t.Errorf("after the bytes: %+v, %v", got, err)
	}
	drawn.SHA256, drawn.Rev = strings.Repeat("cd", 32), 4
	if _, err := k.audits.SaveFile(t.Context(), k.me(), id, drawn); fields(t, err).Fields["sha256"] == "" {
		t.Error("other bytes were promised for a file that is there")
	}
}

func TestFileDetails(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	audit := k.start()
	mark := func(kind model.MarkKind, colour model.MarkColour, text string, points ...[]float64) func(*model.FileDetails) {
		return func(d *model.FileDetails) {
			d.Marks = []model.Mark{{Kind: kind, Colour: colour, Text: text, Points: points}}
		}
	}
	a, b := []float64{1, 2}, []float64{3, 4}
	for name, c := range map[string]struct {
		change func(*model.FileDetails)
		field  string
	}{
		"no such question":     {func(d *model.FileDetails) { d.QuestionID = "off" }, "questionId"},
		"an example picture":   {func(d *model.FileDetails) { d.Kind = "picture" }, "kind"},
		"no name":              {func(d *model.FileDetails) { d.Name = " " }, "name"},
		"a path":               {func(d *model.FileDetails) { d.Name = "../photo.jpg" }, "name"},
		"empty":                {func(d *model.FileDetails) { d.Size = 0 }, "size"},
		"a large photo":        {func(d *model.FileDetails) { d.Size = 25<<20 + 1 }, "size"},
		"a large attachment":   {func(d *model.FileDetails) { d.Kind, d.Size = model.FileKindAttachment, 20<<20+1 }, "size"},
		"no hash":              {func(d *model.FileDetails) { d.SHA256 = "" }, "sha256"},
		"a hash in capitals":   {func(d *model.FileDetails) { d.SHA256 = strings.Repeat("AB", 32) }, "sha256"},
		"a width below 0":      {func(d *model.FileDetails) { d.Width = -1 }, "width"},
		"no time":              {func(d *model.FileDetails) { d.TakenAt = "" }, "takenAt"},
		"no number":            {func(d *model.FileDetails) { d.Rev = 0 }, "rev"},
		"an unknown shape":     {mark("circle", model.MarkColourRed, "", a, b), "marks"},
		"an unknown colour":    {mark(model.MarkKindPen, "url(#x)", "", a, b), "marks"},
		"a pen with one point": {mark(model.MarkKindPen, model.MarkColourRed, "", a), "marks"},
		"a point with 3 parts": {mark(model.MarkKindPen, model.MarkColourRed, "", a, []float64{1, 2, 3}), "marks"},
		"a point far away":     {mark(model.MarkKindPen, model.MarkColourRed, "", a, []float64{1e9, 2}), "marks"},
		"an arrow with 3 ends": {mark(model.MarkKindArrow, model.MarkColourRed, "", a, b, a), "marks"},
		"text with no words":   {mark(model.MarkKindText, model.MarkColourRed, " ", a), "marks"},
		"a long text":          {mark(model.MarkKindText, model.MarkColourRed, strings.Repeat("é", 201), a), "marks"},
		"too many marks": {func(d *model.FileDetails) {
			d.Marks = slices.Repeat([]model.Mark{{Kind: model.MarkKindArrow, Colour: model.MarkColourRed, Points: [][]float64{a, b}}}, 201)
		}, "marks"},
		"too many points": {mark(model.MarkKindPen, model.MarkColourRed, "", slices.Repeat([][]float64{a}, 20_001)...), "marks"},
		"marks on an attachment": {func(d *model.FileDetails) {
			mark(model.MarkKindArrow, model.MarkColourRed, "", a, b)(d)
			d.Kind = model.FileKindAttachment
		}, "marks"},
	} {
		d := photo(audit, "plain", 1)
		c.change(&d)
		_, err := k.audits.SaveFile(t.Context(), k.me(), testkit.NewID(), d)
		if got := fields(t, err); len(got.Fields) != 1 || got.Fields[c.field] == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	d := photo(audit, "plain", 1)
	d.Marks = []model.Mark{
		{Kind: model.MarkKindArrow, Colour: model.MarkColourYellow, Points: [][]float64{a, b}},
		{Kind: model.MarkKindText, Colour: model.MarkColourBlack, Points: [][]float64{a}, Text: "<img src=x onerror=alert(1)>"},
	}
	k.file(testkit.NewID(), d)
	for range 9 {
		k.file(testkit.NewID(), photo(audit, "plain", 1))
	}
	if _, err := k.audits.SaveFile(t.Context(), k.me(), testkit.NewID(), photo(audit, "plain", 1)); fields(t, err).Fields["questionId"] == "" {
		t.Error("a question took 11 photos")
	}
	d.Kind, d.Marks = model.FileKindAttachment, nil
	k.file(testkit.NewID(), d) // attachments are counted on their own
	if _, err := k.audits.SaveFile(t.Context(), k.me(), "1", d); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("not an id: %v", err)
	}
}

func TestFinishWithFiles(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	audit, needed, extra, removed := k.start(), testkit.NewID(), testkit.NewID(), testkit.NewID()
	k.answer(audit, "plain", "good", "", 1)
	k.answer(audit, "photo", "bad photo", "", 1)
	f := finish(map[string]int{"plain": 1, "photo": 1}, nil)
	f.Files = map[string]model.FileState{needed: {Rev: 2, SHA256: someHash}}
	missing := func(step string, want ...string) {
		t.Helper()
		_, err := k.audits.Finish(t.Context(), k.me(), audit, f)
		var missing *audits.MissingError
		if !errors.As(err, &missing) || !slices.Equal(missing.Missing.Files, want) {
			t.Fatalf("%s: got %v, want %v missing", step, err, want)
		}
	}
	missing("nothing sent", needed)
	k.file(needed, photo(audit, "photo", 1))
	missing("no bytes and an older rev", needed)
	k.arrive(needed)
	missing("an older rev", needed)
	k.file(needed, photo(audit, "photo", 2))
	f.Files[needed] = model.FileState{Rev: 2, SHA256: strings.Repeat("cd", 32)}
	missing("other bytes", needed)
	f.Files[needed] = model.FileState{Rev: 2, SHA256: someHash}

	k.file(extra, photo(audit, "plain", 1)) // one that the phone does not have any more
	k.arrive(extra)
	k.file(removed, photo(audit, "plain", 1))
	for range 2 {
		if err := k.audits.RemoveFile(t.Context(), k.me(), removed); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := k.audits.SaveFile(t.Context(), k.me(), removed, photo(audit, "plain", 9)); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a removed file came back: %v", err)
	}
	report, err := k.audits.Finish(t.Context(), k.me(), audit, f)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Files) != 1 || report.Files[0].ID != needed || report.Files[0].Type != "image/jpeg" || report.Files[0].SHA256 != someHash || report.Files[0].QuestionID != "photo" {
		t.Errorf("files of the report %+v", report.Files)
	}
	var archived int
	k.get(`SELECT count(*) FROM files WHERE audit_id = ? AND archived_at IS NOT NULL`, &archived, audit)
	if archived != 2 {
		t.Errorf("%d files are archived, want the removed one and the one the phone does not have", archived)
	}

	// Nothing changes a file after that, and the report stays as it was.
	k.file(needed, photo(audit, "photo", 2)) // the same once more is no change
	_, lateErr := k.audits.SaveFile(t.Context(), k.me(), needed, photo(audit, "photo", 3))
	_, newErr := k.audits.SaveFile(t.Context(), k.me(), testkit.NewID(), photo(audit, "photo", 1))
	for name, err := range map[string]error{"change": lateErr, "new": newErr, "remove": k.audits.RemoveFile(t.Context(), k.me(), needed)} {
		if !errors.Is(err, audits.ErrFinished) {
			t.Errorf("%s: %v, want it refused as finished", name, err)
		}
	}
	if _, err := k.db.Write.ExecContext(t.Context(), `UPDATE files SET name = 'Changed', width = 1, marks = '[1]', archived_at = 'now'`); err != nil {
		t.Fatal(err)
	}
	if after, err := k.audits.Report(t.Context(), k.me(), audit); err != nil || !reflect.DeepEqual(after, report) {
		t.Errorf("the report changed: %+v, %v", after.Files, err)
	}
}

func TestDeleteTakesTheFiles(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	audit, id := k.start(), testkit.NewID()
	k.file(id, photo(audit, "plain", 1))
	if err := k.audits.Delete(t.Context(), k.me(), audit); err != nil {
		t.Fatal(err)
	}
	var archived, queued int
	k.get(`SELECT count(*) FROM files WHERE id = ? AND archived_at IS NOT NULL`, &archived, id)
	k.get(`SELECT count(*) FROM jobs WHERE kind = 'drop-files' AND instr(payload, ?) > 0`, &queued, id)
	if archived != 1 || queued != 1 {
		t.Errorf("%d files archived and %d jobs, want 1 and 1", archived, queued)
	}
	if _, err := k.audits.SaveFile(t.Context(), k.me(), id, photo(audit, "plain", 2)); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("a file of a removed audit: %v", err)
	}
	if err := k.audits.RemoveFile(t.Context(), k.me(), testkit.NewID()); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("removing a file nobody has: %v", err)
	}
}
