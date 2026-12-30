package mail

import (
	"context"
	"encoding/json"

	"audit/internal/messages"
)

// messageJob sends one person the email about a message that they have not read or confirmed.
func (s *Service) messageJob(ctx context.Context, raw []byte) error {
	var p messages.MailPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	return s.sendWaiting(ctx, tried{"message_mails", "id", p.MailID, p.Email}, func() (sending, error) {
		about, err := s.messages.Told(ctx, p)
		if err != nil || about == nil {
			return nil, err
		}
		return func(attempt int) (*Problem, error) {
			return s.sendOne(ctx, p.CompanyID, p.MailID, p.Email, attempt, links{}, func(map[string]string) email { return s.messageMail(*about) })
		}, nil
	})
}

// messageMail writes that email. The words of the message are only in the app.
func (s *Service) messageMail(about messages.Reminder) email {
	start, still := "Please read: ", "You have not read it yet."
	if about.MustConfirm {
		start, still = "Please confirm: ", "You have not confirmed yet that you have read it."
	}
	title := oneLine(about.Title)
	return email{at: about.At, subject: start + title, body: body{
		message:  "Hello,\nthere is a message for you in the audit app of " + oneLine(about.Company) + ". " + still + "\n\n" + title,
		link:     s.origin + "/messages",
		linkText: "The message is here, after signing in:",
	}}
}
