package httpapi_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"audit/internal/model"
	"audit/internal/testkit"
)

func bucketOf(at *testkit.S3Server) model.SaveStorage {
	return model.SaveStorage{
		Provider: model.StorageProviderMinIO, Name: "Our photos", KeyID: at.KeyID, Secret: at.Secret,
		StoragePlace: model.StoragePlace{Endpoint: at.URL, Region: at.Region, Bucket: at.Bucket, PathStyle: true},
	}
}

const storagePath = "/api/connections/storage"

func TestStorages(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	other := testkit.Elsewhere(t, a.db)
	at := testkit.NewS3Server(t)
	id, in := testkit.NewID(), bucketOf(at)
	var all string // everything that is ever answered
	ask := func(method, path string, in any, want int) {
		t.Helper()
		r := a.send(cookie, method, storagePath+path, in, nil)
		text := body(t, r)
		if r.StatusCode != want {
			t.Errorf("%s %s is %d %s, want %d", method, path, r.StatusCode, text, want)
		}
		all += text
	}

	ask("GET", "", nil, http.StatusOK)
	for range 2 { // each of them sent twice
		ask("POST", "/"+id+"/test", in, http.StatusNoContent)
	}
	for range 2 {
		ask("PUT", "/"+id, in, http.StatusOK)
	}
	for range 2 {
		ask("POST", "/move", model.StartMove{FromID: "local"}, http.StatusOK)
	}
	for range 2 {
		ask("DELETE", "/move", nil, http.StatusOK)
	}
	ask("POST", "/move", model.StartMove{FromID: "local"}, http.StatusOK)
	if err := a.queue.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	ask("DELETE", "/"+id, nil, http.StatusUnprocessableEntity) // in use
	for range 2 {
		ask("POST", "/local/use", nil, http.StatusOK)
	}
	ask("DELETE", "/"+id, nil, http.StatusUnprocessableEntity) // it has files
	ask("DELETE", "/local", nil, http.StatusUnprocessableEntity)

	var list model.Storages
	a.send(cookie, "GET", storagePath, nil, &list)
	if len(list.Storages) != 2 || list.Move == nil || list.Move.Status != model.MoveStatusDone || list.Move.Moved == 0 || list.Storages[1].Files != list.Move.Moved || list.Storages[0].Files != 0 {
		t.Errorf("%+v, %+v", list, list.Move)
	}
	ask("POST", "/move", model.StartMove{FromID: id}, http.StatusOK)
	if err := a.queue.RunDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		ask("DELETE", "/"+id, nil, http.StatusOK)
	}

	for _, c := range [][2]string{{"PUT", ""}, {"DELETE", ""}, {"POST", "/test"}, {"POST", "/use"}} {
		for _, id := range []string{other.Storage, "not-an-id"} {
			ask(c[0], "/"+id+c[1], in, http.StatusNotFound)
		}
	}
	ask("POST", "/move", model.StartMove{FromID: other.Storage}, http.StatusNotFound)

	// Refused by the provider, whose answer has the secret in it, and by us.
	wrong := in
	wrong.KeyID = "TEST-OTHER"
	ask("PUT", "/"+testkit.NewID(), wrong, http.StatusUnprocessableEntity)
	wrong = in
	wrong.Bucket = "no such bucket"
	ask("PUT", "/"+testkit.NewID(), wrong, http.StatusUnprocessableEntity)
	all += body(t, a.do(call{method: "PUT", path: storagePath + "/" + testkit.NewID(), cookie: cookie, body: `{"secret":"` + at.Secret + `","bucket":1}`}))
	var jobs string
	if err := a.db.Read.QueryRow(`SELECT group_concat(payload || last_error) FROM jobs`).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	for where, text := range map[string]string{"an answer": all, "the log": a.log.String(), "a job": jobs} {
		if strings.Contains(text, at.Secret) || strings.Contains(text, "AWS4") {
			t.Errorf("the secret key is in %s", where)
		}
	}
	if strings.Contains(all, "lsewhere") {
		t.Error("another company is in an answer")
	}
}

