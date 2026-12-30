package actions

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"time"

	"audit/internal/access"
	"audit/internal/audits"
	"audit/internal/db"
	"audit/internal/jobs"
	"audit/internal/model"
)

const (
	// MaxChosen is about how many actions one reminder or one export can be.
	MaxChosen = 20_000
	// perMail is how many actions one email of a reminder names. It says how many more there are.
	perMail = 20
)

// ReminderJob is the kind of job that sends one fixer the email of one reminder. Its payload is a ReminderPayload.
const ReminderJob = "reminder-mail"

type ReminderPayload struct {
	CompanyID  string `json:"companyId"`
	ReminderID string `json:"reminderId"`
	Email      string `json:"email"`
}

// OpenOnes are the ids of the actions that a filter shows and somebody still has to fix, for choosing all of them.
func (s *Service) OpenOnes(ctx context.Context, who Who, filter Filter) ([]string, error) {
	if !who.mayApprove() {
		return nil, ErrNotAllowed
	}
	days, err := s.days(ctx, s.db.Read, who.CompanyID)
	if err != nil {
		return nil, err
	}
	return s.ids(ctx, who, days, filter, ` AND a.status IN ('open', 'in_progress')`)
}

// ids are those of the actions that a filter shows, as far as they fit the rest of the query.
func (s *Service) ids(ctx context.Context, who Who, days *days, filter Filter, rest string) ([]string, error) {
	seen, args := who.seen()
	where, more := filter.all(who, days)
	rows, err := s.db.Read.QueryContext(ctx, `SELECT a.id FROM actions a WHERE `+seen+where+rest+` LIMIT ?`, append(append(args, more...), MaxChosen)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// chosen is an action that can be reminded of. The last reminder is the one that its present fixer got.
type chosen struct {
	action
	last  int64 // its number, or 0
	today bool
}

// choose sorts the chosen actions into those that can be reminded of and the rest, which it counts.
func (s *Service) choose(ctx context.Context, q db.Queryer, who Who, ids []string) ([]chosen, model.ReminderQuestion, error) {
	var out model.ReminderQuestion
	if !who.mayApprove() {
		return nil, out, ErrNotAllowed
	}
	if len(ids) == 0 || len(ids) > MaxChosen {
		return nil, out, refuse("actions", "Choose between 1 and 20,000 actions.")
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, out, err
	}
	if err := q.QueryRowContext(ctx, `SELECT coalesce(max(number), 0), (SELECT count(DISTINCT value) FROM json_each(?)) FROM reminders`, string(list)).Scan(&out.Seen, &out.Gone); err != nil {
		return nil, out, err
	}
	days, err := s.days(ctx, q, who.CompanyID)
	if err != nil {
		return nil, out, err
	}
	found, err := s.read(ctx, q, who, days, ` AND a.id IN (SELECT value FROM json_each(?)) ORDER BY a.due_date, a.id`, string(list))
	if err != nil {
		return nil, out, err
	}
	out.Gone -= len(found)

	type of struct{ action, email string }
	type reminder struct {
		number int64
		at     time.Time
	}
	last := map[of]reminder{}
	rows, err := q.QueryContext(ctx,
		`SELECT r.action_id, r.email, max(n.number), r.at FROM json_each(?) l JOIN reminder_actions r ON r.action_id = l.value JOIN reminders n ON n.id = r.reminder_id
		 JOIN reminder_mails m ON m.reminder_id = r.reminder_id AND m.email = r.email WHERE m.status IN ('waiting', 'sent') GROUP BY r.action_id, r.email`, string(list))
	if err != nil {
		return nil, out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key of
		var r reminder
		var at string
		if err := rows.Scan(&key.action, &key.email, &r.number, &at); err != nil {
			return nil, out, err
		}
		if r.at, err = db.ParseTime(at); err != nil {
			return nil, out, err
		}
		last[key] = r
	}
	if err := rows.Err(); err != nil {
		return nil, out, err
	}

	now := s.now()
	var able []chosen
	people, fresh := map[string]bool{}, map[string]bool{}
	for _, a := range found {
		switch {
		case a.Status == closed:
			out.Closed++
		case a.Status == waiting:
			out.Waiting++
		case !a.reachable || a.address == "":
			out.NoAddress++
		default:
			c := chosen{action: a}
			if r, reminded := last[of{a.ID, a.address}]; reminded {
				zone := zoneOf(a.TimeZone)
				c.last, c.today = r.number, r.at.In(zone).Format(time.DateOnly) == now.In(zone).Format(time.DateOnly)
			}
			able = append(able, c)
			people[a.address] = true
			if !c.today {
				fresh[a.address] = true
				out.New.Actions++
			}
		}
	}
	out.New.People, out.All = len(fresh), model.ReminderSize{People: len(people), Actions: len(able)}
	return able, out, nil
}

// Ask says what a reminder about these actions would come to. It sends nothing.
func (s *Service) Ask(ctx context.Context, who Who, ids []string) (model.ReminderQuestion, error) {
	tx, err := s.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return model.ReminderQuestion{}, err
	}
	defer tx.Rollback()
	_, out, err := s.choose(ctx, tx, who, ids)
	return out, err
}

// Remind asks for one email for each fixer, about all of their actions among these. The same id twice is one reminder.
// It chooses while others can write, and looks again at what can have changed since when it writes.
func (s *Service) Remind(ctx context.Context, who Who, id string, in model.ReminderSend) (model.ReminderSize, error) {
	var out model.ReminderSize
	if !who.mayApprove() {
		return out, ErrNotAllowed
	}
	if !audits.ValidID(id) {
		return out, audits.ErrNotFound
	}
	fresh, number, out, err := s.toRemind(ctx, who, id, in)
	if err != nil || out.Actions > 0 {
		return out, err
	}
	if len(fresh) > 0 {
		err = s.change(ctx, who, func(tx *sql.Tx, who Who) error {
			var err error
			if out, err = reminderOf(ctx, tx, who, id); err != nil || out.Actions > 0 {
				return err
			}
			out, err = s.writeReminder(ctx, tx, who, id, fresh, number)
			return err
		})
	}
	if err == nil && out.Actions == 0 {
		s.nothing.add(who.ID+" "+id, s.now())
	}
	return out, err
}

// toRemind returns the actions of this reminder, each with the address of its fixer, and the number of the last
// reminder before it, or what came of it when it is there already.
func (s *Service) toRemind(ctx context.Context, who Who, id string, in model.ReminderSend) (map[string]string, int64, model.ReminderSize, error) {
	var none model.ReminderSize
	if s.nothing.has(who.ID + " " + id) {
		return nil, 0, none, nil
	}
	// One moment for both, so that a press sent twice never finds its own reminder as one of somebody else.
	tx, err := s.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, none, err
	}
	defer tx.Rollback()
	if there, err := reminderOf(ctx, tx, who, id); err != nil || there.Actions > 0 {
		return nil, 0, there, err
	}
	able, question, err := s.choose(ctx, tx, who, in.Actions)
	if err != nil {
		return nil, 0, none, err
	}
	fresh := map[string]string{}
	for _, a := range able {
		if a.last <= in.Seen && (!a.today || in.Again) {
			fresh[a.ID] = a.address
		}
	}
	return fresh, question.Seen, none, nil
}

