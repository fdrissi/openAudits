package httpapi_test

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/downloads"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/testkit"
)

func aPDF(context.Context, string) ([]byte, bool, error) { return []byte("%PDF-1.7"), true, nil }

func (a *app) finished(cookie string) string {
	a.t.Helper()
	one := a.started(cookie)
	a.send(cookie, "PUT", "/api/audits/"+one.id+"/finish", one.finish, &model.AuditReport{})
	return one.id
}

// run does what is due, and then what those jobs asked for.
func (a *app) run() {
	a.t.Helper()
	for range 2 {
		if err := a.queue.RunDue(a.t.Context()); err != nil {
			a.t.Fatal(err)
		}
	}
}

func (a *app) ask(cookie string, in model.DownloadRequest) (id string, made model.Download) {
	a.t.Helper()
	id = testkit.NewID()
	a.send(cookie, "PUT", "/api/downloads/"+id, in, &made)
	return id, made
}

// download returns the one file on the list of a person.
func (a *app) download(cookie string) model.Download {
	a.t.Helper()
	var list []model.Download
	a.send(cookie, "GET", "/api/downloads", nil, &list)
	if len(list) != 1 {
		a.t.Fatalf("%d files are listed: %+v", len(list), list)
	}
	return list[0]
}

func (a *app) fileAt(cookie, id string) (data, name string) {
	a.t.Helper()
	r := a.do(call{method: "GET", path: "/api/downloads/" + id + "/file", cookie: cookie})
	data = body(a.t, r)
	_, header, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	if r.StatusCode != http.StatusOK || err != nil {
		a.t.Fatalf("the file is %d %s, %v", r.StatusCode, data, err)
	}
	return data, header["filename"]
}

// kept is what lies in the folder of the files.
func (a *app) kept() []string {
	a.t.Helper()
	var names []string
	entries, err := os.ReadDir(a.made)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.t.Fatal(err)
	}
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func pdfsOf(ids ...string) model.DownloadRequest {
	return model.DownloadRequest{Kind: model.DownloadKindPDFs, IDs: ids}
}

func exportOf(what model.ExportWhat, kind string) model.DownloadRequest {
	return model.DownloadRequest{Kind: model.DownloadKindExport, Filter: &model.AuditFilter{}, What: what, Type: kind}
}

