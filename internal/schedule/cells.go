package schedule

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"audit/internal/model"
)

// What a person types in the cells of an import. Each of these returns what the cell says, or why it cannot be read.

const (
	typeOften    = "Type daily, weekly, monthly, quarterly or yearly, or for example every 2 weeks."
	typeWeekdays = "Type the days, such as Monday, Thursday or Monday to Friday."
	typeMonthDay = "Type a number from 1 to 31, last day, or for example first Monday or last Friday."
	typeDate     = "Type a date such as 2027-01-31."
	typeTime     = "Type a time such as 07:30."
	typeWarn     = "Type a number with hours or days, such as 24 hours."
	typeEarly    = "Type days, hours or both, such as 1 day 6 hours."
	typeYesNo    = "Type yes or no."
	typeCount    = "Type a number from 1 to 999."
)

var (
	everyFew   = regexp.MustCompile(`^(?:every )?(\d{1,4}) ?(day|week|month)s?$`)
	dayOfMonth = regexp.MustCompile(`^(?:day )?(\d{1,4})(?:st|nd|rd|th)?$`)
	weekInTurn = regexp.MustCompile(`^(first|1st|second|2nd|third|3rd|fourth|4th|last) (\S+)$`)
	shortDate  = regexp.MustCompile(`^(\d{1,2})[/.-](\d{1,2})[/.-](\d{4})$`)
	before     = regexp.MustCompile(`^(\d{1,4}) ?(hour|day)s?(?: before)?$`)
	early      = regexp.MustCompile(`^(?:(\d{1,4}) ?days?)?(?: ?(?:,|and)? ?(\d{1,4}) ?hours?)?$`)
	weekWords  = map[string]int{"first": 1, "1st": 1, "second": 2, "2nd": 2, "third": 3, "3rd": 3, "fourth": 4, "4th": 4, "last": 5}
	dayNames   = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
)

func oftenIn(text string, r *model.Rule) string {
	switch text = strings.ToLower(text); text {
	case "daily", "every day":
		r.Frequency = model.FrequencyDaily
	case "weekly", "every week":
		r.Frequency = model.FrequencyWeekly
	case "monthly", "every month":
		r.Frequency = model.FrequencyMonthly
	case "quarterly", "every quarter":
		r.Frequency = model.FrequencyQuarterly
	case "yearly", "every year":
		r.Frequency = model.FrequencyYearly
	default:
		parts := everyFew.FindStringSubmatch(text)
		if parts == nil {
			return typeOften
		}
		r.Frequency, r.Unit = model.FrequencyCustom, model.RuleUnit(parts[2]+"s")
		r.Every, _ = strconv.Atoi(parts[1])
	}
	return ""
}

// weekdayIn reads a name, also a short one such as Tue or one in the plural. 0 is for something else.
func weekdayIn(name string) int {
	if name = strings.TrimSuffix(name, "."); name == "weds" {
		name = "wed"
	}
	return slices.IndexFunc(dayNames, func(day string) bool {
		return len(name) >= 3 && strings.HasPrefix(day, name) || name == day+"s"
	}) + 1
}

func weekdaysIn(text string) ([]int, string) {
	text = strings.ToLower(text)
	switch text {
	case "every day":
		return []int{1, 2, 3, 4, 5, 6, 7}, ""
	case "weekdays":
		return []int{1, 2, 3, 4, 5}, ""
	}
	// What joins two days to a range becomes one sign, and everything between days a space.
	text = strings.NewReplacer(" to ", "-", " - ", "-", " – ", "-", "–", "-", ",", " ", ";", " ", "/", " ", "\n", " ", " and ", " ").Replace(text)
	var days []int
	for _, part := range strings.Fields(text) {
		from, to, isRange := strings.Cut(part, "-")
		first, last := weekdayIn(from), weekdayIn(from)
		if isRange {
			last = weekdayIn(to)
		}
		if first == 0 || last == 0 {
			return nil, typeWeekdays
		}
		for day := first; ; day = day%7 + 1 {
			days = append(days, day)
			if day == last {
				break
			}
		}
	}
	return days, ""
}

func monthDayIn(text string, r *model.Rule) string {
	text = strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(text), " of the month"), "the ")
	if text == "last" || text == "last day" {
		r.MonthDay = model.MonthDayLast
		return ""
	}
	if parts := dayOfMonth.FindStringSubmatch(text); parts != nil {
		r.MonthDay = model.MonthDayNumber
		r.Day, _ = strconv.Atoi(parts[1])
		return ""
	}
	parts := weekInTurn.FindStringSubmatch(text)
	if parts == nil || weekdayIn(parts[2]) == 0 {
		return typeMonthDay
	}
	r.MonthDay, r.Week, r.Weekday = model.MonthDayWeekday, weekWords[parts[1]], weekdayIn(parts[2])
	return ""
}

// dateIn reads a date, but not one that is another day in another country.
func dateIn(text string) (string, string) {
	if parts := shortDate.FindStringSubmatch(text); parts != nil {
		read := func(day, month string) (time.Time, bool) {
			at, err := time.Parse("2-1-2006", strings.Join([]string{day, month, parts[3]}, "-"))
			return at, err == nil
		}
		european, is := read(parts[1], parts[2])
		american, isToo := read(parts[2], parts[1])
		switch {
		case is && isToo && european != american:
			return "", text + " can be " + european.Format("2 January") + " or " + american.Format("2 January") + ". Type " + european.Format(time.DateOnly) + " or " + american.Format(time.DateOnly) + "."
		case is:
			return european.Format(time.DateOnly), ""
		case isToo:
			return american.Format(time.DateOnly), ""
		}
		return "", typeDate
	}
	for _, layout := range []string{"2006-1-2", "2006/1/2", "2006-1-2 15:04:05", "2 January 2006", "2 Jan 2006", "January 2, 2006", "Jan 2, 2006"} {
		if at, err := time.Parse(layout, text); err == nil {
			return at.Format(time.DateOnly), ""
		}
	}
	return "", typeDate
}

func timeIn(text string) (string, string) {
	for _, layout := range []string{"15:04", "15:04:05", "15.04", "3:04 PM", "3:04PM", "3 PM", "3PM"} {
		if at, err := time.Parse(layout, strings.ToUpper(text)); err == nil {
			return at.Format("15:04"), ""
		}
	}
	return "", typeTime
}

func yesIn(text string) (bool, string) {
	switch strings.ToLower(text) {
	case "yes", "y", "true", "x", "1":
		return true, ""
	case "", "no", "n", "false", "0":
		return false, ""
	}
	return false, typeYesNo
}