// reminderOf is what came of a reminder, or nothing when there is none with this id.
func reminderOf(ctx context.Context, q db.Queryer, who Who, id string) (model.ReminderSize, error) {
	var by string
	var out model.ReminderSize
	err := q.QueryRowContext(ctx,
		`SELECT user_id, (SELECT count(*) FROM reminder_mails WHERE reminder_id = r.id), (SELECT count(*) FROM reminder_actions WHERE reminder_id = r.id) FROM reminders r WHERE id = ?`, id).
		Scan(&by, &out.People, &out.Actions)
	if err == nil && by != who.ID {
		return model.ReminderSize{}, audits.ErrNotFound
	}
	return out, ignoreNone(err)
}

// writeReminder keeps a reminder about those of these actions that nobody closed, gave to somebody else or reminded of
// since the reminder with this number. Other writes wait for it, so it takes all of them in a few statements.
func (s *Service) writeReminder(ctx context.Context, tx *sql.Tx, who Who, id string, fresh map[string]string, number int64) (model.ReminderSize, error) {
	var out model.ReminderSize
	list, err := json.Marshal(fresh)
	if err != nil {
		return out, err
	}
	// Mostly there is no newer reminder at all, and then it does not look for one of each action.
	rows, err := tx.QueryContext(ctx,
		`SELECT a.id, l.value FROM json_each(?1) l JOIN actions a ON a.id = l.key LEFT JOIN users f ON f.id = a.fixer_user_id
		 WHERE a.status IN ('open', 'in_progress') AND a.archived_at IS NULL AND f.disabled_at IS NULL AND coalesce(f.email, a.fixer_email) = l.value
		   AND NOT ((SELECT max(number) FROM reminders) > ?2 AND EXISTS (SELECT 1 FROM reminder_actions r JOIN reminders n ON n.id = r.reminder_id WHERE r.action_id = a.id AND r.email = l.value AND n.number > ?2))`, string(list), number)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	still, people := make(map[string]string, len(fresh)), map[string]bool{}
	for rows.Next() {
		var actionID, email string
		if err := rows.Scan(&actionID, &email); err != nil {
			return out, err
		}
		still[actionID] = email
		people[email] = true
	}
	if err := rows.Err(); err != nil || len(still) == 0 {
		return out, err
	}
	if list, err = json.Marshal(still); err != nil {
		return out, err
	}
	now := s.now()
	at := db.Time(now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO reminders (id, company_id, user_id, at) VALUES (?, ?, ?, ?)`, id, who.CompanyID, who.ID, at); err != nil {
		return out, err
	}
	for email := range people {
		if _, err := tx.ExecContext(ctx, `INSERT INTO reminder_mails (reminder_id, email, updated_at) VALUES (?, ?, ?)`, id, email, at); err != nil {
			return out, err
		}
		if err := jobs.Add(ctx, tx, ReminderJob, ReminderJob+":"+id+":"+email, ReminderPayload{who.CompanyID, id, email}, now); err != nil {
			return out, err
		}
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO reminder_actions (action_id, reminder_id, email, at) SELECT key, ?, value, ? FROM json_each(?)`, id, at, string(list)); err != nil {
		return out, err
	}
	return model.ReminderSize{People: len(people), Actions: len(still)}, nil
}