func TestZip(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, aPDF)
	owner := a.cookie()
	first, second, broken, open, earlier := a.finished(owner), a.finished(owner), a.finished(owner), a.started(owner).id, a.started(owner).id
	a.approver("Rosa Reyes")
	waiting := a.finished(owner)
	a.run()
	a.exec(`UPDATE audits SET snapshot = json_set(snapshot, '$.site.name', 'Quay/Side') WHERE id = ?`, broken)
	a.exec(`UPDATE audits SET audit_date = '2026-12-27' WHERE id = ?`, earlier)
	_, other := a.person("Olga", model.RoleTypeAdmin, where{})

	id, asked := a.ask(owner, pdfsOf(first, second, open, earlier, first, waiting, broken, "nothing"))
	if asked.Status != model.DownloadStatusWaiting || asked.Total != 7 {
		t.Errorf("asked for: %+v", asked)
	}
	var again model.Download
	a.send(owner, "PUT", "/api/downloads/"+id, pdfsOf(first), &again)
	if !reflect.DeepEqual(again, asked) || a.count(`SELECT count(*) FROM jobs WHERE kind = 'download-pdfs'`) != 1 {
		t.Errorf("sent twice: %+v", again)
	}
	request := call{method: "PUT", path: "/api/downloads/" + testkit.NewID(), body: toJSON(t, pdfsOf(first)), cookie: owner}
	refused(t, a.do(request), http.StatusConflict, "download_busy")
	refused(t, a.do(call{method: "GET", path: "/api/downloads/" + id + "/file", cookie: owner}), http.StatusNotFound, "not_found")
	a.run()

	got := a.download(owner)
	if got.Status != model.DownloadStatusReady || got.Done != 7 || got.Name != "Reports 2027-01-11.zip" || len(got.LeftOut) != 3 || got.Until == "" {
		t.Fatalf("made: %+v", got)
	}
	// Two of the same checklist and site are told apart by their date.
	if got.LeftOut[0].Name != "Opening checks, Harbour Street, 11 Jan 2027" || got.LeftOut[0].Reason != "It is not finished." ||
		got.LeftOut[1].Name != "Opening checks, Harbour Street, 27 Dec 2026" || got.LeftOut[2].Name != "" {
		t.Errorf("left out: %+v", got.LeftOut)
	}
	data, name := a.fileAt(owner, id)
	if name != got.Name || got.Size != int64(len(data)) {
		t.Errorf("%s with %d bytes, the page says %+v", name, len(data), got)
	}
	file, err := zip.NewReader(strings.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range file.File {
		names = append(names, entry.Name)
		reader, err := entry.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if entry.Name == "Not in this file.txt" {
			want := "\ufeffThese reports are not in this file:\r\n\r\nOpening checks, Harbour Street, 11 Jan 2027: It is not finished.\r\nOpening checks, Harbour Street, 27 Dec 2026: It is not finished.\r\nA report: It is not there any more, or you have no access to it.\r\n"
			if string(text) != want {
				t.Errorf("the text is %q", text)
			}
		} else if string(text) != "%PDF-1.7" {
			t.Errorf("%s is %q", entry.Name, text)
		}
	}
	want := []string{"2027-01-11, Harbour Street, Opening checks.pdf", "2027-01-11, Harbour Street, Opening checks (2).pdf", "2027-01-11, Harbour Street, Opening checks (3).pdf", "2027-01-11, Quay Side, Opening checks.pdf", "Not in this file.txt"}
	if !slices.Equal(names, want) {
		t.Errorf("in the file:\n%q, want\n%q", names, want)
	}

	// Somebody else neither sees, opens, replaces nor removes it.
	var list []model.Download
	if a.send(other, "GET", "/api/downloads", nil, &list); len(list) != 0 {
		t.Errorf("somebody else sees %+v", list)
	}
	refused(t, a.do(call{method: "GET", path: "/api/downloads/" + id + "/file", cookie: other}), http.StatusNotFound, "not_found")
	refused(t, a.do(call{method: "PUT", path: "/api/downloads/" + id, body: toJSON(t, pdfsOf(first)), cookie: other}), http.StatusNotFound, "not_found")
	a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: other})
	a.run()
	a.fileAt(owner, id)

	a.wait(24 * time.Hour)
	refused(t, a.do(call{method: "GET", path: "/api/downloads/" + id + "/file", cookie: a.cookie()}), http.StatusNotFound, "not_found")
	a.run()
	if left := a.kept(); len(left) != 0 || a.count(`SELECT count(*) FROM downloads`) != 0 {
		t.Errorf("after a day there is %v", left)
	}
}

func TestDownloadsThatAreRefused(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, aPDF)
	owner := a.cookie()
	many := make([]string, 201)
	for i := range many {
		many[i] = testkit.NewID()
	}
	nobody, wrong := exportOf(model.ExportWhatSummary, "csv"), exportOf(model.ExportWhatSummary, "csv")
	nobody.Filter.Search, wrong.Filter.From = "nothing like this", "tomorrow"
	without := exportOf(model.ExportWhatSummary, "csv")
	without.Filter = nil
	for name, c := range map[string]struct {
		in     model.DownloadRequest
		status int
	}{
		"nothing chosen": {pdfsOf(), 422}, "too many": {pdfsOf(many...), 422}, "no rows": {nobody, 422},
		"no such type": {exportOf(model.ExportWhatSummary, "pdf"), 404}, "nothing to export": {exportOf("photos", "csv"), 404},
		"no filter": {without, 404}, "no kind": {model.DownloadRequest{IDs: many}, 404}, "no day": {wrong, 400},
	} {
		r := a.do(call{method: "PUT", path: "/api/downloads/" + testkit.NewID(), body: toJSON(t, c.in), cookie: owner})
		if text := body(t, r); r.StatusCode != c.status {
			t.Errorf("%s: %d %s", name, r.StatusCode, text)
		}
	}
	refused(t, a.do(call{method: "PUT", path: "/api/downloads/no-id", body: toJSON(t, pdfsOf(many[0])), cookie: owner}), http.StatusNotFound, "not_found")
	if n := a.count(`SELECT count(*) FROM downloads`); n != 0 {
		t.Errorf("%d are kept", n)
	}

	id, _ := a.ask(owner, pdfsOf(many[:2]...))
	a.run()
	if got := a.download(owner); got.Status != model.DownloadStatusFailed || got.Problem == "" || len(got.LeftOut) != 2 {
		t.Errorf("one with nothing in it: %+v", got)
	}
	a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: owner})
	if n := a.count(`SELECT count(*) FROM downloads`); n != 0 {
		t.Error("it cannot be taken off the list")
	}
}

