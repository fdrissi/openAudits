package httpapi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/testkit"
)

func (a *app) photos(cookie, query string) (out model.PhotoList) {
	a.t.Helper()
	a.send(cookie, "GET", "/api/photos"+query, nil, &out)
	return out
}

func idsOf(list model.PhotoList) []string {
	ids := []string{}
	for _, one := range list.Photos {
		ids = append(ids, one.ID)
	}
	return ids
}

func photosOf(ids ...string) model.DownloadRequest {
	return model.DownloadRequest{Kind: model.DownloadKindPhotos, IDs: ids}
}

// more adds photos beside one that is there, taken one second after the other.
func (a *app) more(photo string, count int) []string {
	a.t.Helper()
	var ids []string
	for i := range count {
		id := testkit.NewID()
		a.exec(`INSERT INTO files (id, company_id, kind, audit_id, question_id, name, type, size, sha256, width, height, marks, taken_at, storage_id, stored_at, created_by, rev, created_at, updated_at)
			SELECT ?, company_id, kind, audit_id, question_id, name, type, size, sha256, width, height, marks, ?, storage_id, stored_at, created_by, rev, created_at, updated_at FROM files WHERE id = ?`,
			id, db.Time(a.now.Add(time.Duration(i+1)*time.Hour)), photo)
		ids = append(ids, id)
	}
	return ids
}

func TestPhotos(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	if list := a.photos(owner, ""); list.Total != 0 || list.Photos == nil || list.Limited {
		t.Errorf("without photos: %+v", list)
	}
	actions, first := a.withActions(owner)
	_, second := a.withActions(owner)
	_, third := a.withActions(owner)
	auditOf := func(photo string) string { return a.text(`SELECT audit_id FROM files WHERE id = ?`, photo) }
	a.exec(`UPDATE audits SET audit_date = '2027-01-09' WHERE id = ?`, auditOf(second[0]))
	a.exec(`UPDATE audits SET site_id = (SELECT id FROM sites WHERE name = 'Mill Road') WHERE id = ?`, auditOf(third[0]))
	a.approver("Rosa Reyes")
	_, waiting := a.withActions(owner)
	a.exec(`UPDATE audits SET audit_date = '2027-01-10' WHERE id = ?`, auditOf(waiting[0]))
	// The newest day first, and on it Harbour Street before Mill Road.
	all := slices.Concat(first, third, waiting, second)

	list := a.photos(owner, "")
	if got := idsOf(list); !slices.Equal(got, all) || list.Total != 8 {
		t.Fatalf("%d photos in the order\n%v, want\n%v", list.Total, got, all)
	}
	one := list.Photos[4]
	question := list.Questions[one.Question]
	if one.AuditID != auditOf(waiting[0]) || one.Status != model.AuditStatusWaiting || one.Date != "2027-01-10" || one.SiteName != "Harbour Street" || one.ChecklistName != "Opening checks" || one.AuditorName != "Amara Osei" ||
		one.How != model.AnswerHowFailed || one.Comment != "Not for others" || one.Width != 400 || one.Height != 300 || one.Marks == nil || question.Text == "" || one.Value != question.Answers[1].ID {
		t.Errorf("%+v of %+v", one, question)
	}

	var ids model.PhotoIDs
	a.send(owner, "GET", "/api/photos/ids", nil, &ids)
	if !slices.Equal(ids.IDs, all) {
		t.Errorf("all of them are %v", ids.IDs)
	}
	var choices model.AuditChoices
	a.send(owner, "GET", "/api/photos/choices", nil, &choices)
	if len(choices.Sites) != 2 || choices.Sites[0].Name != "Harbour Street" || len(choices.Checklists) != 1 {
		t.Errorf("to filter by: %+v", choices)
	}
	// The second question of the first audit passed.
	a.exec(`UPDATE answer_results SET passed = 1, failed = 0, critical = 0 WHERE audit_id = ? AND question_id = (SELECT question_id FROM files WHERE id = ?)`, auditOf(first[1]), first[1])
	mill := a.text(`SELECT id FROM sites WHERE name = 'Mill Road'`)
	for query, want := range map[string][]string{
		"?failed=1":                          slices.Concat(first[:1], third, waiting, second),
		"?site=" + mill:                      third,
		"?site=" + mill + "&failed=1":        third,
		"?from=2027-01-09&to=2027-01-10":     slices.Concat(waiting, second),
		"?days=2":                            slices.Concat(first, third, waiting),
		"?checklist=" + testkit.NewID():      {},
		"?q=nothing&status=waiting&failed=0": all, // neither counts here
		"?archived=1":                        all,
		"?page=1":                            {},
	} {
		if got := a.photos(owner, query); !slices.Equal(idsOf(got), want) || query != "?page=1" && got.Total != len(want) {
			t.Errorf("%s gives %d, want %d", query, len(got.Photos), len(want))
		}
	}
	refused(t, a.send(owner, "GET", "/api/photos?from=tomorrow", nil, nil), http.StatusBadRequest, "bad_request")

	// What is not in a report is not here: a photo of a fix, one that never arrived, one that was taken away, one that is
	// kept from an earlier version and one of a question that was not asked in the end.
	extra := a.more(first[0], 5)
	a.exec(`UPDATE files SET action_id = ? WHERE id = ?`, actions[0], extra[0])
	a.exec(`UPDATE files SET stored_at = NULL WHERE id = ?`, extra[1])
	a.exec(`UPDATE files SET archived_at = 'x' WHERE id = ?`, extra[2])
	a.exec(`UPDATE files SET archived_at = 'x', kept = 1 WHERE id = ?`, extra[3])
	a.exec(`UPDATE files SET question_id = 'hidden' WHERE id = ?`, extra[4])
	for _, id := range extra {
		refused(t, a.do(call{method: "GET", path: "/api/photos/" + id + "/file", cookie: owner}), http.StatusNotFound, "not_found")
	}
	if got := idsOf(a.photos(owner, "")); !slices.Equal(got, all) {
		t.Errorf("with others there are %d", len(got))
	}
	// Neither are the ones of an audit that is archived, was sent back or is not finished.
	a.exec(`UPDATE audits SET archived_at = 'x' WHERE id = ?`, auditOf(first[0]))
	a.exec(`UPDATE audits SET status = 'sent_back' WHERE id = ?`, auditOf(waiting[0]))
	if got := idsOf(a.photos(owner, "")); !slices.Equal(got, slices.Concat(third, second)) {
		t.Errorf("without those two audits there are %d", len(got))
	}
	for _, id := range []string{first[0], waiting[0], testkit.NewID()} {
		refused(t, a.do(call{method: "GET", path: "/api/photos/" + id + "/file", cookie: owner}), http.StatusNotFound, "not_found")
	}
}

