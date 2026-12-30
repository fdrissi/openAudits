package schedule

import (
	"fmt"
	"testing"

	"audit/internal/model"
)

// The cells of an import, as people type them. What starts with "no: " is why a cell is refused.
func TestCells(t *testing.T) {
	said := func(value any, reason string) string {
		if reason != "" {
			return "no: " + reason
		}
		return fmt.Sprint(value)
	}
	rule := func(understand func(string, *model.Rule) string) func(string) string {
		return func(text string) string {
			r := model.Rule{}
			reason := understand(text, &r)
			return said(fmt.Sprintf("%s %d %s %s %d %d %d", r.Frequency, r.Every, r.Unit, r.MonthDay, r.Day, r.Week, r.Weekday), reason)
		}
	}
	for name, about := range map[string]struct {
		read  func(text string) string
		cases map[string]string
	}{
		"how often": {rule(oftenIn), map[string]string{
			"Daily": "daily 0   0 0 0", "every day": "daily 0   0 0 0", "WEEKLY": "weekly 0   0 0 0", "Every quarter": "quarterly 0   0 0 0", "yearly": "yearly 0   0 0 0",
			"Every 2 weeks": "custom 2 weeks  0 0 0", "3 days": "custom 3 days  0 0 0", "every 1 month": "custom 1 months  0 0 0",
			"sometimes": "no: " + typeOften, "every -2 weeks": "no: " + typeOften, "every 2.5 weeks": "no: " + typeOften,
		}},
		"day of the month": {rule(monthDayIn), map[string]string{
			"15": " 0  day 15 0 0", "31st": " 0  day 31 0 0", "day 3": " 0  day 3 0 0", "last day of the month": " 0  last 0 0 0", "Last": " 0  last 0 0 0",
			"first Monday": " 0  weekday 0 1 1", "the 3rd Fri": " 0  weekday 0 3 5", "last friday": " 0  weekday 0 5 5",
			"fifth Monday": "no: " + typeMonthDay, "first": "no: " + typeMonthDay, "first Mo": "no: " + typeMonthDay,
		}},
		"weekdays": {func(text string) string { days, reason := weekdaysIn(text); return said(days, reason) }, map[string]string{
			"Monday": "[1]", "mon, Thu;SUN": "[1 4 7]", "Tues and Weds": "[2 3]", "Mondays / Fridays": "[1 5]", "Monday to Friday": "[1 2 3 4 5]", "Sat-Mon": "[6 7 1]", "Mon – Wed": "[1 2 3]",
			"every day": "[1 2 3 4 5 6 7]", "Weekdays": "[1 2 3 4 5]", "Mo": "no: " + typeWeekdays, "Monday to": "no: " + typeWeekdays, "Funday": "no: " + typeWeekdays, "1": "no: " + typeWeekdays,
		}},
		"date": {func(text string) string { return said(dateIn(text)) }, map[string]string{
			"2027-01-31": "2027-01-31", "2027-1-3": "2027-01-03", "2027/01/31": "2027-01-31", "31/01/2027": "2027-01-31", "01/31/2027": "2027-01-31", "31.1.2027": "2027-01-31", "02/02/2027": "2027-02-02",
			"31 January 2027": "2027-01-31", "Jan 31, 2027": "2027-01-31", "2027-01-31 00:00:00": "2027-01-31",
			"01/02/2027": "no: 01/02/2027 can be 1 February or 2 January. Type 2027-02-01 or 2027-01-02.",
			"2027-02-30": "no: " + typeDate, "31/31/2027": "no: " + typeDate, "tomorrow": "no: " + typeDate, "46023": "no: " + typeDate, "31/01/27": "no: " + typeDate,
		}},
		"time": {func(text string) string { return said(timeIn(text)) }, map[string]string{
			"07:30": "07:30", "7:30": "07:30", "7.30": "07:30", "3 pm": "15:00", "3:15PM": "15:15", "07:30:00": "07:30", "24:00": "no: " + typeTime, "7": "no: " + typeTime, "0.3125": "no: " + typeTime,
		}},
		"yes": {func(text string) string { return said(yesIn(text)) }, map[string]string{"Yes": "true", "x": "true", "NO": "false", "0": "false", "maybe": "no: " + typeYesNo}},
		"early": {func(text string) string { return fmt.Sprintf("%q", early.FindStringSubmatch(text)) }, map[string]string{
			"1 day 6 hours": `["1 day 6 hours" "1" "6"]`, "2 days": `["2 days" "2" ""]`, "3 hours": `["3 hours" "" "3"]`, "1 day and 2 hours": `["1 day and 2 hours" "1" "2"]`, "6": "[]", "2 weeks": "[]",
		}},
		"warn": {func(text string) string { return fmt.Sprintf("%q", before.FindStringSubmatch(text)) }, map[string]string{
			"24 hours": `["24 hours" "24" "hour"]`, "1 day before": `["1 day before" "1" "day"]`, "24": "[]", "a day": "[]",
		}},
	} {
		for text, want := range about.cases {
			if got := about.read(text); got != want {
				t.Errorf("%s: %q gives %s, want %s", name, text, got, want)
			}
		}
	}
}
