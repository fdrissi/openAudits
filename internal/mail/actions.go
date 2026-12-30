package mail

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"audit/internal/actions"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
	"audit/internal/vault"
)

// longestOne is how long one email may take on a slow line.
const longestOne = 10 * time.Minute

// tried is where it is written down how far the email to one address came.
type tried struct {
	table, key string // from this file, never from outside
	id, email  string
}

// actionJob sends one email about one step of an action to one address.
func (s *Service) actionJob(ctx context.Context, raw []byte) error {
	var p actions.MailPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	return s.sendWaiting(ctx, tried{"action_mails", "event_id", p.EventID, p.Email}, func() (sending, error) {
		about, err := s.actions.About(ctx, p)
		if err != nil || about == nil {
			return nil, err
		}
		mail := aboutAction(*about, p.Part)
		if mail.at, err = db.ParseTime(about.Event.At); err != nil {
			return nil, err
		}
		var own []string
		if about.Link {
			own = []string{p.ActionID}
		}
		return func(attempt int) (*Problem, error) {
			return s.sendOne(ctx, p.CompanyID, p.EventID, p.Email, attempt, s.actionLinks(ctx, p.Email, own), func(links map[string]string) email {
				if about.Link {
					mail.body.link = links[p.ActionID]
				} else if p.Part != actions.PartCopy {
					mail.body.linkText, mail.body.link = "The action is here, after signing in:", s.origin+"/actions/"+p.ActionID
				}
				return mail
			})
		}, nil
	})
}

// reminderJob sends one fixer the email about what they still have to fix.
func (s *Service) reminderJob(ctx context.Context, raw []byte) error {
	var p actions.ReminderPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	return s.sendWaiting(ctx, tried{"reminder_mails", "reminder_id", p.ReminderID, p.Email}, func() (sending, error) {
		about, err := s.actions.Reminded(ctx, p)
		if err != nil || len(about.Actions) == 0 {
			return nil, err
		}
		var own []string
		for _, a := range about.Actions {
			if a.Link {
				own = append(own, a.ID)
			}
		}
		return func(attempt int) (*Problem, error) {
			return s.sendOne(ctx, p.CompanyID, p.ReminderID, p.Email, attempt, s.actionLinks(ctx, p.Email, own), func(links map[string]string) email { return s.reminder(about, links) })
		}, nil
	})
}

// sending is one try to send an email.
type sending func(attempt int) (*Problem, error)

// sendWaiting sends an email that is still waiting, counts the try, and says when the next one is. prepare returns
// nil when nobody has to hear it any more.
func (s *Service) sendWaiting(ctx context.Context, row tried, prepare func() (sending, error)) error {
	where := ` WHERE ` + row.key + ` = ? AND email = ?`
	var status, last string
	var attempts int
	if err := s.db.Read.QueryRowContext(ctx, `SELECT status, attempts, last_error FROM `+row.table+where, row.id, row.email).Scan(&status, &attempts, &last); err != nil {
		return err
	}
	if status != "waiting" {
		return nil
	}
	// What came of a try is written down also when the app is stopping.
	saving := context.WithoutCancel(ctx)
	set := func(status string, attempts int, problem string) error {
		_, err := s.db.Write.ExecContext(saving, `UPDATE `+row.table+` SET status = ?, attempts = ?, last_error = ?, updated_at = ?`+where,
			status, attempts, problem, db.Time(s.now()), row.id, row.email)
		if err == nil {
			s.log.Info("one mail", "about", row.id, "status", status, "attempts", attempts)
		}
		return err
	}
	if attempts > len(waits) {
		if last == "" {
			last = "The app was stopped while it was sending."
		}
		return set("failed", attempts, last)
	}
	send, err := prepare()
	if err != nil {
		return err
	}
	if send == nil {
		return set("dropped", attempts, "")
	}
	attempts++
	if err := set("waiting", attempts, last); err != nil {
		return err
	}
	problem, err := send(attempts)
	switch {
	case err != nil:
		return err
	case problem == nil:
		return set("sent", attempts, "")
	case problem.Final || attempts > len(waits):
		return set("failed", attempts, problem.Reason)
	}
	return errors.Join(set("waiting", attempts, problem.Reason), jobs.Again{At: s.now().Add(waits[attempts-1])})
}

// actionLinks are for the actions that somebody can open only with a link of their own.
func (s *Service) actionLinks(ctx context.Context, address string, actionIDs []string) links {
	saving := context.WithoutCancel(ctx)
	return links{
		path: "/fix", of: actionIDs,
		add: func(tx *sql.Tx, actionID string) (string, error) {
			return s.actions.NewLink(saving, tx, actionID, address)
		},
		sent: func(tx *sql.Tx, actionID, token string) error { return s.actions.LinkSent(saving, tx, actionID, token) },
		drop: func(tx *sql.Tx, token string) error { return s.actions.DropLink(saving, tx, token) },
	}
}