// Every photo is on one page and in its place, also when an audit is on several.
func TestPagesOfPhotos(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	var want []string
	for _, counts := range [][2]int{{70, 0}, {48, 3}, {90, 1}} {
		_, photos := a.withActions(owner)
		// Newer audits come first, and the photos of a question in the order they were taken.
		both := slices.Concat(photos[:1], a.more(photos[0], counts[0]), photos[1:], a.more(photos[1], counts[1]))
		want = append(both, want...)
		a.wait(time.Minute)
	}
	var got []string
	for page := 0; ; page++ {
		list := a.photos(owner, "?page="+string(rune('0'+page)))
		if list.Total != len(want) || len(list.Photos) > 60 {
			t.Fatalf("page %d has %d of %d", page, len(list.Photos), list.Total)
		}
		if len(list.Photos) == 0 {
			break
		}
		for _, one := range list.Photos {
			if _, there := list.Questions[one.Question]; !there {
				t.Fatalf("page %d has no question for a photo", page)
			}
		}
		got = append(got, idsOf(list)...)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the pages have %d photos, want %d in their order", len(got), len(want))
	}
	var ids model.PhotoIDs
	a.send(owner, "GET", "/api/photos/ids", nil, &ids)
	if !slices.Equal(ids.IDs, want[:audits.MaxTogether]) {
		t.Errorf("%d can be downloaded together", len(ids.IDs))
	}
}

// drawing stands in for Chrome: it fills the left half of the window with orange.
func drawing(_ context.Context, _ string, width, height int) ([]byte, error) {
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.Draw(picture, image.Rect(0, 0, width/2, height), image.NewUniform(color.NRGBA{0xC2, 0x41, 0x0C, 0xFF}), image.Point{}, draw.Src)
	var out bytes.Buffer
	err := png.Encode(&out, picture)
	return out.Bytes(), err
}

func near(at color.Color, want color.NRGBA) bool {
	got := color.NRGBAModel.Convert(at).(color.NRGBA)
	apart := func(a, b uint8) bool { return max(a, b)-min(a, b) > 12 }
	return !apart(got.R, want.R) && !apart(got.G, want.G) && !apart(got.B, want.B)
}