// The old photo comes from this computer and the new one from the bucket. When the bucket stands still, a photo
// says so, and lists do not wait for it.
func TestPhotosInTwoStorages(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	cookie := a.cookie()
	mine := a.started(cookie)
	data := testkit.JPEG(t, 400, 300)
	add := func() string {
		t.Helper()
		id := testkit.NewID()
		a.send(cookie, "PUT", "/api/files/"+id, fileOf(mine, model.FileKindPhoto, "photo.jpg", data), &model.FileDetails{})
		if r := a.do(content(cookie, id, data)); r.StatusCode != http.StatusOK {
			t.Fatalf("a photo is %d", r.StatusCode)
		}
		return id
	}
	before := add()
	at := testkit.NewS3Server(t)
	a.send(cookie, "PUT", storagePath+"/"+testkit.NewID(), bucketOf(at), &model.Storages{})
	after := add()
	open := func(id string) *http.Response {
		return a.do(call{method: "GET", path: "/api/files/" + id + "/report", cookie: cookie})
	}
	for _, id := range []string{before, after} {
		if r := open(id); r.StatusCode != http.StatusOK || r.Header.Get("Content-Type") != "image/jpeg" {
			t.Errorf("a photo is %d", r.StatusCode)
		}
	}

	arrived := make(chan struct{}, 10)
	at.Break(func(string, string) testkit.S3Fault {
		arrived <- struct{}{}
		return testkit.S3Fault{Silent: true}
	})
	answered := make(chan *http.Response, 1)
	go func() { answered <- open(after) }()
	<-arrived
	if status := a.send(cookie, "GET", "/api/audits", nil, nil).StatusCode; status != http.StatusOK {
		t.Errorf("the list is %d", status)
	}
	if len(answered) > 0 {
		t.Error("the list took as long as the photo")
	}
	if r := open(before); r.StatusCode != http.StatusOK {
		t.Errorf("the photo on this computer is %d", r.StatusCode)
	}
	if e := refused(t, <-answered, http.StatusInternalServerError, "storage"); strings.Contains(e.Message, "127.0.0.1") {
		t.Errorf("message %q", e.Message)
	}
	waiting := testkit.NewID()
	a.send(cookie, "PUT", "/api/files/"+waiting, fileOf(mine, model.FileKindPhoto, "photo.jpg", data), &model.FileDetails{})
	refused(t, a.do(content(cookie, waiting, data)), http.StatusInternalServerError, "storage")
	at.Break(nil)
	if r := a.do(content(cookie, waiting, data)); r.StatusCode != http.StatusOK {
		t.Errorf("sent again it is %d", r.StatusCode)
	}
}

// printed is a finished audit with one photo on this computer and one in a bucket that lets nobody in. Its PDF is the
// status of each photo in it.
type printed struct {
	*app
	cookie, id string
	bucket     *testkit.S3Server
	crash      bool // Chrome does not work
}

func newPrinted(t *testing.T) *printed {
	t.Helper()
	p := &printed{bucket: testkit.NewS3Server(t)}
	var photos []string
	p.app = newAppWith(t, func(_ context.Context, at string) ([]byte, bool, error) {
		address, err := url.Parse(at)
		if err != nil || p.crash {
			return nil, false, errors.Join(err, errors.New("no page"))
		}
		r := p.do(call{method: "GET", path: "/api" + address.Path, header: map[string]string{"X-Print-Token": address.Fragment}})
		file := "%PDF-"
		for _, id := range photos {
			r := p.do(call{method: "GET", path: "/api" + address.Path + "/files/" + id + "/report", header: map[string]string{"X-Print-Token": r.Header.Get("X-Print-Token")}})
			file += " " + strconv.Itoa(r.StatusCode)
		}
		return []byte(file), !strings.Contains(file, "500"), nil
	})
	p.cookie = p.app.cookie()
	mine := p.started(p.cookie)
	p.id = mine.id
	data := testkit.JPEG(t, 400, 300)
	add := func() {
		t.Helper()
		id := testkit.NewID()
		p.send(p.cookie, "PUT", "/api/files/"+id, fileOf(mine, model.FileKindPhoto, "photo.jpg", data), &model.FileDetails{})
		if r := p.do(content(p.cookie, id, data)); r.StatusCode != http.StatusOK {
			t.Fatalf("a photo is %d", r.StatusCode)
		}
		photos = append(photos, id)
		mine.finish.Files[id] = model.FileState{Rev: 1, SHA256: hash(data)}
	}
	add()
	p.send(p.cookie, "PUT", storagePath+"/"+testkit.NewID(), bucketOf(p.bucket), &model.Storages{})
	add()
	p.away()
	p.send(p.cookie, "PUT", "/api/audits/"+mine.id+"/finish", mine.finish, &model.AuditReport{})
	return p
}

func (p *printed) away() {
	p.bucket.Break(func(string, string) testkit.S3Fault {
		return testkit.S3Fault{Status: http.StatusForbidden, Code: "AccessDenied"}
	})
}

// download is what a person gets who asks for the PDF.
func (p *printed) download(status int, want string) {
	p.t.Helper()
	r := p.do(call{method: "GET", path: "/api/audits/" + p.id + "/report.pdf", cookie: p.cookie})
	if text := body(p.t, r); r.StatusCode != status || want != "" && text != want {
		p.t.Errorf("the PDF is %d %q, want %d %q", r.StatusCode, text, status, want)
	}
}

// run does what is due, and then some time goes by.
func (p *printed) run(then time.Duration) {
	p.t.Helper()
	if err := p.queue.RunDue(p.t.Context()); err != nil {
		p.t.Fatal(err)
	}
	p.wait(then)
}

// A PDF waits for the photos. One that cannot be read is named in it, and the next PDF is whole again.
func TestPDFWithoutAPhoto(t *testing.T) {
	t.Parallel()
	p := newPrinted(t)
	for range 2 {
		p.run(time.Minute)
		p.download(http.StatusAccepted, "")
	}
	p.run(time.Minute)
	p.download(http.StatusOK, "%PDF- 200 500")
	p.bucket.Break(nil)
	p.download(http.StatusOK, "%PDF- 200 500") // for a few minutes
	p.wait(5 * time.Minute)
	p.download(http.StatusAccepted, "")
	p.run(time.Minute)
	p.download(http.StatusOK, "%PDF- 200 200")
	p.wait(time.Hour)
	p.download(http.StatusOK, "%PDF- 200 200")
}

