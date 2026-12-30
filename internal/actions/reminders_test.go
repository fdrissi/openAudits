package actions_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"audit/internal/actions"
	"audit/internal/audits"
	"audit/internal/model"
	"audit/internal/testkit"
)

func (k *kit) ask(ids ...string) model.ReminderQuestion {
	k.t.Helper()
	got, err := k.actions.Ask(k.t.Context(), k.amara, ids)
	if err != nil {
		k.t.Fatal(err)
	}
	return got
}

func (k *kit) remind(again bool, ids ...string) model.ReminderSize {
	k.t.Helper()
	got, err := k.actions.Remind(k.t.Context(), k.amara, testkit.NewID(), model.ReminderSend{Actions: ids, Again: again, Seen: k.ask(ids...).Seen})
	if err != nil {
		k.t.Fatal(err)
	}
	return got
}

func size(people, actions int) model.ReminderSize {
	return model.ReminderSize{People: people, Actions: actions}
}

func TestWhatCanBeRemindedOf(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	started, closed, waits := k.copyOf(k.tomHas, "in_progress", true), k.copyOf(k.tomHas, "closed", true), k.copyOf(k.outsideHas, "waiting", true)
	left := k.copyOf(k.tomHas, "open", true)
	k.exec(`UPDATE actions SET fixer_user_id = ? WHERE id = ?`, k.joel.ID, left)
	k.exec(`UPDATE users SET disabled_at = '2027-01-10T00:00:00Z' WHERE id = ?`, k.joel.ID)
	elsewhere := k.count(`SELECT count(*) FROM actions WHERE company_id <> '` + k.company + `'`)
	all := []string{k.tomHas, k.tomHas, k.outsideHas, started, closed, waits, left, testkit.NewID()}

	want := model.ReminderQuestion{New: size(2, 3), All: size(2, 3), Closed: 1, Waiting: 1, NoAddress: 1, Gone: 1}
	if got := k.ask(all...); got != want {
		t.Errorf("the question is %+v, want %+v", got, want)
	}
	if n := k.count(`SELECT count(*) FROM reminders`) + k.count(`SELECT count(*) FROM jobs WHERE kind = 'reminder-mail'`); n != 0 {
		t.Errorf("asking wrote %d rows", n)
	}
	if got := k.remind(false, all...); got != size(2, 3) {
		t.Errorf("reminded %+v", got)
	}
	if n := k.count(`SELECT count(*) FROM jobs WHERE kind = 'reminder-mail'`); n != 2 {
		t.Errorf("%d jobs for 2 people", n)
	}
	// A reminder is not a step: a fix that is on its way from a phone still fits.
	if k.events(k.tomHas) != 1 || k.count(`SELECT rev FROM actions WHERE id = '`+k.tomHas+`'`) != 1 {
		t.Error("the reminder changed the action")
	}
	if elsewhere != k.count(`SELECT count(*) FROM actions WHERE company_id <> '`+k.company+`'`) {
		t.Error("another company changed")
	}
	for _, ids := range [][]string{nil, make([]string, actions.MaxChosen+1)} {
		if _, err := k.actions.Ask(t.Context(), k.amara, ids); field(t, err, "actions") == "" {
			t.Errorf("%d actions are taken", len(ids))
		}
	}
}