func TestDownloadPhotos(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var fail error
	var asked string
	a := newAppDrawing(t, nil, func(ctx context.Context, address string, width, height int) ([]byte, error) {
		mu.Lock()
		defer mu.Unlock()
		if asked = address; fail != nil {
			return nil, fail
		}
		return drawing(ctx, address, width, height)
	})
	owner := a.cookie()
	_, photos := a.withActions(owner)
	plain, marked := photos[0], photos[1]
	marks := `[{"kind":"text","colour":"red","points":[[10,20]],"text":"50% #1 & \"here\""}]`
	a.exec(`UPDATE files SET marks = ? WHERE id = ?`, marks, marked)
	open := func(id string) (string, http.Header) {
		t.Helper()
		r := a.do(call{method: "GET", path: "/api/photos/" + id + "/file", cookie: owner})
		text := body(t, r)
		if r.StatusCode != http.StatusOK {
			t.Fatalf("%d %s", r.StatusCode, text)
		}
		return text, r.Header
	}
	full := body(t, a.send(owner, "GET", "/api/files/"+plain+"/full", nil, nil))
	data, header := open(plain)
	if data != full || asked != "" || header.Get("Cache-Control") != "no-store" || header.Get("Content-Type") != "image/jpeg" || header.Get("Content-Disposition") != `attachment; filename="2027-01-11, Harbour Street, Opening checks.jpg"` {
		t.Errorf("one that nobody drew on is changed: %v", header)
	}
	data, _ = open(marked)
	picture, err := jpeg.Decode(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	before, err := jpeg.Decode(strings.NewReader(full)) // the same photo
	if err != nil {
		t.Fatal(err)
	}
	if picture.Bounds() != before.Bounds() || !near(picture.At(100, 150), color.NRGBA{0xC2, 0x41, 0x0C, 0xFF}) || !near(picture.At(300, 150), color.NRGBAModel.Convert(before.At(300, 150)).(color.NRGBA)) {
		t.Errorf("%v with %v on the left and %v on the right", picture.Bounds(), picture.At(100, 150), picture.At(300, 150))
	}
	address, given, _ := strings.Cut(asked, "#")
	text, err := url.PathUnescape(given)
	var page struct {
		Width, Height int
		Marks         json.RawMessage
	}
	if err := errors.Join(err, json.Unmarshal([]byte(text), &page)); err != nil || address != origin+"/print/marks" || page.Width != 400 || page.Height != 300 || string(page.Marks) != marks {
		t.Errorf("the page is asked with %s, %v", asked, err)
	}

	// Several: the names are made different, one that cannot be drawn is named, and so is one that is not there.
	_, others := a.withActions(owner)
	a.exec(`UPDATE files SET marks = ? WHERE id = ?`, marks, others[0])
	a.exec(`DELETE FROM file_copies WHERE file_id = ? AND copy = 'full'`, others[1])
	id, made := a.ask(owner, photosOf(plain, marked, plain, testkit.NewID()))
	if made.Total != 3 || made.Kind != model.DownloadKindPhotos {
		t.Errorf("asked for %+v", made)
	}
	a.send(owner, "PUT", "/api/downloads/"+id, photosOf(plain), nil)
	if a.count(`SELECT count(*) FROM jobs WHERE kind = 'download-photos'`) != 1 {
		t.Error("asked for twice, it is made twice")
	}
	a.run()
	got := a.download(owner)
	if got.Status != model.DownloadStatusReady || got.Name != "Photos 2027-01-11.zip" || len(got.LeftOut) != 1 || got.LeftOut[0].Name != "" {
		t.Fatalf("made %+v", got)
	}
	entries := a.zipped(owner, id)
	if entries["2027-01-11, Harbour Street, Opening checks.jpg"] != full || entries["2027-01-11, Harbour Street, Opening checks (2).jpg"] != data || len(entries) != 3 ||
		!strings.HasPrefix(entries["Not in this file.txt"], "\ufeffThese photos are not in this file:\r\n\r\nA photo: It is not there any more") {
		t.Errorf("the file has %d entries, and the text %q", len(entries), entries["Not in this file.txt"])
	}
	a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: owner})

	mu.Lock()
	fail = errors.New("no window")
	mu.Unlock()
	refused(t, a.do(call{method: "GET", path: "/api/photos/" + marked + "/file", cookie: owner}), http.StatusServiceUnavailable, "photo_failed")
	id, _ = a.ask(owner, photosOf(plain, others[0], others[1]))
	a.run()
	got = a.download(owner)
	if len(got.LeftOut) != 2 || !strings.HasSuffix(got.LeftOut[0].Name, ", Opening checks, Harbour Street, 11 Jan 2027") || !strings.HasPrefix(got.LeftOut[0].Reason, "What is drawn on it") {
		t.Errorf("made %+v", got)
	}
	if len(a.zipped(owner, id)) != 2 {
		t.Error("the one that worked is not in the file")
	}
	a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: owner})
	a.ask(owner, photosOf(others[0]))
	a.run()
	if got := a.download(owner); got.Status != model.DownloadStatusFailed || got.Problem != "None of the photos could be put in the file." {
		t.Errorf("with none that works: %+v", got)
	}

	many := make([]string, 201)
	for i := range many {
		many[i] = testkit.NewID()
	}
	for _, ids := range [][]string{many, nil} {
		if r := a.send(owner, "PUT", "/api/downloads/"+testkit.NewID(), photosOf(ids...), nil); r.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%d photos are %d", len(ids), r.StatusCode)
		}
	}
	_, nobody := a.person("Nobody", "", where{})
	refused(t, a.send(nobody, "PUT", "/api/downloads/"+testkit.NewID(), photosOf(plain), nil), http.StatusForbidden, "not_allowed")
}

