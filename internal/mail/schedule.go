package mail

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"audit/internal/model"
	"audit/internal/schedule"
)

// scheduleJob sends one email about planned audits.
func (s *Service) scheduleJob(ctx context.Context, raw []byte) error {
	var p schedule.MailPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	return s.sendWaiting(ctx, tried{"schedule_mails", "id", p.MailID, p.Email}, func() (sending, error) {
		about, err := s.planned.Told(ctx, p)
		if err != nil || len(about.Audits) == 0 {
			return nil, err
		}
		return func(attempt int) (*Problem, error) {
			return s.sendOne(ctx, p.CompanyID, p.MailID, p.Email, attempt, links{}, func(map[string]string) email { return s.plannedMail(about) })
		}, nil
	})
}

// plannedMail writes the email about planned audits: some that are due soon or late, or one that was given to somebody or is done.
func (s *Service) plannedMail(about schedule.Mail) email {
	first, all := about.Audits[0], len(about.Audits)+about.More
	one := all == 1
	name := cut(oneLine(first.ChecklistName), 90) + ", " + cut(oneLine(first.SiteName), 60)
	company := oneLine(about.Company)
	mail := email{at: about.At}
	var start, message string
	switch about.Kind {
	case schedule.MailBefore:
		start = "Due " + dayInWords(first.Due.Format(time.DateOnly)) + ", " + first.Due.Format("15:04")
		message = company + " reminds you of an audit that is due soon."
		if !one {
			mail.subject = count(all, "audit") + " due soon"
			message = company + " reminds you of " + count(all, "audit") + " that are due soon."
		}
	case schedule.MailHanded:
		start, message = "Audit for you", orSomebody(first.GivenBy)+" gave you this audit. It is for this day only."
	case schedule.MailLate:
		start, message = "Late", "This audit was not finished in time."
		if !one {
			mail.subject = "Late: " + count(all, "audit")
			message = count(all, "audit") + " were not finished in time."
		}
	default:
		start, message = "Done", orSomebody(first.StartedBy)+" finished this audit in time."
		if first.Late {
			start, message = "Done late", orSomebody(first.StartedBy)+" finished this audit, but late."
		}
	}
	if mail.subject == "" {
		mail.subject = start + ": " + name
	}
	if about.More > 0 {
		message += fmt.Sprintf(" These are the %d that were due first.", len(about.Audits))
		if about.Kind == schedule.MailBefore {
			message = strings.Replace(message, "that were due", "that are due", 1)
		}
	}
	mail.body.message = "Hello,\n" + message
	for _, a := range about.Audits {
		mail.body.items = append(mail.body.items, s.plannedItem(about, a, one))
	}
	var after []string
	if about.More > 0 {
		more := "There is 1 more."
		if about.More > 1 {
			more = fmt.Sprintf("There are %d more.", about.More)
		}
		after = append(after, more)
		if about.SetsUp || about.Kind == schedule.MailBefore {
			mail.body.linkText, mail.body.link = "All of them are here, after signing in:", s.origin+"/schedule"
		}
	}
	if mail.body.items[0].Link != "" && about.More == 0 {
		after = append(after, "The app asks you to sign in when you open "+these(one, "the link", "a link")+".")
	}
	if about.Kind == schedule.MailLate || about.Kind == schedule.MailDone {
		after = append(after, "You get this because your address is in the schedule of "+these(one, "this audit", "these audits")+".")
	}
	mail.body.after = strings.Join(after, "\n")
	return mail
}

func (s *Service) plannedItem(about schedule.Mail, a schedule.MailAudit, one bool) item {
	out := item{Title: oneLine(a.ChecklistName) + ", " + oneLine(a.SiteName)}
	add := func(line string) { out.Lines = append(out.Lines, line) }
	if title := oneLine(a.Title); title != oneLine(a.ChecklistName) {
		add("Schedule: " + title)
	}
	there := ""
	if a.Elsewhere {
		there = ", on the clocks at the site"
	}
	due := inWords(a.Due) + there
	switch about.Kind {
	case schedule.MailBefore, schedule.MailHanded:
		if a.Opens.After(about.At) {
			add("Start: from " + inWords(a.Opens))
		}
		add("Due: " + due)
		if a.Locks {
			add("Nobody can start it after that.")
		}
		if text := strings.TrimSpace(lines(a.Description)); text != "" {
			if !one {
				text = cut(oneLine(text), 200)
			}
			out.Lines = append(out.Lines, strings.Split(text, "\n")...)
		}
		out.Link, out.LinkName = s.origin+"/start/"+a.ID, "Open this audit"
	case schedule.MailLate:
		add("It was due: " + due)
		switch {
		case a.State == model.OccurrenceStarted:
			add(orSomebody(a.StartedBy) + " started it and has not finished it.")
		case a.Locks:
			add("Nobody started it, and it cannot be started any more.")
		default:
			add("Nobody has started it yet.")
		}
		if a.SetsUp {
			out.Link, out.LinkName = s.origin+"/schedule?week="+mondayOf(a.Day)+"&open="+a.ID, "Open this audit in the schedule"
		}
	default:
		add("Finished: " + inWords(a.Finished))
		add("It was due: " + due)
		if a.ToldLate && !a.Late {
			add("The phone sent it only at " + inWords(a.Arrived) + ". That is why an email said before that it was late.")
		}
		if a.AuditID != "" {
			out.Link, out.LinkName = s.origin+"/audits/"+a.AuditID+"/report", "Open the report"
		}
	}
	return out
}

func orSomebody(name string) string {
	if name = oneLine(name); name == "" {
		return "Somebody"
	}
	return name
}

// inWords is a day with the time, on the clocks that the time has with it.
func inWords(at time.Time) string {
	return dayInWords(at.Format(time.DateOnly)) + ", " + at.Format("15:04")
}

func mondayOf(date string) string {
	on, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return ""
	}
	return on.AddDate(0, 0, -(int(on.Weekday())+6)%7).Format(time.DateOnly)
}