// What somebody may see can change between asking for a file, its making and its opening.
func TestDownloadsFollowAccess(t *testing.T) {
	t.Parallel()
	a := newAppWith(t, aPDF)
	owner := a.cookie()
	harbour := a.finished(owner)
	mill := a.finished(owner)
	a.exec(`UPDATE audits SET site_id = (SELECT id FROM sites WHERE name = 'Mill Road') WHERE id = ?`, mill)
	a.exec(`UPDATE audits SET snapshot = json_set(snapshot, '$.site.id', site_id, '$.site.name', 'Mill Road') WHERE id = ?`, mill)
	person, cookie := a.person("Ola", model.RoleTypeAdmin, where{})
	rows := func(id string) int {
		data, _ := a.fileAt(cookie, id)
		return strings.Count(data, "\r\n") - 1
	}
	remove := func(id string) { a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: cookie}) }

	all, _ := a.ask(cookie, exportOf(model.ExportWhatSummary, "csv"))
	a.run()
	if n := rows(all); n != a.count(`SELECT count(*) FROM audits`) {
		t.Fatalf("the export has %d rows", n)
	}

	// Narrowed after it was made.
	a.exec(`INSERT INTO user_places (user_id, site_id) SELECT ?, id FROM sites WHERE name = 'Mill Road'`, person)
	refused(t, a.do(call{method: "GET", path: "/api/downloads/" + all + "/file", cookie: cookie}), http.StatusForbidden, "download_access")
	if one := a.download(cookie); one.Status != model.DownloadStatusFailed || one.Problem != downloads.LessAccess {
		t.Errorf("the list has %+v", one)
	}
	remove(all)

	// Narrowed between asking and making.
	a.exec(`DELETE FROM user_places WHERE user_id = ?`, person)
	export, _ := a.ask(cookie, exportOf(model.ExportWhatSummary, "csv"))
	pdfs, _ := a.ask(cookie, pdfsOf(harbour, mill))
	a.exec(`INSERT INTO user_places (user_id, site_id) SELECT ?, id FROM sites WHERE name = 'Mill Road'`, person)
	a.run()
	data, _ := a.fileAt(cookie, export)
	if strings.Contains(data, "Harbour Street") || !strings.Contains(data, "Mill Road") {
		t.Errorf("the export has %s", data)
	}
	zipped, _ := a.fileAt(cookie, pdfs)
	if strings.Contains(zipped, "Harbour Street") || !strings.Contains(zipped, "Mill Road") {
		t.Error("the zip has the wrong reports")
	}
	remove(export)
	remove(pdfs)

	// Disabled between asking and making.
	a.ask(cookie, exportOf(model.ExportWhatAnswers, "xlsx"))
	a.exec(`UPDATE users SET disabled_at = 'x' WHERE id = ?`, person)
	a.run()
	if got := a.text(`SELECT status || ' ' || problem FROM downloads WHERE user_id = ?`, person); got != "failed You may not see these reports any more." {
		t.Errorf("for somebody disabled: %s", got)
	}
	if left := a.kept(); len(left) != 0 {
		t.Errorf("%v is left", left)
	}
}

