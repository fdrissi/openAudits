package schedule

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"audit/internal/model"
	"audit/internal/validation"
)

const (
	maxTitle    = 200
	maxCategory = 100
	maxText     = 500
	maxChosen   = 50
)

// Check says what is wrong with each field of a schedule. today is the earliest day it is at one of its sites, and
// from the day a change counts from, which a new one does not have. A start that was there before the change can be in
// the past. It is the same function as checkSchedule in web/src/schedule.ts, with the cases in testdata/schedule.
func Check(d model.ScheduleDetails, today, from, startBefore string) map[string]string {
	wrong := map[string]string{}
	add := func(field, message string) {
		if wrong[field] == "" {
			wrong[field] = message
		}
	}
	long := func(field, text string, most int) {
		if utf8.RuneCountInString(text) > most {
			add(field, "Use up to "+strconv.Itoa(most)+" characters.")
		}
	}
	if strings.TrimSpace(d.Title) == "" {
		add("title", "Type a title.")
	}
	long("title", d.Title, maxTitle)
	long("category", d.Category, maxCategory)
	long("description", d.Description, maxText)
	if d.ChecklistID == "" {
		add("checklistId", "Pick a checklist.")
	}
	if len(d.SiteIDs) == 0 {
		add("siteIds", "Pick at least one site.")
	} else if len(d.SiteIDs) > maxChosen {
		add("siteIds", "Pick 50 sites at most.")
	}
	if len(d.PeopleIDs) == 0 {
		add("peopleIds", "Pick at least one person.")
	} else if len(d.PeopleIDs) > maxChosen {
		add("peopleIds", "Pick 50 people at most.")
	}
	checkRule(d.Rule, today, startBefore, add)
	if from != "" && (!validation.ValidDate(from) || from < today) {
		add("from", "Pick today or a later date.")
	}
	if !slices.ContainsFunc([]string{"frequency", "every", "weekdays", "monthDay", "day", "week", "start", "times", "until", "from"}, func(field string) bool { return wrong[field] != "" }) &&
		firstDay(d.Rule, max(d.Rule.Start, from)) == "" {
		add("rule", "These choices give no day at all. Look at the days, the start date and the end.")
	}
	if d.StartTime != "" && !validTime(d.StartTime) {
		add("startTime", "Type a time such as 07:30.")
	}
	if !validTime(d.FinishBy) {
		add("finishBy", "Pick a time.")
	} else if d.StartTime != "" && d.FinishBy <= d.StartTime {
		add("finishBy", "Finish after the start time.")
	}
	if d.Warns && (d.WarnNumber < 1 || d.WarnNumber > 99 || d.WarnUnit != model.WarnUnitHours && d.WarnUnit != model.WarnUnitDays) {
		add("warnNumber", "Type a number from 1 to 99.")
	}
	if d.Notifies {
		if d.Notify == "" {
			add("notify", "Type an email address.")
		} else if !validation.ValidAddress(d.Notify) {
			add("notify", "Check this email address.")
		}
	}
	if d.Early {
		if d.EarlyDays == 0 && d.EarlyHours == 0 {
			add("early", "Type how many days or hours.")
		} else if d.EarlyDays < 0 || d.EarlyDays > 30 || d.EarlyHours < 0 || d.EarlyHours > 23 {
			add("early", "Use up to 30 days and 23 hours.")
		}
	}
	return wrong
}

func checkRule(r model.Rule, today, startBefore string, add func(field, message string)) {
	switch r.Frequency {
	case model.FrequencyDaily, model.FrequencyWeekly, model.FrequencyMonthly, model.FrequencyQuarterly, model.FrequencyYearly:
	case model.FrequencyCustom:
		if r.Every < 1 || r.Every > 99 {
			add("every", "Type a number from 1 to 99.")
		}
		if r.Unit != model.RuleUnitDays && r.Unit != model.RuleUnitWeeks && r.Unit != model.RuleUnitMonths {
			add("frequency", "Pick how often.")
		}
	default:
		add("frequency", "Pick how often.")
	}
	switch _, unit := step(r); unit {
	case model.RuleUnitWeeks:
		if len(r.Weekdays) == 0 || slices.ContainsFunc(r.Weekdays, func(n int) bool { return n < 1 || n > 7 }) {
			add("weekdays", "Pick at least one day.")
		}
	case model.RuleUnitMonths:
		switch {
		case r.MonthDay == model.MonthDayNumber:
			if r.Day < 1 || r.Day > 31 {
				add("day", "Type a day from 1 to 31.")
			}
		case r.MonthDay == model.MonthDayWeekday:
			if r.Week < 1 || r.Week > 5 || r.Weekday < 1 || r.Weekday > 7 {
				add("week", "Pick a week and a day.")
			}
		case r.MonthDay != model.MonthDayLast:
			add("monthDay", "Pick a day of the month.")
		}
	}
	if !validation.ValidDate(r.Start) {
		add("start", "Pick a start date.")
	} else if r.Start < today && r.Start != startBefore {
		add("start", "Pick today or a later date.")
	}
	switch r.Ends {
	case model.EndsNever:
	case model.EndsCount:
		if r.Times < 1 || r.Times > 999 {
			add("times", "Type a number from 1 to 999.")
		}
	case model.EndsDate:
		if !validation.ValidDate(r.Until) {
			add("until", "Pick the last date.")
		} else if r.Until < r.Start {
			add("until", "Pick the start date or a later one.")
		}
	default:
		add("ends", "Pick when it ends.")
	}
}

// firstDay is the first day of a rule from a day on, or nothing. Two rounds of the longest rule take 17 years.
func firstDay(r model.Rule, from string) string {
	start := day(from)
	for _, years := range []int{1, 17} {
		if days := Days(r, from, start.AddDate(years, 0, 0).Format(time.DateOnly)); len(days) > 0 {
			return days[0]
		}
	}
	return ""
}

func validTime(text string) bool {
	_, err := time.Parse("15:04", text)
	return err == nil && len(text) == 5
}
