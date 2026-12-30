package results

import (
	"errors"
	"time"

	"audit/internal/model"
)

// ErrNoPeriod is for days that are not a period.
var ErrNoPeriod = errors.New("there is no such period")

// PeriodsOf returns the days of the period that today is in, and those of the one before that it is compared with. With
// PeriodKindDates the days are the ones in chosen. The one before is as long, and ends on the day before the first.
func PeriodsOf(kind model.PeriodKind, chosen model.DayRange, today string) (model.Periods, error) {
	out := model.Periods{Kind: kind}
	now, err := time.Parse(time.DateOnly, today)
	if err != nil {
		return out, err
	}
	var first, last, before time.Time
	switch kind {
	case model.PeriodKindWeek:
		first = now.AddDate(0, 0, -(int(now.Weekday())+6)%7)
		last, before = first.AddDate(0, 0, 6), first.AddDate(0, 0, -7)
	case model.PeriodKindMonth:
		first = firstOf(now, now.Month())
		last, before = first.AddDate(0, 1, -1), first.AddDate(0, -1, 0)
	case model.PeriodKindQuarter:
		first = firstOf(now, now.Month()-(now.Month()-1)%3)
		last, before = first.AddDate(0, 3, -1), first.AddDate(0, -3, 0)
	case model.PeriodKindYear:
		first = firstOf(now, time.January)
		last, before = first.AddDate(1, 0, -1), first.AddDate(-1, 0, 0)
	case model.PeriodKindDates:
		var wrong error
		first, err = time.Parse(time.DateOnly, chosen.From)
		last, wrong = time.Parse(time.DateOnly, chosen.To)
		if err != nil || wrong != nil || last.Before(first) {
			return out, ErrNoPeriod
		}
		before = first.AddDate(0, 0, -(days(first, last) + 1))
	default:
		return out, ErrNoPeriod
	}
	end := first.AddDate(0, 0, -1)
	// A period that begins later has no days so far, so it stays as it is.
	if now.Before(last) && !now.Before(first) {
		out.Unfinished, last = true, now
		same := before.AddDate(0, 0, days(first, last))
		if kind != model.PeriodKindWeek && kind != model.PeriodKindDates {
			// The same day of the month, which not every month has.
			months := int(now.Month()) - int(first.Month())
			same = firstOf(before, before.Month()+time.Month(months))
			same = same.AddDate(0, 0, min(now.Day(), same.AddDate(0, 1, -1).Day())-1)
		}
		if same.Before(end) {
			end = same
		}
	}
	out.This = model.DayRange{From: first.Format(time.DateOnly), To: last.Format(time.DateOnly)}
	out.Before = model.DayRange{From: before.Format(time.DateOnly), To: end.Format(time.DateOnly)}
	return out, nil
}

func firstOf(in time.Time, month time.Month) time.Time {
	return time.Date(in.Year(), month, 1, 0, 0, 0, 0, time.UTC)
}

// days is how many days later the second one is.
func days(from, to time.Time) int { return int(to.Sub(from).Hours() / 24) }