// An email cannot be taken back, so it waits until its PDF has every photo.
func TestAnEmailWaitsForThePhotos(t *testing.T) {
	t.Parallel()
	waits := []time.Duration{time.Minute, 10 * time.Minute, time.Hour, 5 * time.Hour, 18 * time.Hour}
	setUp := func(t *testing.T) (*printed, *testkit.MailServer) {
		p, smtp := newPrinted(t), testkit.NewMailServer(t, model.MailSecurityNone)
		p.send(p.cookie, "PUT", "/api/connections/mail", model.SaveMailServer{MailServer: smtp.Settings()}, &model.MailConnection{})
		return p, smtp
	}
	save := func(p *printed) string {
		id := testkit.NewID()
		p.send(p.cookie, "PUT", "/api/audits/"+p.id+"/sends/"+id, model.SaveSend{
			Recipients: []model.Recipient{{Kind: model.RecipientTo, Email: "tom@northside.example"}}, Subject: "The report", Message: "Hello",
		}, &model.Send{})
		return id
	}
	expect := func(p *printed, smtp *testkit.MailServer, id string, status model.SendStatus, reason string, emails int) {
		p.t.Helper()
		var list model.SendList
		p.send(p.cookie, "GET", "/api/audits/"+p.id+"/sends", nil, &list)
		for _, send := range list.Sends {
			if send.ID == id && (send.Status != status || send.Reason != reason) {
				p.t.Errorf("%s %q, want %s %q", send.Status, send.Reason, status, reason)
			}
		}
		took := smtp.Took()
		if len(took) != emails {
			p.t.Fatalf("%d emails, want %d", len(took), emails)
		}
		for _, one := range took {
			if !strings.Contains(one.Data, base64.StdEncoding.EncodeToString([]byte("%PDF- 200 200"))) {
				p.t.Error("an email without the whole PDF")
			}
		}
		var handed int
		if err := p.db.Read.QueryRow(`SELECT count(handed_at) FROM send_recipients WHERE status <> 'sent'`).Scan(&handed); err != nil || handed != 0 {
			p.t.Errorf("%d were handed over, %v", handed, err)
		}
	}
	const reason = "A photo could not be read from the photo storage, so nothing was sent"

	t.Run("back before the last try", func(t *testing.T) {
		t.Parallel()
		p, smtp := setUp(t)
		id := save(p)
		for i, wait := range waits {
			p.run(0)
			expect(p, smtp, id, model.SendWaiting, reason+" yet.", 0)
			if i == 2 { // the third try for a person, who gets it with the gap
				p.download(http.StatusOK, "%PDF- 200 500")
			}
			p.wait(wait)
		}
		p.bucket.Break(nil)
		p.run(48 * time.Hour)
		expect(p, smtp, id, model.SendSent, "", 1)
		p.run(0)
		expect(p, smtp, id, model.SendSent, "", 1)
		p.download(http.StatusOK, "%PDF- 200 200")
	})
	t.Run("away for all tries", func(t *testing.T) {
		t.Parallel()
		p, smtp := setUp(t)
		id := save(p)
		for _, wait := range waits {
			p.run(wait)
		}
		p.run(0)
		expect(p, smtp, id, model.SendFailed, reason+".", 0)
		p.bucket.Break(nil)
		p.run(48 * time.Hour)
		expect(p, smtp, id, model.SendFailed, reason+".", 0)
		again := save(p)
		p.run(0)
		expect(p, smtp, again, model.SendSent, "", 1)
		expect(p, smtp, id, model.SendFailed, reason+".", 1)
	})
	t.Run("beside a PDF with a gap", func(t *testing.T) {
		t.Parallel()
		p, smtp := setUp(t)
		for range 3 {
			p.run(10 * time.Second)
		}
		id := save(p)
		p.run(0)
		expect(p, smtp, id, model.SendWaiting, reason+" yet.", 0)
		p.bucket.Break(nil)
		p.wait(time.Minute)
		p.download(http.StatusOK, "%PDF- 200 500")
		p.run(0)
		expect(p, smtp, id, model.SendSent, "", 1)
	})
	t.Run("after a PDF that could not be made", func(t *testing.T) {
		t.Parallel()
		p, smtp := setUp(t)
		p.crash = true
		for range 3 {
			p.run(10 * time.Second)
		}
		p.download(http.StatusServiceUnavailable, "")
		id := save(p)
		p.run(0)
		expect(p, smtp, id, model.SendFailed, "The PDF of this report could not be made, so nothing was sent.", 0)
		p.crash = false
		p.bucket.Break(nil)
		id = save(p)
		p.run(0)
		expect(p, smtp, id, model.SendSent, "", 1)
	})
}
