package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"audit/internal/audits"
	"audit/internal/companies"
	"audit/internal/db"
	"audit/internal/model"
	"audit/internal/validation"
	"audit/internal/vault"
)

// kindMail is the only kind of connection there is.
const kindMail = "mail"

// testIn leaves room for a last goodbye within the 30 seconds that a person waits at most.
const testIn = 24 * time.Second

var hostName = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$`)

func readConnection(ctx context.Context, q db.Queryer, companyID string) (saved *model.MailServer, secret []byte, err error) {
	var settings string
	err = q.QueryRowContext(ctx, `SELECT settings, secret FROM connections WHERE company_id = ? AND kind = ?`, companyID, kindMail).Scan(&settings, &secret)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	saved = &model.MailServer{}
	return saved, secret, json.Unmarshal([]byte(settings), saved)
}

// Connection says which mail server is saved, and whether there is a password. It never gives the password.
func (s *Service) Connection(ctx context.Context, companyID string) (model.MailConnection, error) {
	saved, secret, err := readConnection(ctx, s.db.Read, companyID)
	out := model.MailConnection{Server: saved, Password: model.PasswordNone}
	if err != nil || secret == nil {
		return out, err
	}
	out.Password = model.PasswordSaved
	if _, err := s.vault.Open(secret, companyID, kindMail); err != nil {
		out.Password = model.PasswordLost
	}
	return out, nil
}

// SaveConnection keeps a mail server. The saved password stays only while the server, the port and the user name
// do, so that nobody can have it sent to a server of their own.
func (s *Service) SaveConnection(ctx context.Context, companyID string, in model.SaveMailServer) (model.MailConnection, error) {
	in.Server, in.UserName = strings.ToLower(strings.TrimSpace(in.Server)), strings.TrimSpace(in.UserName)
	in.FromName = strings.TrimSpace(oneLine(in.FromName))
	in.FromAddress, in.ReplyTo = strings.TrimSpace(in.FromAddress), strings.TrimSpace(in.ReplyTo)
	refusal := checkServer(in)
	err := s.db.Tx(ctx, func(tx *sql.Tx) error {
		saved, secret, err := readConnection(ctx, tx, companyID)
		if err != nil {
			return err
		}
		same := saved != nil && saved.Server == in.Server && saved.Port == in.Port && saved.UserName == in.UserName
		switch {
		case in.UserName == "":
			secret = nil
			if in.Password != "" {
				refusal.add("userName", "Type the user name that goes with the password.")
			}
		case in.Password != "":
			secret = s.vault.Seal(in.Password, companyID, kindMail)
		case secret == nil:
			refusal.add("password", "Type the password.")
		case !same:
			refusal.add("password", "Type the password again, because the server, the port or the user name has changed.")
		default:
			if _, err := s.vault.Open(secret, companyID, kindMail); err != nil {
				refusal.add("password", "Enter the password again. The saved one cannot be read any more.")
			}
		}
		if len(refusal.Fields) > 0 {
			return &refusal.Refusal
		}
		settings, err := json.Marshal(in.MailServer)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO connections (company_id, kind, settings, secret, updated_at) VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT (company_id, kind) DO UPDATE SET settings = excluded.settings, secret = excluded.secret, updated_at = excluded.updated_at`,
			companyID, kindMail, string(settings), secret, db.Time(s.now()))
		return err
	})
	if err != nil {
		return model.MailConnection{}, err
	}
	return s.Connection(ctx, companyID)
}

// RemoveConnection forgets the mail server and its password. Emails that still wait become files at their next try.
func (s *Service) RemoveConnection(ctx context.Context, companyID string) (model.MailConnection, error) {
	if _, err := s.db.Write.ExecContext(ctx, `DELETE FROM connections WHERE company_id = ? AND kind = ?`, companyID, kindMail); err != nil {
		return model.MailConnection{}, err
	}
	return s.Connection(ctx, companyID)
}

// refusal gathers what is wrong, and says the first of it first.
type refusal struct{ audits.Refusal }

func (r *refusal) add(field, message string) { r.Add(field, message) }

