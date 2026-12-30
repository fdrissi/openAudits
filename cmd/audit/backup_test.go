package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/seed"
	"audit/internal/testkit"
)

// visitor uses an app that runs as a program of its own.
type visitor struct {
	*testing.T
	at   string
	http http.Client
}

// visit starts the app on a data folder and signs the owner in.
func visit(t *testing.T, dir string) *visitor {
	t.Helper()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	free.Close()
	var said bytes.Buffer // read only after the app has ended
	app := exec.Command(os.Args[0])
	app.Dir = t.TempDir() // there is no .env here
	app.Env = append(os.Environ(), asApp+"=1", "ADDR="+addr, "APP_URL=http://"+addr, "APP_SECRET=a secret for tests that is long enough", "DATA_DIR="+dir, "CHROME_PATH=none")
	app.Stderr = &said
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Process.Kill(); app.Wait() })
	jar, _ := cookiejar.New(nil)
	v := &visitor{T: t, at: "http://" + addr, http: http.Client{Jar: jar, Timeout: 20 * time.Second}}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if conn, err := net.Dial("tcp", addr); err == nil {
			conn.Close()
			break
		}
		if time.Now().After(deadline) {
			app.Process.Kill()
			app.Wait()
			t.Fatalf("the app did not start\n%s", said.String())
		}
	}
	v.send("POST", "/api/session", model.SignIn{Email: seed.OwnerEmail, Password: testkit.Password}, nil)
	return v
}

