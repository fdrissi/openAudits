package model

type MessageFrequency string

const (
	MessageOnce  MessageFrequency = "once"
	MessageDaily MessageFrequency = "daily"
)

// MessageTo says what is chosen in the form: people by name, or sites for the people who run them.
type MessageTo string

const (
	MessageToPeople MessageTo = "people"
	MessageToSites  MessageTo = "sites"
)

type MessageState string

const (
	MessageDraft   MessageState = "draft"
	MessagePlanned MessageState = "planned"
	MessageRunning MessageState = "running"
	MessageEnded   MessageState = "ended"
	MessageStopped MessageState = "stopped"
)

// The places that are no department.
const (
	MessageForAll  = "all"
	MessageForNone = "none"
)

// MessageDetails is what the form of a message holds.
type MessageDetails struct {
	// Place is the id of a department, "all" for the whole company, "none" for its sites without a department, or empty
	// when nothing is chosen yet.
	Place  string    `json:"place"`
	SendTo MessageTo `json:"sendTo"`
	// Chosen are the ids of the people or of the sites.
	Chosen    []string         `json:"chosen"`
	Title     string           `json:"title"`
	Text      string           `json:"text"`
	Frequency MessageFrequency `json:"frequency"`
	// The days and the time are on the clocks of whoever reads it. Empty ones are not chosen yet.
	StartOn     string `json:"startOn"`
	EndOn       string `json:"endOn"`
	StartTime   string `json:"startTime"`
	MustConfirm bool   `json:"mustConfirm"`
}

// SaveMessage is what PUT /api/messages/{id} takes for a draft, and PUT /api/messages/{id}/published to send it out.
type SaveMessage struct {
	MessageDetails `tstype:",extends"`
	// Rev is one more than that of the draft as the form knows it, and 1 for a new one.
	Rev int `json:"rev"`
}

// MessageRow is one message in the list. Read and Confirmed are the counts of today for a daily one, or of its last day.
type MessageRow struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Author      string           `json:"author"`
	State       MessageState     `json:"state"`
	Frequency   MessageFrequency `json:"frequency"`
	StartOn     string           `json:"startOn"`
	EndOn       string           `json:"endOn"`
	StartTime   string           `json:"startTime"`
	MustConfirm bool             `json:"mustConfirm"`
	People      int              `json:"people"`
	Read        int              `json:"read"`
	Confirmed   int              `json:"confirmed"`
}

// MessageList is one page of the messages that match.
type MessageList struct {
	Messages []MessageRow `json:"messages"`
	Total    int          `json:"total"`
}

// NameChoice is a person, a site or a part of the company to pick, or only to name.
type NameChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// MessagePerson is somebody who gets a message, with what they did on one of its days.
type MessagePerson struct {
	NameChoice  `tstype:",extends"`
	ReadAt      *string `json:"readAt" tstype:"string | null,required"`
	ConfirmedAt *string `json:"confirmedAt" tstype:"string | null,required"`
	// Begun means that it has shown on the phone of this person that day.
	Begun bool `json:"begun"`
	// Left is for somebody who does not get it any more, and did something with it before that.
	Left bool `json:"left"`
}

// MessageReminder says who a reminder would go to now.
type MessageReminder struct {
	People []NameChoice `json:"people"`
	// LastAt is when the last one went, and Today whether that was today: there is one a day.
	LastAt *string `json:"lastAt" tstype:"string | null,required"`
	Today  bool    `json:"today"`
}

// MessageDetail is a whole message for whoever may write there.
type MessageDetail struct {
	MessageRow  `tstype:",extends"`
	Details     MessageDetails `json:"details"`
	Rev         int            `json:"rev"`
	PublishedAt *string        `json:"publishedAt" tstype:"string | null,required"`
	StoppedAt   *string        `json:"stoppedAt" tstype:"string | null,required"`
	// PlaceName is the department, if it is for one. To are the sites whose people get it.
	PlaceName string       `json:"placeName"`
	To        []NameChoice `json:"to"`
	// Day is the one that these people are about, and LastDay the last one that has begun.
	Day      string          `json:"day"`
	LastDay  string          `json:"lastDay"`
	Readers  []MessagePerson `json:"readers"`
	Reminder MessageReminder `json:"reminder"`
}