func checkServer(in model.SaveMailServer) *refusal {
	r := &refusal{}
	loopback := in.Server == "localhost" || net.ParseIP(in.Server).IsLoopback()
	switch {
	case in.Server == "":
		r.add("server", "Type the address of the mail server.")
	case len(in.Server) > 253 || (!hostName.MatchString(in.Server) && net.ParseIP(in.Server) == nil):
		r.add("server", "Type only the address of the server, like mail.example.com.")
	}
	if in.Port < 1 || in.Port > 65535 {
		r.add("port", "Type a port from 1 to 65535.")
	}
	switch in.Security {
	case model.MailSecurityStartTLS, model.MailSecurityTLS:
	case model.MailSecurityNone:
		if !loopback {
			r.add("security", "Without encryption only a mail server on this computer can be used.")
		}
	default:
		r.add("security", "Choose how the connection is encrypted.")
	}
	if utf8.RuneCountInString(in.UserName) > 200 || strings.ContainsFunc(in.UserName, unicode.IsControl) {
		r.add("userName", "Type a user name of 200 characters or fewer.")
	}
	if utf8.RuneCountInString(in.Password) > 1000 || strings.ContainsFunc(in.Password, unicode.IsControl) {
		r.add("password", "Type a password on one line, of 1,000 characters or fewer.")
	}
	if utf8.RuneCountInString(in.FromName) > 100 {
		r.add("fromName", "Use 100 characters or fewer.")
	}
	if !validation.ValidAddress(in.FromAddress) {
		r.add("fromAddress", "Type a full email, like name@example.com.")
	}
	if in.ReplyTo != "" && !validation.ValidAddress(in.ReplyTo) {
		r.add("replyTo", "Type a full email, like name@example.com.")
	}
	return r
}

// server returns the saved mail server with its password, or nothing when emails go to files.
func (s *Service) server(ctx context.Context, companyID string) (*server, error) {
	saved, secret, err := readConnection(ctx, s.db.Read, companyID)
	if err != nil || saved == nil {
		return nil, err
	}
	to := &server{MailServer: *saved}
	if secret != nil {
		to.password, err = s.vault.Open(secret, companyID, kindMail)
	}
	return to, err
}

// nobody is who an email in a file is from. The address does not exist and cannot.
func (s *Service) nobody(ctx context.Context, companyID string) (model.MailServer, error) {
	company, err := companies.Get(ctx, s.db.Read, companyID)
	return model.MailServer{FromName: company.Name, FromAddress: "no-mail-server@audit.invalid"}, err
}

// Test sends one short email with the saved settings and says how far it got.
func (s *Service) Test(ctx context.Context, companyID, address string) (model.TestMailResult, error) {
	var out model.TestMailResult
	if !validation.ValidAddress(address) {
		r := &refusal{}
		r.add("email", "Type a full email, like name@example.com.")
		return out, &r.Refusal
	}
	ctx, cancel := context.WithTimeout(ctx, testIn)
	defer cancel()
	failed := func(p *Problem) (model.TestMailResult, error) {
		return model.TestMailResult{Message: p.Step + ": " + p.Reason}, nil
	}
	to, err := s.server(ctx, companyID)
	if errors.Is(err, vault.ErrLost) {
		return failed(&Problem{Step: stepSignIn, Reason: "The saved password cannot be read. Enter the password again."})
	}
	if err != nil {
		return out, err
	}
	company, err := companies.Get(ctx, s.db.Read, companyID)
	if err != nil {
		return out, err
	}
	mail := email{
		to: []string{address}, subject: "Test email from " + company.Name, at: s.now(),
		body: body{message: "This is a test of the email settings of " + company.Name + ".\nReports are sent the same way."},
	}
	if to == nil {
		if mail.from, err = s.nobody(ctx, companyID); err != nil {
			return out, err
		}
	} else {
		mail.from = to.MailServer
	}
	mail.id = messageID(uuid.NewString(), address, mail.from.FromAddress)
	content, err := mail.write()
	if err != nil {
		return out, err
	}
	if to == nil {
		if err := keep(s.dir, mail.id, content); err != nil {
			return out, err
		}
		return model.TestMailResult{OK: true, Message: "Saved as a file on the server. No mail server is set up, so nothing was sent."}, nil
	}
	open, problem := s.dial(ctx, *to)
	if problem != nil {
		return failed(problem)
	}
	defer open.close()
	problems, _ := open.send(mail.from.FromAddress, mail.to, content, sayings(mail.body.text()))
	if problem := problems[address]; problem != nil {
		return failed(problem)
	}
	return model.TestMailResult{OK: true, Message: "The mail server took the test email for " + address + "."}, nil
}
