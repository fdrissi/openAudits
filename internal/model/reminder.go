package model

// ReminderAsk is about which actions somebody wants to send a reminder.
type ReminderAsk struct {
	Actions []string `json:"actions"`
}

// ReminderSize is how many people get one email each, and about how many actions these are together.
type ReminderSize struct {
	People  int `json:"people"`
	Actions int `json:"actions"`
}

// ReminderQuestion is what the person reads before the emails go. All has the ones with a reminder today too.
type ReminderQuestion struct {
	New ReminderSize `json:"new"`
	All ReminderSize `json:"all"`
	// The rest cannot be reminded: closed, waiting for approval, with nobody who gets email, or not there any more.
	Closed    int `json:"closed"`
	Waiting   int `json:"waiting"`
	NoAddress int `json:"noAddress"`
	Gone      int `json:"gone"`
	// Seen is the last reminder that this answer knows about.
	Seen int64 `json:"seen"`
}

// ReminderSend sends the emails. An action that another window sent a reminder for after Seen is left out, and without
// Again every one that had a reminder today.
type ReminderSend struct {
	Actions []string `json:"actions"`
	Again   bool     `json:"again"`
	Seen    int64    `json:"seen"`
}
