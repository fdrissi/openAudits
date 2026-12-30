// Package schedule plans audits: which days a rule gives, when each one is due, and who does it.
package schedule

import (
	"slices"
	"time"

	"audit/internal/model"
)

// Days lists the days of a rule between two days, both included. It is the same function as daysOf in
// web/src/schedule.ts, and the cases in testdata/schedule keep the two equal.
func Days(r model.Rule, from, to string) []string {
	days := []string{}
	start, last := day(r.Start), to
	if r.Ends == model.EndsDate {
		last = min(to, r.Until)
	}
	times := 0
	for turn := 0; ; turn++ {
		first, found := inTurn(r, start, turn)
		if first.Format(time.DateOnly) > last {
			return days
		}
		for _, d := range found {
			text := d.Format(time.DateOnly)
			if text < r.Start {
				continue
			}
			if times++; text > last || r.Ends == model.EndsCount && times > r.Times {
				return days
			}
			if text >= from {
				days = append(days, text)
			}
		}
	}
}

// inTurn gives the days of one round of the rule, such as every second week, and the day the round begins on.
func inTurn(r model.Rule, start time.Time, turn int) (time.Time, []time.Time) {
	every, unit := step(r)
	switch unit {
	case model.RuleUnitDays:
		d := start.AddDate(0, 0, turn*every)
		return d, []time.Time{d}
	case model.RuleUnitWeeks:
		monday := start.AddDate(0, 0, turn*every*7-weekday(start)+1)
		var found []time.Time
		for n := 1; n <= 7; n++ {
			if slices.Contains(r.Weekdays, n) {
				found = append(found, monday.AddDate(0, 0, n-1))
			}
		}
		return monday, found
	default:
		first := time.Date(start.Year(), start.Month()+time.Month(turn*every), 1, 0, 0, 0, 0, time.UTC)
		return first, []time.Time{inMonth(r, first)}
	}
}

func inMonth(r model.Rule, first time.Time) time.Time {
	length := first.AddDate(0, 1, -1).Day()
	number := length
	switch r.MonthDay {
	case model.MonthDayNumber:
		number = min(r.Day, length)
	case model.MonthDayWeekday:
		number = 1 + (r.Weekday-weekday(first)+7)%7 + (r.Week-1)*7
		if number > length {
			number -= 7
		}
	}
	return first.AddDate(0, 0, number-1)
}

func step(r model.Rule) (int, model.RuleUnit) {
	switch r.Frequency {
	case model.FrequencyDaily:
		return 1, model.RuleUnitDays
	case model.FrequencyWeekly:
		return 1, model.RuleUnitWeeks
	case model.FrequencyMonthly:
		return 1, model.RuleUnitMonths
	case model.FrequencyQuarterly:
		return 3, model.RuleUnitMonths
	case model.FrequencyYearly:
		return 12, model.RuleUnitMonths
	default:
		return max(r.Every, 1), r.Unit
	}
}

// weekday is 1 for Monday to 7 for Sunday.
func weekday(d time.Time) int {
	return (int(d.Weekday())+6)%7 + 1
}

// day reads a day that was checked before.
func day(text string) time.Time {
	d, _ := time.Parse(time.DateOnly, text)
	return d
}

// At is the moment a clock at a place shows a time of a day. A time that is left out when the clocks go forward is
// the next one that is there, and of one that comes twice it is the first. The same as momentAt in the web client.
func At(on, clock string, zone *time.Location) time.Time {
	wanted, _ := time.Parse("2006-01-02 15:04", on+" "+clock)
	offset := func(t time.Time) time.Duration {
		_, seconds := t.In(zone).Zone()
		return time.Duration(seconds) * time.Second
	}
	// What the clocks there differ from UTC before and after any change around that day.
	early, late := wanted.Add(-offset(wanted.Add(-24*time.Hour))), wanted.Add(-offset(wanted.Add(24*time.Hour)))
	if late.Before(early) {
		early, late = late, early
	}
	for _, t := range []time.Time{early, late} {
		if t.Add(offset(t)).Equal(wanted) {
			return t
		}
	}
	change, _ := late.In(zone).ZoneBounds()
	return change.UTC()
}