// ask returns the answer, or an error for anything but a 2xx.
func (v *visitor) ask(method, path string, body []byte) ([]byte, error) {
	request, err := http.NewRequest(method, v.at+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(body)
	request.Header.Set("X-Content-Sha256", hex.EncodeToString(sum[:]))
	request.Header.Set("Origin", v.at)
	response, err := v.http.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	got, err := io.ReadAll(response.Body)
	if err == nil && response.StatusCode/100 != 2 {
		err = fmt.Errorf("%s %s: %d %s", method, path, response.StatusCode, got)
	}
	return got, err
}

func (v *visitor) send(method, path string, body, into any) {
	v.Helper()
	sent, err := json.Marshal(body)
	if err != nil {
		v.Fatal(err)
	}
	got, err := v.ask(method, path, sent)
	if err == nil && into != nil {
		err = json.Unmarshal(got, into)
	}
	if err != nil {
		v.Fatal(err)
	}
}

func (v *visitor) get(path string) []byte {
	v.Helper()
	got, err := v.ask("GET", path, nil)
	if err != nil {
		v.Fatal(err)
	}
	return got
}

// A backup is made while the app runs and takes answers. The copy opens as an app of its own.
func TestBackupAndRestore(t *testing.T) {
	place := t.TempDir()
	first, second, file := filepath.Join(place, "first"), filepath.Join(place, "second"), filepath.Join(place, "backup.zip")
	database, err := db.Open(t.Context(), first)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Run(t.Context(), database, testkit.Files(t, database, first), testkit.Password, time.Now()); err != nil {
		t.Fatal(err)
	}
	var version, content, site, person string
	if err := database.Read.QueryRowContext(t.Context(),
		`SELECT v.id, v.content, s.id, u.id FROM checklists c JOIN checklist_versions v ON v.id = c.current_version_id, sites s, users u WHERE c.name = 'Fire safety' AND s.code = 'HS' AND u.is_owner`).
		Scan(&version, &content, &site, &person); err != nil {
		t.Fatal(err)
	}
	var questions model.Content
	if err := json.Unmarshal([]byte(content), &questions); err != nil {
		t.Fatal(err)
	}

	app := visit(t, first)
	at := db.Time(time.Now())
	audit := func() string {
		id := testkit.NewID()
		app.send("PUT", "/api/audits/"+id, model.AuditDetails{ChecklistVersionID: version, SiteID: site, AuditorID: person, Date: time.Now().Format(time.DateOnly), StartedAt: at, Rev: 1}, nil)
		return id
	}
	id := audit()
	finish := model.Finish{Answers: map[string]int{}, Actions: map[string]int{}, Files: map[string]model.FileState{}, FinishedAt: at, Result: model.ResultPassed, Signature: model.Signature{Name: "Amara Osei", SignedAt: at}}
	var question string
	for _, section := range questions.Sections {
		for _, group := range section.Groups {
			for _, q := range group.Questions {
				question = q.ID
				app.send("PUT", "/api/audits/"+id+"/answers/"+q.ID, model.AnswerChange{Value: q.Answers[0].ID, Rev: 1}, nil)
				finish.Answers[q.ID] = 1
			}
		}
	}
	for n := range 2 {
		photo, photoID := testkit.JPEG(t, 640+n, 480), testkit.NewID()
		sum := sha256.Sum256(photo)
		hash := hex.EncodeToString(sum[:])
		app.send("PUT", "/api/files/"+photoID, model.FileDetails{AuditID: id, QuestionID: question, Kind: model.FileKindPhoto, Name: "photo.jpg", Size: len(photo), SHA256: hash, Width: 640 + n, Height: 480, TakenAt: at, Rev: 1}, nil)
		if _, err := app.ask("PUT", "/api/files/"+photoID+"/content", photo); err != nil {
			t.Fatal(err)
		}
		finish.Files[photoID] = model.FileState{Rev: 1, SHA256: hash}
	}
	app.send("PUT", "/api/audits/"+id+"/finish", finish, nil)

	open, going := audit(), make(chan int)
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() {
		defer close(going)
		for rev := 1; ctx.Err() == nil; rev++ {
			body, _ := json.Marshal(model.AnswerChange{Comment: fmt.Sprint("note ", rev), Rev: rev})
			if _, err := app.ask("PUT", "/api/audits/"+open+"/answers/"+question, body); err != nil {
				ended <- err
				return
			}
			select {
			case going <- rev:
			default:
			}
		}
		ended <- nil
	}()
	for rev := range going {
		if rev > 20 {
			break
		}
	}
	before := <-going
	t.Setenv("DATA_DIR", first)
	if err := run(t.Context(), []string{"backup", file}); err != nil {
		t.Fatal(err)
	}
	after := <-going
	stop()
	for range going {
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if after <= before {
		t.Errorf("no answer was taken while the backup was made: %d, then %d", before, after)
	}

	t.Setenv("DATA_DIR", second)
	if err := run(t.Context(), []string{"restore", file}); err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), []string{"restore", file}); err == nil || !strings.Contains(err.Error(), "is not empty") {
		t.Errorf("a second time: %v", err)
	}
	copied := visit(t, second)
	want, got := app.get("/api/audits/"+id), copied.get("/api/audits/"+id)
	if !bytes.Equal(got, want) {
		t.Errorf("the report is\n%s\nand was\n%s", got, want)
	}
	var report model.AuditReport
	if err := json.Unmarshal(got, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Files) != 2 {
		t.Errorf("the report has %d photos", len(report.Files))
	}
	for _, photo := range report.Files {
		for _, size := range []string{"full", "report", "thumb"} {
			path := "/api/files/" + photo.ID + "/" + size
			if a, b := app.get(path), copied.get(path); len(a) == 0 || !bytes.Equal(a, b) {
				t.Errorf("%s of a photo: %d bytes, and it was %d", size, len(b), len(a))
			}
		}
	}
	var rev int
	restored, err := db.Open(t.Context(), second)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err := restored.Read.QueryRowContext(t.Context(), `SELECT rev FROM answers WHERE audit_id = ? AND question_id = ?`, open, question).Scan(&rev); err != nil {
		t.Fatal(err)
	}
	if rev < before || rev > after+1 {
		t.Errorf("the copy has change %d, and it was made between %d and %d", rev, before, after)
	}
}
