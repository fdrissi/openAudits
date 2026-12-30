package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/mail"
	"audit/internal/model"
	"audit/internal/seed"
	"audit/internal/testkit"
)

// asApp turns this test program into the app, so that a test has a real process to kill.
const asApp = "AUDIT_TEST_AS_APP"

func TestMain(m *testing.M) {
	if os.Getenv(asApp) != "" {
		if err := run(context.Background(), []string{"serve"}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

// The app is killed while it mails the second of three addresses, and started again.
func TestKilledBetweenTwoAddresses(t *testing.T) {
	const secret = "a secret for tests that is long enough"
	for name, test := range map[string]struct {
		at    string // what the mail server was asked when the app was killed
		again int    // how many emails the second address gets in the end
	}{
		"before the second email was handed over": {"RCPT", 1},
		// The mail server has it, and nobody could write that down. It is the same email twice.
		"before the answer to it": {".", 2},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			database, err := db.Open(t.Context(), dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { database.Close() })
			if _, err := database.Migrate(t.Context()); err != nil {
				t.Fatal(err)
			}
			if _, err := seed.Run(t.Context(), database, testkit.Files(t, database, dir), testkit.Password, testkit.Start); err != nil {
				t.Fatal(err)
			}
			smtp := testkit.NewMailServer(t, model.MailSecurityNone)
			log := slog.New(slog.DiscardHandler)
			saved := audits.New(database, log, time.Now)
			reports, err := mail.New(mail.Options{DB: database, Audits: saved, Queue: jobs.New(database, log, time.Now), Log: log, Now: time.Now, Secret: secret, Origin: "http://127.0.0.1:8080", Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			audit := testkit.Finished(t, database)
			var company, person, checklist string
			if err := database.Read.QueryRowContext(t.Context(), `SELECT u.company_id, u.id, c.id FROM users u, checklists c WHERE u.is_owner AND c.name = 'Fire safety'`).Scan(&company, &person, &checklist); err != nil {
				t.Fatal(err)
			}
			who := testkit.Who(t, database, person)
			if _, err := reports.SaveConnection(t.Context(), company, model.SaveMailServer{MailServer: smtp.Settings()}); err != nil {
				t.Fatal(err)
			}
			if _, err := reports.SaveDelivery(t.Context(), who, checklist, model.Delivery{Subject: "x"}); err != nil {
				t.Fatal(err)
			}
			id := testkit.NewID()
			if _, err := reports.Save(t.Context(), who, audit, id, model.SaveSend{Subject: "The report", Recipients: []model.Recipient{
				{Kind: "to", Email: "one@northside.example"}, {Kind: "to", Email: "two@northside.example"}, {Kind: "to", Email: "three@northside.example"},
			}}); err != nil {
				t.Fatal(err)
			}

			var said bytes.Buffer // read only after the app has ended
			start := func() *exec.Cmd {
				app := exec.Command(os.Args[0])
				app.Dir = t.TempDir() // there is no .env here
				app.Env = append(os.Environ(), asApp+"=1", "ADDR=127.0.0.1:0", "APP_URL=http://127.0.0.1:8080", "APP_SECRET="+secret, "DATA_DIR="+dir, "CHROME_PATH=none")
				app.Stderr = &said
				if err := app.Start(); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { app.Process.Kill(); app.Wait() })
				return app
			}
			reached, killed := make(chan struct{}), make(chan struct{})
			emails := 0
			smtp.Lock()
			smtp.Answer = func(command, argument string) string {
				if command == "." {
					emails++
				}
				if emails == 2 && command == test.at || command == "RCPT" && command == test.at && strings.HasPrefix(argument, "two@") {
					close(reached)
					<-killed
					return testkit.HangUp
				}
				return ""
			}
			smtp.Unlock()
			app := start()
			select {
			case <-reached:
			case <-time.After(20 * time.Second):
				app.Process.Kill()
				app.Wait()
				t.Fatalf("the app did not get to the second address\n%s", said.String())
			}
			if err := app.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			if err := app.Wait(); err == nil || !strings.Contains(err.Error(), "killed") {
				t.Fatalf("the app ended with %v", err)
			}
			smtp.Lock()
			smtp.Answer = nil
			smtp.Unlock()
			close(killed)

			start()
			for deadline := time.Now().Add(time.Minute); state(t, database, id) != "sent"; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the rest was not sent after the second start")
				}
			}
			copies, ids := map[string]int{}, map[string]bool{}
			for _, email := range smtp.Took() {
				copies[email.To[0]]++
				_, after, _ := strings.Cut(email.Data, "Message-ID: ")
				line, _, _ := strings.Cut(after, "\n")
				ids[line] = true
			}
			if copies["one@northside.example"] != 1 || copies["two@northside.example"] != test.again || copies["three@northside.example"] != 1 {
				t.Errorf("copies: %v", copies)
			}
			if len(ids) != 3 {
				t.Errorf("the ids for three people are %v", ids)
			}
		})
	}
}

func state(t *testing.T, database *db.DB, id string) string {
	t.Helper()
	var status string
	if err := database.Read.QueryRowContext(t.Context(), `SELECT status FROM sends WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}