// sendOne sends an email to one address, with the links that are only for this person.
func (s *Service) sendOne(ctx context.Context, companyID, id, address string, attempt int, own links, write func(links map[string]string) email) (*Problem, error) {
	saving := context.WithoutCancel(ctx)
	to, err := s.server(ctx, companyID)
	if errors.Is(err, vault.ErrLost) {
		s.log.Error("one mail", "about", id, "error", err)
		return &Problem{Reason: "The saved password of the mail server cannot be read. Enter the password again under Connections."}, nil
	}
	if err != nil {
		return nil, err
	}
	var open *line
	var from model.MailServer
	if to != nil {
		from = to.MailServer
		var problem *Problem
		if open, problem = s.dial(ctx, *to); problem != nil {
			return problem, nil
		}
		defer open.close()
	} else if from, err = s.nobody(ctx, companyID); err != nil {
		return nil, err
	}

	made, tokens, secrets := map[string]string{}, map[string]string{}, []string{}
	if len(own.of) > 0 {
		if err := s.db.Tx(saving, func(tx *sql.Tx) error {
			for _, of := range own.of {
				token, err := own.add(tx, of)
				if err != nil {
					return err
				}
				tokens[of], made[of] = token, s.origin+own.path+"#"+token
				secrets = append(secrets, token)
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	mail := write(made)
	mail.from, mail.to = from, []string{address}
	// Each try has links of its own. With one id for all of them, a mailbox could keep the first and hide the
	// last, whose links live on.
	mail.id = messageID(fmt.Sprintf("%s %d", id, attempt), address, from.FromAddress)
	problem, err := s.handOver(open, mail, id, secrets)
	if len(own.of) > 0 && err == nil && (problem == nil || !problem.Maybe) {
		err = s.db.Tx(saving, func(tx *sql.Tx) error {
			for of, token := range tokens {
				if problem != nil {
					err = own.drop(tx, token)
				} else {
					err = own.sent(tx, of, token)
				}
				if err != nil {
					return err
				}
			}
			return nil
		})
	}
	return problem, err
}

func (s *Service) handOver(open *line, mail email, id string, secrets []string) (*Problem, error) {
	content, err := mail.write()
	if err != nil {
		return nil, err
	}
	if open == nil {
		if err := keep(s.dir, mail.id, content); err != nil {
			s.log.Error("one mail", "about", id, "error", err)
			return &Problem{Reason: "The email could not be saved as a file on the server."}, nil
		}
		return nil, nil
	}
	problems, _ := open.send(mail.from.FromAddress, mail.to, content, append(append(secrets, sayings(mail.body.text())...), sayings(mail.subject)...))
	return problems[mail.to[0]], nil
}

// reminder writes the email about what one fixer still has to fix.
func (s *Service) reminder(about actions.Reminded, links map[string]string) email {
	one := len(about.Actions)+about.More == 1
	mail := email{at: about.At}
	late, outside := 0, false
	for _, a := range about.Actions {
		link := links[a.ID]
		if link == "" {
			link = s.origin + "/actions/" + a.ID
		}
		outside = outside || a.Link
		due := "Due: " + dayInWords(a.DueDate)
		if a.Late > 0 {
			late++
			due += ", " + count(a.Late, "day") + " late"
		}
		// With many actions in one email each of them is short. The page of the action has the whole text.
		text := strings.TrimSpace(lines(a.Text))
		if !one {
			text = cut(oneLine(text), 200)
		}
		mail.body.items = append(mail.body.items, item{
			Title: oneLine(a.Question) + ", " + oneLine(a.SiteName),
			Lines: append(strings.Split("What to do: "+text, "\n"), due, "Priority: "+oneLine(a.PriorityName)),
			Link:  link, LinkName: "Open this action",
		})
	}
	company := oneLine(about.Company)
	if one {
		a := about.Actions[0]
		mail.subject = "Reminder: " + cut(oneLine(a.Question), 90) + ", " + cut(oneLine(a.SiteName), 60)
		mail.body.message = "Hello,\n" + company + " reminds you of an action that you still have to fix."
	} else {
		all := count(len(about.Actions)+about.More, "open action")
		mail.subject = "Reminder: " + all
		mail.body.message = "Hello,\n" + company + " reminds you of " + all + " that you still have to fix."
		switch {
		case about.More > 0:
			mail.body.message += fmt.Sprintf(" These are the %d that are due first.", len(about.Actions))
		case late == len(about.Actions):
			mail.body.message += " All of them are late."
		case late == 1:
			mail.body.message += " One of them is late."
		case late > 1:
			mail.body.message += fmt.Sprintf(" %d of them are late.", late)
		}
	}
	var after []string
	if about.More > 0 {
		more := "There is 1 more."
		if about.More > 1 {
			more = fmt.Sprintf("There are %d more.", about.More)
		}
		if outside {
			after = append(after, more+" You find the links in the emails that you got about them before.")
		} else {
			after = append(after, more)
			mail.body.linkText, mail.body.link = "All your actions are here, after signing in:", s.origin+"/actions"
		}
	}
	switch {
	case !outside && about.More == 0:
		after = append(after, "The app asks you to sign in when you open "+these(one, "the link", "a link")+".")
	case outside:
		after = append(after, these(one, "The link is", "The links are")+" only for you, so please do not pass "+these(one, "it", "them")+" on.")
	}
	mail.body.after = strings.Join(after, "\n")
	return mail
}

func these(one bool, single, several string) string {
	if one {
		return single
	}
	return several
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

// aboutAction writes the email about a step for one person.
func aboutAction(about actions.About, part actions.Part) email {
	a, e := about.Action, about.Event
	who := oneLine(e.Who)
	if who == "" {
		who = "Somebody"
	}
	title := cut(oneLine(a.Question), 90)
	var start, first, next string
	due := true // whether the due date still matters
	switch e.What {
	case model.ActionStepGiven, model.ActionStepFixer:
		start, first = "Action for you", who+" gave you an action at [site]."
	case model.ActionStepNewLink:
		start, first = "New link", who+" sent you a new link to your action at [site]. The links from before end in 7 days."
	case model.ActionStepSendBack:
		start, first = "Not done yet", who+" looked at the fix at [site] and sent the action back."
	case model.ActionStepOpenAgain:
		start, first = "Open again", who+" opened this action at [site] again."
	case model.ActionStepAnswerTime, model.ActionStepChangeDate:
		due = false
		switch e.Answer {
		case model.TimeAnswerYes:
			start, first = "More time", who+" agreed to more time for the action at [site]. It is due "+dayInWords(e.Date)+" now."
		case model.TimeAnswerOther:
			start, first = "New due date", who+" gave the action at [site] another date than the one asked for. It is due "+dayInWords(e.Date)+" now."
		case "":
			start, first = "New due date", who+" changed the due date of the action at [site]. It is due "+dayInWords(e.Date)+" now."
		default:
			start, first = "No more time", who+" did not agree to more time for the action at [site]. It stays due "+dayInWords(e.Date)+"."
		}
	case model.ActionStepApprove:
		due = false
		start, first = "Closed", who+" approved the fix at [site]. The action is closed."
	case model.ActionStepAskTime:
		due = false
		start, first = "More time asked for", who+" asks for more time for the action at [site], until "+dayInWords(e.Date)+". It is due "+dayInWords(a.DueDate)+" now."
		next = "Please give the time, pick another date or say no."
	default:
		due = false
		if e.Status == model.ActionStatusWaiting {
			start, first = "Waiting for approval", who+" fixed this at [site] on "+dayInWords(e.Date)+". It is waiting for your approval."
			next = "Please approve the fix, or send it back and write what still needs doing."
			break
		}
		start, first = "Closed", who+" fixed this at [site] on "+dayInWords(e.Date)+". The action is closed."
	}
	if part == actions.PartCopy {
		start, first = "Copy: "+strings.ToLower(start[:1])+start[1:], strings.Replace(strings.Replace(first, "gave you an action", "gave out an action", 1), "to your action", "to an action", 1)
	}

	var message strings.Builder
	message.WriteString("Hello,\n" + strings.ReplaceAll(first, "[site]", oneLine(a.SiteName)) + "\n")
	if text := strings.TrimSpace(lines(e.Text)); text != "" && e.What != model.ActionStepFixer {
		message.WriteString("\n" + text + "\n")
	}
	message.WriteString("\nQuestion: " + oneLine(a.Question) + "\nWhat to do: " + strings.TrimSpace(lines(a.Text)) + "\n")
	if due {
		message.WriteString("Due: " + dayInWords(a.DueDate) + "\nPriority: " + oneLine(a.PriorityName) + "\n")
	}
	if next != "" {
		message.WriteString("\n" + next + "\n")
	}
	switch part {
	case actions.PartGiver:
		message.WriteString("\nYou get this because you gave the action.")
	case actions.PartAsked:
		message.WriteString("\nYou get this because you are asked to check this fix.")
	case actions.PartCopy:
		message.WriteString("\nYou get a copy of what the fixer of this action gets.")
	}
	mail := email{subject: start + ": " + title + ", " + cut(oneLine(a.SiteName), 60), body: body{message: strings.TrimSuffix(message.String(), "\n")}}
	if about.Link {
		mail.body.linkText = "Open the action here. The link is only for you, so please do not pass it on:"
	}
	return mail
}

func dayInWords(date string) string {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return date
	}
	return day.Format("Monday 2 January 2006")
}

// cut shortens a text to a number of characters.
func cut(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return strings.TrimSpace(string(r[:most-3])) + "..."
	}
	return text
}