func TestExportAsAFile(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	owner := a.cookie()
	a.finished(owner)
	var size model.ExportSize
	a.send(owner, "GET", "/api/audits/export/size?q=harbour", nil, &size)
	if size.Audits != a.count(`SELECT count(*) FROM audits a JOIN sites s ON s.id = a.site_id WHERE s.name = 'Harbour Street'`) || size.Answers <= size.Audits {
		t.Errorf("%+v", size)
	}
	for _, what := range []model.ExportWhat{model.ExportWhatSummary, model.ExportWhatAnswers} {
		r := a.do(call{method: "GET", path: fmt.Sprintf("/api/audits/export?what=%s&type=csv", what), cookie: owner})
		direct := body(t, r)
		if r.StatusCode != http.StatusOK || !strings.HasPrefix(direct, "\ufeff") {
			t.Fatalf("%s: %d %s", what, r.StatusCode, direct)
		}
		id, _ := a.ask(owner, exportOf(what, "csv"))
		a.run()
		if data, name := a.fileAt(owner, id); data != direct || !strings.HasSuffix(name, " 2027-01-11.csv") {
			t.Errorf("%s made by the job is not the same", name)
		}
		a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: owner})
	}
	refused(t, a.do(call{method: "GET", path: "/api/audits/export?what=all&type=csv", cookie: owner}), http.StatusNotFound, "not_found")

	// One of the reports is deleted for good while the file is there.
	id, _ := a.ask(owner, exportOf(model.ExportWhatSummary, "xlsx"))
	a.run()
	gone := a.finished(owner)
	a.send(owner, "PUT", "/api/audits/archived", model.ArchiveAudits{IDs: []string{gone}, Archived: true}, &model.ArchivedAudits{})
	r := a.do(call{method: "PUT", path: "/api/audits/" + gone + "/deletion", body: `{"checklistName":"Opening checks"}`, cookie: owner})
	if r.StatusCode != http.StatusNoContent {
		t.Fatal(r.StatusCode, body(t, r))
	}
	refused(t, a.do(call{method: "GET", path: "/api/downloads/" + id + "/file", cookie: owner}), http.StatusNotFound, "not_found")
	if got := a.download(owner); got.Status != model.DownloadStatusFailed || !strings.Contains(got.Problem, "deleted for good") {
		t.Errorf("%+v", got)
	}
	a.run()
	if left := a.kept(); len(left) != 0 {
		t.Errorf("%v is left", left)
	}
}

// Somebody stops a file while it is made, and nothing of it stays.
func TestAFileThatIsStopped(t *testing.T) {
	t.Parallel()
	var a *app
	var owner, id string
	made := 0
	a = newAppWith(t, func(context.Context, string) ([]byte, bool, error) {
		if made++; id != "" {
			a.do(call{method: "DELETE", path: "/api/downloads/" + id, cookie: owner})
		}
		return []byte("%PDF-1.7"), true, nil
	})
	owner = a.cookie()
	one, two := a.finished(owner), a.finished(owner)
	a.exec(`UPDATE jobs SET done_at = 'x' WHERE kind = 'report'`)
	id, _ = a.ask(owner, pdfsOf(one, two))
	a.run()
	if left := a.kept(); made != 1 || len(left) != 0 || a.count(`SELECT count(*) FROM downloads`) != 0 {
		t.Errorf("%d PDFs were made and %v is left", made, left)
	}
	if jobs := a.text(`SELECT json_group_array(kind) FROM jobs WHERE kind LIKE 'download%' AND done_at IS NULL`); jobs != "[]" {
		t.Errorf("%s is left to do", jobs)
	}
}

func TestHalfAFileGoesWithTheNextStart(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	for _, name := range []string{"making-123", testkit.NewID()} {
		if err := errors.Join(os.MkdirAll(a.made, 0o700), os.WriteFile(filepath.Join(a.made, name), []byte("x"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.DiscardHandler)
	if _, err := downloads.New(downloads.Options{DB: a.db, Audits: audits.New(a.db, log, a.clock), Queue: jobs.New(a.db, log, a.clock), Log: log, Dir: a.made, Now: a.clock}); err != nil {
		t.Fatal(err)
	}
	if left := a.kept(); len(left) != 1 || strings.HasPrefix(left[0], "making") {
		t.Errorf("%v is left", left)
	}
}