func (a *app) zipped(cookie, id string) map[string]string {
	a.t.Helper()
	data, _ := a.fileAt(cookie, id)
	file, err := zip.NewReader(strings.NewReader(data), int64(len(data)))
	if err != nil {
		a.t.Fatal(err)
	}
	out := map[string]string{}
	for _, entry := range file.File {
		reader, err := entry.Open()
		if err != nil {
			a.t.Fatal(err)
		}
		text, err := io.ReadAll(reader)
		if err != nil {
			a.t.Fatal(err)
		}
		out[entry.Name] = string(text)
	}
	return out
}

// A photo that cannot be read, or drawn on, says why in plain words and nothing about the storage.
func TestPhotosThatCannotBeRead(t *testing.T) {
	t.Parallel()
	p := newPrinted(t) // two photos, of which the second is in a bucket that refuses, and no Chrome that draws
	p.run(time.Minute)
	ids := idsOf(p.photos(p.cookie, ""))
	var stored string
	for _, id := range ids {
		if p.do(call{method: "GET", path: "/api/photos/" + id + "/file", cookie: p.cookie}).StatusCode != http.StatusOK {
			stored = id
		}
	}
	if len(ids) != 2 || stored == "" {
		t.Fatalf("%d photos, %q cannot be read", len(ids), stored)
	}
	e := refused(t, p.do(call{method: "GET", path: "/api/photos/" + stored + "/file", cookie: p.cookie}), http.StatusServiceUnavailable, "photo_failed")
	if e.Message != "It could not be read from the photo storage. Try it again later." {
		t.Error(e.Message)
	}
	p.bucket.Break(nil)
	p.exec(`UPDATE files SET marks = '[{"kind":"text","colour":"red","points":[[1,2]],"text":"x"}]' WHERE id = ?`, stored)
	refused(t, p.do(call{method: "GET", path: "/api/photos/" + stored + "/file", cookie: p.cookie}), http.StatusServiceUnavailable, "chrome_missing")
}