// presses are the reminders that nobody was left for. They are not kept in the database, but the same press sent once
// more still gets the same answer, whatever happened to the actions since. They last a day, or until the app stops.
type presses struct {
	mu sync.Mutex
	at map[string]time.Time
}

func (p *presses) has(press string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, there := p.at[press]
	return there
}

func (p *presses) add(press string, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	maps.DeleteFunc(p.at, func(_ string, at time.Time) bool { return now.Sub(at) > 24*time.Hour })
	p.at[press] = now
}

// Reminded is what the email of a reminder says to one fixer: what they still have to fix, the longest due first.
type Reminded struct {
	Actions []ToFix
	// More is how many there are besides these.
	More    int
	Company string
	At      time.Time
}

type ToFix struct {
	model.ActionRow
	// Late is how many days it is over its due date.
	Late int
	// Link says that the email needs a link of its own for it, because this person has no login.
	Link bool
}

// Reminded returns what of a reminder is still true: nothing that was closed since, or is with somebody else now.
func (s *Service) Reminded(ctx context.Context, p ReminderPayload) (Reminded, error) {
	var out Reminded
	tx, err := s.db.Read.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	who := Who{Person: access.Person{CompanyID: p.CompanyID}}
	var at, may string
	if err := tx.QueryRowContext(ctx, `SELECT u.id, u.email, `+access.Column+`, c.name, r.at FROM reminders r JOIN users u ON u.id = r.user_id JOIN companies c ON c.id = r.company_id WHERE r.id = ? AND r.company_id = ?`, p.ReminderID, p.CompanyID).
		Scan(&who.ID, &who.Email, &may, &out.Company, &at); err != nil {
		return out, err
	}
	if who.Access, err = access.Read(may); err != nil {
		return out, err
	}
	if out.At, err = db.ParseTime(at); err != nil {
		return out, err
	}
	if !who.mayApprove() {
		return out, nil
	}
	days, err := s.days(ctx, tx, who.CompanyID)
	if err != nil {
		return out, err
	}
	found, err := s.read(ctx, tx, who, days, ` AND a.status IN ('open', 'in_progress')
		AND a.id IN (SELECT r.action_id FROM reminder_actions r WHERE r.reminder_id = ? AND r.email = ?) ORDER BY a.due_date, a.id`, p.ReminderID, p.Email)
	if err != nil {
		return out, err
	}
	for _, a := range found {
		switch {
		case a.address != p.Email || !a.reachable:
		case len(out.Actions) == perMail:
			out.More++
		default:
			out.Actions = append(out.Actions, ToFix{a.ActionRow, late(a.ActionRow, s.now()), !a.login})
		}
	}
	return out, nil
}

// late is how many days an open action is over its due date at its site.
func late(a model.ActionRow, now time.Time) int {
	if a.Status != model.ActionStatusOpen && a.Status != model.ActionStatusInProgress {
		return 0
	}
	due, err := time.Parse(time.DateOnly, a.DueDate)
	if err != nil {
		return 0
	}
	today, _ := time.Parse(time.DateOnly, now.In(zoneOf(a.TimeZone)).Format(time.DateOnly))
	return max(0, int(today.Sub(due)/(24*time.Hour)))
}

// lastMail says when the fixer of an action got the last reminder, and why the last email to them did not leave.
func lastMail(ctx context.Context, q db.Queryer, a action) (reminded, problem string, err error) {
	var event, atEvent, reminder, atReminder, status sql.NullString
	err = errors.Join(
		ignoreNone(q.QueryRowContext(ctx, `SELECT m.last_error, e.at FROM action_mails m JOIN action_events e ON e.id = m.event_id WHERE e.action_id = ? AND m.email = ? ORDER BY e.rev DESC LIMIT 1`,
			a.ID, a.address).Scan(&event, &atEvent)),
		ignoreNone(q.QueryRowContext(ctx, `SELECT m.last_error, r.at, m.status FROM reminder_actions r JOIN reminders n ON n.id = r.reminder_id JOIN reminder_mails m ON m.reminder_id = r.reminder_id AND m.email = r.email
			WHERE r.action_id = ? AND r.email = ? AND m.status <> 'dropped' ORDER BY n.number DESC LIMIT 1`, a.ID, a.address).Scan(&reminder, &atReminder, &status)))
	if status.String != "failed" {
		reminded = atReminder.String
	}
	if cmp.Compare(atReminder.String, atEvent.String) > 0 {
		return reminded, reminder.String, err
	}
	return reminded, event.String, err
}

func ignoreNone(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}
