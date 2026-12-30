package httpapi_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/model"
	"audit/internal/seed"
	"audit/internal/testkit"
)

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func fileOf(of audit, kind model.FileKind, name string, data []byte) model.FileDetails {
	return model.FileDetails{
		AuditID: of.id, QuestionID: of.content.Sections[0].Groups[0].Questions[0].ID, Kind: kind, Name: name, Size: len(data), SHA256: hash(data),
		TakenAt: of.details.StartedAt, Rev: 1,
	}
}

func content(cookie, id string, data []byte) call {
	return call{method: "PUT", path: "/api/files/" + id + "/content", cookie: cookie, body: string(data), header: map[string]string{"X-Content-Sha256": hash(data)}}
}

func TestFileFromAPhone(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	data := testkit.JPEG(t, 400, 300)
	id, path := testkit.NewID(), "/api/files/"
	refused(t, a.do(content(cookie, id, data)), http.StatusNotFound, "not_found") // the details come first
	details := fileOf(mine, model.FileKindPhoto, "photo.jpg", data)
	for range 2 {
		a.send(cookie, "PUT", path+id, details, &model.FileDetails{})
	}
	broken := content(cookie, id, data)
	broken.body = broken.body[:50]
	refused(t, a.do(broken), http.StatusUnprocessableEntity, "mismatch")
	for range 2 {
		var got model.AuditFile
		r := a.do(content(cookie, id, data))
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil || r.StatusCode != http.StatusOK || got.Width != 400 || got.Height != 300 {
			t.Fatalf("got %d %+v, %v", r.StatusCode, got, err)
		}
	}
	r := a.do(call{method: "GET", path: path + id + "/thumb", cookie: cookie})
	h := r.Header
	if r.StatusCode != http.StatusOK || h.Get("Content-Type") != "image/jpeg" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") == "" ||
		!strings.HasPrefix(h.Get("Cache-Control"), "private") || h.Get("Content-Disposition") != "" || h.Get("Content-Length") != fmt.Sprint(len(body(t, r))) {
		t.Errorf("a photo comes with %d %v", r.StatusCode, h)
	}
	refused(t, a.do(call{method: "GET", path: path + id + "/original", cookie: cookie}), http.StatusNotFound, "not_found")

	text := []byte("a note")
	note := testkit.NewID()
	a.send(cookie, "PUT", path+note, fileOf(mine, model.FileKindAttachment, "Prüfung \"1\".txt", text), &model.FileDetails{})
	if r := a.do(content(cookie, note, text)); r.StatusCode != http.StatusOK {
		t.Fatalf("an attachment is %d", r.StatusCode)
	}
	if got := a.do(call{method: "GET", path: path + note + "/full", cookie: cookie}).Header.Get("Content-Disposition"); got != `attachment; filename*=utf-8''Pr%C3%BCfung%20%221%22.txt` {
		t.Errorf("an attachment is offered as %q", got)
	}

	for range 2 { // taken away twice
		if r := a.do(call{method: "DELETE", path: path + note, cookie: cookie}); r.StatusCode != http.StatusNoContent {
			t.Errorf("removing is %d", r.StatusCode)
		}
	}
	refused(t, a.do(call{method: "GET", path: path + note + "/full", cookie: cookie}), http.StatusNotFound, "not_found")
	refused(t, a.do(content(cookie, note, text)), http.StatusNotFound, "not_found")

	// Too large is known before the bytes are read, and also when nobody says so.
	large := content(cookie, id, make([]byte, 26<<20))
	refused(t, a.do(large), http.StatusUnprocessableEntity, "mismatch")

	late := testkit.NewID()
	a.send(cookie, "PUT", path+late, fileOf(mine, model.FileKindPhoto, "late.jpg", data), &model.FileDetails{})
	mine.finish.Files[id] = model.FileState{Rev: 1, SHA256: details.SHA256}
	mine.finish.Files[late] = model.FileState{Rev: 1, SHA256: details.SHA256}
	if e := refused(t, a.send(cookie, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, nil), http.StatusConflict, "missing"); !reflect.DeepEqual(e.Missing.Files, []string{late}) {
		t.Errorf("missing %+v", e.Missing)
	}
	delete(mine.finish.Files, late)
	var report model.AuditReport
	a.send(cookie, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, &report)
	if len(report.Files) != 1 || report.Files[0].ID != id || report.Files[0].Type != "image/jpeg" {
		t.Errorf("files of the report: %+v", report.Files)
	}
	if r := a.do(content(cookie, id, data)); r.StatusCode != http.StatusOK {
		t.Errorf("the same bytes once more after finishing: %d", r.StatusCode)
	}
	refused(t, a.do(call{method: "DELETE", path: path + id, cookie: cookie}), http.StatusConflict, "audit_finished")
}

func TestSettings(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	want := model.Settings{FirstName: "Émile", LastName: "Osei", TimeZone: "Europe/Paris", PhotoQuality: model.PhotoQualitySmall, Signature: [][][]float64{{{1, 2}, {3.5, 4}}}}
	for range 2 {
		var me model.Me
		a.send(cookie, "PUT", "/api/me", want, &me)
		var after model.Me
		a.send(cookie, "GET", "/api/me", nil, &after)
		if !reflect.DeepEqual(me, after) || me.Email != seed.OwnerEmail || me.ShortName != "ÉO" || me.FirstName != "Émile" || me.TimeZone != "Europe/Paris" ||
			me.PhotoQuality != "small" || !reflect.DeepEqual(me.Signature, want.Signature) {
			t.Errorf("saved %+v, read %+v", me, after)
		}
	}
	want.Signature = nil
	var cleared model.Me
	a.send(cookie, "PUT", "/api/me", want, &cleared)
	if cleared.Signature == nil || len(cleared.Signature) != 0 {
		t.Errorf("a cleared signature is %v, want an empty list", cleared.Signature)
	}
	wrong := model.Settings{FirstName: " ", LastName: strings.Repeat("a", 101), TimeZone: "Local", PhotoQuality: "huge", Signature: [][][]float64{{{1, 2}}}}
	if e := refused(t, a.send(cookie, "PUT", "/api/me", wrong, nil), http.StatusUnprocessableEntity, "invalid_fields"); len(e.Fields) != 5 {
		t.Errorf("fields %v, want all five", e.Fields)
	}
}

// large is the size of the photos that the server is busy with. They are smaller with the race detector.
var large = [2]int{4000, 3000}

// Lists must stay quick while the server opens large photos (005). What is measured is one list at a time.
func TestListsWhilePhotosAreOpened(t *testing.T) {
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	data := testkit.JPEG(t, large[0], large[1])
	var work sync.WaitGroup
	for range 4 {
		id := testkit.NewID()
		a.send(cookie, "PUT", "/api/files/"+id, fileOf(mine, model.FileKindPhoto, "large.jpg", data), &model.FileDetails{})
		work.Go(func() {
			if r := a.do(content(cookie, id, data)); r.StatusCode != http.StatusOK {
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
		var list model.AuditList
		a.send(cookie, "GET", "/api/audits", nil, &list)
		slowest = max(slowest, time.Since(start))
		select {
		case <-done:
			busy = false
		case <-time.After(5 * time.Millisecond):
		}
	}
	t.Logf("%d lists, the slowest took %v", lists, slowest)
	if lists < 2 || slowest > time.Second {
		t.Errorf("%d lists while 4 photos were opened, the slowest took %v", lists, slowest)
	}
}