// What somebody may see, and what there is, can change around a file with photos.
func TestPhotoFilesFollowWhatChanges(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	_, harbour := a.withActions(owner)
	_, mill := a.withActions(owner)
	a.exec(`UPDATE audits SET site_id = (SELECT id FROM sites WHERE name = 'Mill Road') WHERE id = (SELECT audit_id FROM files WHERE id = ?)`, mill[0])
	person, cookie := a.person("Ola", model.RoleTypeAdmin, where{})
	id, _ := a.ask(cookie, photosOf(harbour[0], mill[0]))
	a.exec(`INSERT INTO user_places (user_id, site_id) SELECT ?, id FROM sites WHERE name = 'Mill Road'`, person)
	a.run()
	if got := a.download(cookie); len(got.LeftOut) != 1 || got.LeftOut[0].ID != harbour[0] || got.LeftOut[0].Name != "" {
		t.Errorf("narrowed before it was made: %+v", got)
	}
	a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: cookie})
	refused(t, a.do(call{method: "GET", path: "/api/photos/" + harbour[0] + "/file", cookie: cookie}), http.StatusNotFound, "not_found")
	if list := a.photos(cookie, ""); !list.Limited || !slices.Equal(idsOf(list), mill) {
		t.Errorf("they see %+v", list)
	}

	// The report of one of them is deleted for good.
	id, _ = a.ask(owner, photosOf(harbour[0], mill[0]))
	a.run()
	audit := a.text(`SELECT audit_id FROM files WHERE id = ?`, mill[0])
	a.send(owner, "PUT", "/api/audits/archived", model.ArchiveAudits{IDs: []string{audit}, Archived: true}, &model.ArchivedAudits{})
	if r := a.send(owner, "PUT", "/api/audits/"+audit+"/deletion", model.DeleteAudit{ChecklistName: "Opening checks"}, nil); r.StatusCode != http.StatusNoContent {
		t.Fatal(r.StatusCode, body(t, r))
	}
	refused(t, a.do(call{method: "GET", path: "/api/downloads/" + id + "/file", cookie: owner}), http.StatusNotFound, "not_found")
	a.run()
	if left := a.kept(); len(left) != 0 {
		t.Errorf("%v is left", left)
	}
}

// A report that goes for good while its photos are put in a file is not in that file.
func TestAPhotoThatGoesMeanwhile(t *testing.T) {
	t.Parallel()
	var a *app
	var once sync.Once
	var gone string
	a = newAppDrawing(t, nil, func(ctx context.Context, address string, width, height int) ([]byte, error) {
		once.Do(func() { a.exec(`UPDATE files SET archived_at = 'x' WHERE id = ?`, gone) })
		return drawing(ctx, address, width, height)
	})
	owner := a.cookie()
	_, photos := a.withActions(owner)
	gone = photos[0]
	a.exec(`UPDATE files SET marks = '[{"kind":"text","colour":"red","points":[[1,2]],"text":"x"}]' WHERE id = ?`, photos[1])
	id, _ := a.ask(owner, photosOf(photos...))
	a.run()
	a.run()
	if got := a.download(owner); got.Status != model.DownloadStatusReady || len(got.LeftOut) != 1 || got.LeftOut[0].ID != gone || len(a.zipped(owner, id)) != 2 {
		t.Errorf("made %+v", got)
	}
}

// Lists must stay quick while the marks of a large photo are drawn (005).
func TestListsWhilePhotosAreDrawn(t *testing.T) {
	a := newAppDrawing(t, nil, drawing)
	owner := a.cookie()
	mine := a.started(owner)
	data, photo := testkit.JPEG(t, large[0], large[1]), testkit.NewID()
	details := fileOf(mine, model.FileKindPhoto, "large.jpg", data)
	details.QuestionID, details.Width, details.Height = mine.content.Sections[0].Groups[0].Questions[0].ID, large[0], large[1]
	details.Marks = []model.Mark{{Kind: "text", Colour: "red", Points: [][]float64{{10, 20}}, Text: "Here"}}
	a.send(owner, "PUT", "/api/files/"+photo, details, &model.FileDetails{})
	if r := a.do(content(owner, photo, data)); r.StatusCode != http.StatusOK {
		t.Fatal(body(t, r))
	}
	mine.finish.Files[photo] = model.FileState{Rev: 1, SHA256: hash(data)}
	a.send(owner, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, &model.AuditReport{})
	var work sync.WaitGroup
	for range 4 {
		work.Go(func() {
			if r := a.do(call{method: "GET", path: "/api/photos/" + photo + "/file", cookie: owner}); r.StatusCode != http.StatusOK {
				t.Errorf("a large photo is %d", r.StatusCode)
			}
		})
	}
	done := make(chan struct{})
	go func() { work.Wait(); close(done) }()
	var slowest time.Duration
	lists := 0
	for busy := true; busy; lists++ {
		start := time.Now()
		if a.photos(owner, "").Total != 1 {
			t.Error("the photo is not in the list")
		}
		slowest = max(slowest, time.Since(start))
		select {
		case <-done:
			busy = false
		case <-time.After(5 * time.Millisecond):
		}
	}
	t.Logf("%d lists, the slowest took %v", lists, slowest)
	if lists < 2 || slowest > time.Second {
		t.Errorf("%d lists while a large photo was drawn on 4 times, the slowest took %v", lists, slowest)
	}
}