func TestRemindersOnlyFromWhoMayApprove(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	ids := []string{k.tomHas}
	for name, who := range map[string]actions.Who{"Tom": k.tom, "Priya": k.priya, "Joel": k.joel, "a link": k.byLink} {
		_, asked := k.actions.Ask(t.Context(), who, ids)
		_, sent := k.actions.Remind(t.Context(), who, testkit.NewID(), model.ReminderSend{Actions: ids})
		_, listed := k.actions.OpenOnes(t.Context(), who, actions.Filter{Tab: model.ActionTabAll})
		for _, err := range []error{asked, sent, listed} {
			if !errors.Is(err, actions.ErrNotAllowed) {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	// The owner of another company finds nothing to remind of, and not the reminder of this one.
	foreign := k.stranger()
	k.scan(`SELECT company_id FROM users WHERE id = '`+k.other.Person+`'`, &foreign.CompanyID)
	if got, err := k.actions.Ask(t.Context(), foreign, ids); err != nil || got.Gone != 1 || got.All != size(0, 0) {
		t.Errorf("%+v, %v", got, err)
	}
	id := testkit.NewID()
	if _, err := k.actions.Remind(t.Context(), k.amara, id, model.ReminderSend{Actions: ids}); err != nil {
		t.Fatal(err)
	}
	if _, err := k.actions.Remind(t.Context(), foreign, id, model.ReminderSend{Actions: ids}); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("another company gets the reminder: %v", err)
	}
	if _, err := k.actions.Remind(t.Context(), k.amara, "x", model.ReminderSend{Actions: ids}); !errors.Is(err, audits.ErrNotFound) {
		t.Errorf("an id that is none: %v", err)
	}
}

func TestOneReminderForOnePress(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	ids := []string{k.tomHas, k.outsideHas}
	in := model.ReminderSend{Actions: ids, Seen: k.ask(ids...).Seen}
	// The same press several times, and one of another window that asked at the same moment.
	press, other := testkit.NewID(), testkit.NewID()
	var all sync.WaitGroup
	results := make([]model.ReminderSize, 8)
	for i := range results {
		all.Go(func() {
			id := press
			if i%4 == 3 {
				id = other
			}
			send := in
			send.Again = i%2 == 1
			got, err := k.actions.Remind(t.Context(), k.amara, id, send)
			if err != nil {
				t.Error(err)
			}
			results[i] = got
		})
	}
	all.Wait()
	if n := k.count(`SELECT count(*) FROM reminder_mails`); n != 2 {
		t.Errorf("%d emails for 2 people", n)
	}
	if a, b := results[0], results[3]; !(a == size(2, 2) && b == size(0, 0) || a == size(0, 0) && b == size(2, 2)) || a != results[1] || b != results[7] {
		t.Errorf("the answers are %+v", results)
	}
}

// While the reminders wait to write, somebody closes one action, gives another one away and archives the audit of a third.
func TestWhatChangesWhileAReminderIsChosen(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	closed, moved, gone, late := k.copyOf(k.tomHas, "open", true), k.copyOf(k.tomHas, "open", true), k.copyOf(k.tomHas, "open", true), k.copyOf(k.tomHas, "open", true)
	ids := []string{k.tomHas, k.outsideHas, closed, moved, gone}
	seen := k.ask(ids...).Seen
	writing, err := k.db.Write.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writing.Rollback()
	press := testkit.NewID()
	sends := []struct {
		id  string
		ids []string
		got model.ReminderSize
	}{{id: press, ids: ids}, {id: press, ids: ids}, {id: testkit.NewID(), ids: ids}, {id: testkit.NewID(), ids: []string{closed, moved}}}
	before := k.db.Write.Stats().WaitCount
	var all sync.WaitGroup
	for i := range sends {
		s := &sends[i]
		all.Go(func() {
			var err error
			if s.got, err = k.actions.Remind(t.Context(), k.amara, s.id, model.ReminderSend{Actions: s.ids, Seen: seen, Again: true}); err != nil {
				t.Error(err)
			}
		})
	}
	// Each of them has chosen by now, and has nothing written yet.
	for k.db.Write.Stats().WaitCount < before+int64(len(sends)) {
		if t.Failed() {
			t.FailNow()
		}
		time.Sleep(time.Millisecond)
	}
	for _, change := range []struct {
		query string
		args  []any
	}{
		{`UPDATE actions SET status = 'closed' WHERE id = ?`, []any{closed}},
		{`UPDATE actions SET fixer_user_id = ? WHERE id = ?`, []any{k.joel.ID, moved}},
		{`UPDATE actions SET archived_at = given_at WHERE id = ?`, []any{gone}},
	} {
		if _, err := writing.ExecContext(t.Context(), change.query, change.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := writing.Commit(); err != nil {
		t.Fatal(err)
	}
	all.Wait()

	if a, b := sends[0].got, sends[2].got; a != sends[1].got || !(a == size(2, 2) && b == size(0, 0) || a == size(0, 0) && b == size(2, 2)) || sends[3].got != size(0, 0) {
		t.Errorf("the answers are %+v", sends)
	}
	counts := func() string {
		return fmt.Sprint(k.count(`SELECT count(*) FROM reminders`), k.count(`SELECT count(*) FROM reminder_mails`), k.count(`SELECT count(*) FROM reminder_actions`), k.count(`SELECT count(*) FROM jobs WHERE kind = 'reminder-mail'`))
	}
	if got := counts(); got != "1 2 2 2" {
		t.Errorf("reminders, emails, actions and jobs: %s", got)
	}

	// All of it or nothing.
	k.exec(`CREATE TRIGGER full BEFORE INSERT ON reminder_actions WHEN NEW.action_id = '` + late + `' BEGIN SELECT RAISE(ABORT, 'full'); END`)
	in, id := model.ReminderSend{Actions: []string{k.tomHas, k.outsideHas, late}, Again: true, Seen: k.ask(late).Seen}, testkit.NewID()
	if _, err := k.actions.Remind(t.Context(), k.amara, id, in); err == nil || counts() != "1 2 2 2" {
		t.Errorf("after one that failed: %v, %s", err, counts())
	}
	k.exec(`DROP TRIGGER full`)
	if got, err := k.actions.Remind(t.Context(), k.amara, id, in); err != nil || got != size(2, 3) {
		t.Errorf("the same press after it failed: %+v, %v", got, err)
	}
}

func TestAReminderWithNobodyLeft(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	waits := k.copyOf(k.tomHas, "waiting", true)
	send := func(id string) model.ReminderSize {
		t.Helper()
		got, err := k.actions.Remind(t.Context(), k.amara, id, model.ReminderSend{Actions: []string{waits}})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	press := testkit.NewID()
	if got := send(press); got != size(0, 0) {
		t.Errorf("reminded %+v", got)
	}
	if n := k.count(`SELECT count(*) FROM reminders`); n != 0 {
		t.Errorf("%d reminders about nothing", n)
	}
	k.exec(`UPDATE actions SET status = 'open' WHERE id = ?`, waits)
	if got := send(press); got != size(0, 0) {
		t.Errorf("the same press once more: %+v", got)
	}
	if got := send(testkit.NewID()); got != size(1, 1) {
		t.Errorf("a new press: %+v", got)
	}
}

func TestTheSameActionOnceADay(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	k.exec(`UPDATE sites SET time_zone = 'Pacific/Auckland'`) // 13 hours ahead, so that its midnight is at 11:00
	k.now = time.Date(2027, 1, 12, 10, 50, 0, 0, time.UTC)
	k.remind(false, k.tomHas)
	third := k.copyOf(k.tomHas, "open", true)

	k.now = k.now.Add(5 * time.Minute)
	if got := k.ask(k.tomHas, third, k.outsideHas); got.New != size(2, 2) || got.All != size(2, 3) {
		t.Errorf("five minutes later: %+v", got)
	}
	if got := k.remind(false, k.tomHas, third); got != size(1, 1) {
		t.Errorf("without the second question: %+v", got)
	}
	if got := k.remind(false, k.tomHas, third); got != size(0, 0) {
		t.Errorf("everybody had one today: %+v", got)
	}
	if got := k.remind(true, k.tomHas, third); got != size(1, 2) {
		t.Errorf("after the second question: %+v", got)
	}
	// Somebody else has it now, and they had no reminder.
	k.exec(`UPDATE actions SET fixer_user_id = ? WHERE id = ?`, k.joel.ID, third)
	if got := k.ask(k.tomHas, third); got.New != size(1, 1) {
		t.Errorf("with a new fixer: %+v", got)
	}
	// An email that did not leave is no reminder.
	k.exec(`UPDATE reminder_mails SET status = 'failed'`)
	if got := k.ask(k.tomHas); got.New != size(1, 1) {
		t.Errorf("after a failed one: %+v", got)
	}
	k.exec(`UPDATE reminder_mails SET status = 'sent'`)
	if got := k.ask(k.tomHas); got.New != size(0, 0) {
		t.Errorf("after a sent one: %+v", got)
	}
	k.now = k.now.Add(6 * time.Minute)
	if got := k.ask(k.tomHas); got.New != size(1, 1) {
		t.Errorf("on the next day at the site: %+v", got)
	}
}

func TestWhatAReminderSaysWhenItRuns(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	id := testkit.NewID()
	ids := []string{k.tomHas, k.outsideHas}
	for range 24 {
		ids = append(ids, k.copyOf(k.tomHas, "open", false))
	}
	if _, err := k.actions.Remind(t.Context(), k.amara, id, model.ReminderSend{Actions: ids}); err != nil {
		t.Fatal(err)
	}
	says := func(email string) string {
		t.Helper()
		got, err := k.actions.Reminded(t.Context(), actions.ReminderPayload{CompanyID: k.company, ReminderID: id, Email: email})
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range got.Actions {
			if a.Link != (email == outside) || a.Late != 3 {
				t.Errorf("%s: %+v", email, a)
			}
		}
		if !slices.IsSortedFunc(got.Actions, func(a, b actions.ToFix) int { return strings.Compare(a.DueDate, b.DueDate) }) {
			t.Error("not by due date")
		}
		return fmt.Sprintf("%d and %d", len(got.Actions), got.More)
	}
	k.now = time.Date(2027, 1, 17, 12, 0, 0, 0, time.UTC)
	if got := says(k.tom.Email); got != "20 and 5" {
		t.Error(got)
	}
	k.take(k.tom, k.tomHas, model.ActionStepFixed, func(c *model.ActionChange) { c.Date = "2027-01-12" })
	k.exec(`UPDATE actions SET fixer_user_id = ? WHERE id = ?`, k.joel.ID, ids[2])
	if got := says(k.tom.Email); got != "20 and 3" {
		t.Error("one closed and one with somebody else:", got)
	}
	if got := says(k.joel.Email); got != "0 and 0" {
		t.Error("Joel was not reminded:", got)
	}
	if got := says(outside); got != "1 and 0" {
		t.Error(got)
	}
	k.exec(`UPDATE users SET is_owner = 0 WHERE id = ?`, k.amara.ID)
	if got := says(outside); got != "0 and 0" {
		t.Error("from somebody who may not do it any more:", got)
	}
}

func TestTheOwnerSeesTheLastReminder(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	shown := func(who actions.Who) string {
		t.Helper()
		got, err := k.actions.Get(t.Context(), who, k.tomHas)
		if err != nil {
			t.Fatal(err)
		}
		return got.RemindedAt + "|" + got.EmailProblem
	}
	if got := shown(k.amara); got != "|" {
		t.Error(got)
	}
	k.now = k.now.Add(time.Hour)
	k.remind(false, k.tomHas)
	at := k.now
	if got := shown(k.amara); !strings.HasPrefix(got, at.UTC().Format("2006-01-02T15:04")) || !strings.HasSuffix(got, "|") {
		t.Error(got)
	}
	if got := shown(k.tom); got != "|" {
		t.Error("Tom sees", got)
	}
	k.exec(`UPDATE reminder_mails SET status = 'failed', last_error = 'No such mailbox.'`)
	if got := shown(k.amara); got != "|No such mailbox." {
		t.Error(got)
	}
}

func TestChoosingEveryOpenAction(t *testing.T) {
	t.Parallel()
	k := newKit(t)
	started := k.copyOf(k.tomHas, "in_progress", true)
	k.copyOf(k.tomHas, "closed", true)
	k.copyOf(k.tomHas, "waiting", true)
	for name, c := range map[string]struct {
		filter actions.Filter
		want   []string
	}{
		"all":     {actions.Filter{Tab: model.ActionTabAll}, []string{k.tomHas, k.outsideHas, started}},
		"Tom":     {actions.Filter{Tab: model.ActionTabOpen, Fixer: k.tom.ID}, []string{k.tomHas, started}},
		"waiting": {actions.Filter{Tab: model.ActionTabWaiting}, nil},
	} {
		got, err := k.actions.OpenOnes(t.Context(), k.amara, c.filter)
		slices.Sort(got)
		slices.Sort(c.want)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}