// MessageChoices are the parts of the company that somebody can write to.
type MessageChoices struct {
	Places []NameChoice `json:"places"`
}

// MessagePlace is what can be chosen in one part of the company.
type MessagePlace struct {
	People []NameChoice `json:"people"`
	Sites  []NameChoice `json:"sites"`
}

// MessageAsk asks who a message would go to.
type MessageAsk struct {
	Place  string    `json:"place"`
	SendTo MessageTo `json:"sendTo"`
	Chosen []string  `json:"chosen"`
}

// MessageGoesTo answers it.
type MessageGoesTo struct {
	People []NameChoice `json:"people"`
	// Nobody has the sites that nobody runs yet.
	Nobody []NameChoice `json:"nobody"`
}

// RemindOf is what PUT /api/messages/{id}/reminders/{reminderId} takes: the people that the page named.
type RemindOf struct {
	People []string `json:"people"`
}

// PhoneMessage is a message as a phone needs it, also before it starts and without a signal.
type PhoneMessage struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Text        string           `json:"text"`
	Author      string           `json:"author"`
	Frequency   MessageFrequency `json:"frequency"`
	StartOn     string           `json:"startOn"`
	EndOn       string           `json:"endOn"`
	StartTime   string           `json:"startTime"`
	MustConfirm bool             `json:"mustConfirm"`
	// Seen has what the server knows of the last days.
	Seen []MessageSeen `json:"seen"`
}

// MessageSeen says when somebody read a message and confirmed it. Day is always the first one for a message that is
// shown once.
type MessageSeen struct {
	Day         string  `json:"day"`
	ReadAt      string  `json:"readAt"`
	ConfirmedAt *string `json:"confirmedAt" tstype:"string | null,required"`
}

// SaveSeen is what PUT /api/messages/{id}/days/{day} takes.
type SaveSeen struct {
	ReadAt      string  `json:"readAt"`
	ConfirmedAt *string `json:"confirmedAt" tstype:"string | null,required"`
	// SentAt is what the clock of the phone says while it sends this, so that a wrong clock is noticed.
	SentAt string `json:"sentAt"`
}

// EmailKind says what an email was about that could not be sent.
type EmailKind string

const (
	EmailSchedule EmailKind = "schedule"
	EmailAction   EmailKind = "action"
	EmailReminder EmailKind = "reminder"
	EmailApproval EmailKind = "approval"
	EmailMessage  EmailKind = "message"
	EmailPerson   EmailKind = "person"
)

// EmailKey names one email.
type EmailKey struct {
	Kind EmailKind `json:"kind"`
	ID   string    `json:"id"`
	To   string    `json:"to"`
}

// FailedEmail is an email that the app gave up on. Nothing in it opens anything.
type FailedEmail struct {
	EmailKey `tstype:",extends"`
	// Name is empty for an address that is not that of a person of the company.
	Name string `json:"name"`
	// What and About are plain words: "Audit due soon" and "Food safety, Harbour Street".
	What   string `json:"what"`
	About  string `json:"about"`
	Reason string `json:"reason"`
	At     string `json:"at"`
	// Again is whether it can still be sent. A link for a forgotten password cannot, because it was asked for long ago.
	Again bool `json:"again"`
}

// FailedEmails has the newest ones. Total counts all.
type FailedEmails struct {
	Emails []FailedEmail `json:"emails"`
	Total  int           `json:"total"`
}

// EmailsAgain is what PUT /api/emails/again takes.
type EmailsAgain struct {
	Emails []EmailKey `json:"emails"`
}
