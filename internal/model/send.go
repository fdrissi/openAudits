package model

// RecipientKind is where an address goes in an email. Nobody sees the ones in bcc.
type RecipientKind string

const (
	RecipientTo  RecipientKind = "to"
	RecipientCc  RecipientKind = "cc"
	RecipientBcc RecipientKind = "bcc"
)

type Recipient struct {
	Kind  RecipientKind `json:"kind"`
	Email string        `json:"email"`
}

// SaveSend is what PUT /api/audits/{id}/sends/{sendId} takes: who gets the report and what the email says, as the
// person saw it.
type SaveSend struct {
	Recipients []Recipient `json:"recipients"`
	Subject    string      `json:"subject"`
	Message    string      `json:"message"`
}

type SendStatus string

const (
	SendWaiting SendStatus = "waiting"
	SendSent    SendStatus = "sent"
	// SendSaved is a file on the server, because no mail server is set up.
	SendSaved  SendStatus = "saved"
	SendFailed SendStatus = "failed"
)

// SendRecipient is what became of the email to one address.
type SendRecipient struct {
	Recipient `tstype:",extends"`
	Status    SendStatus `json:"status"`
	// Reason says in plain words why it has not gone, and is empty when it has or was not tried yet.
	Reason string `json:"reason"`
}

// Send is a report that was sent, or is on its way.
type Send struct {
	ID      string     `json:"id"`
	AuditID string     `json:"auditId"`
	By      string     `json:"by"`
	Subject string     `json:"subject"`
	Message string     `json:"message"`
	Status  SendStatus `json:"status"`
	// Held means that it goes out once the audit is approved.
	Held bool `json:"held,omitempty"`
	// Reason is why the last try failed.
	Reason    string `json:"reason"`
	CreatedAt string `json:"createdAt"`
	// SentAt is when the last email of it went, and NextAt when a waiting one is tried again.
	SentAt     *string         `json:"sentAt" tstype:"string | null,required"`
	NextAt     *string         `json:"nextAt" tstype:"string | null,required"`
	Recipients []SendRecipient `json:"recipients"`
}

type SendList struct {
	Sends []Send `json:"sends"`
}

// Delivery is how the reports of a checklist are mailed.
type Delivery struct {
	ChecklistID string `json:"checklistId"`
	// SiteRecipients also sends it to the usual people of the site.
	SiteRecipients bool     `json:"siteRecipients"`
	To             []string `json:"to"`
	Cc             []string `json:"cc"`
	Bcc            []string `json:"bcc"`
	Subject        string   `json:"subject"`
	Message        string   `json:"message"`
	AttachPDF      bool     `json:"attachPdf"`
	// Highlights puts the score and what failed in the email itself.
	Highlights bool `json:"highlights"`
	// Combined is one email in which everybody sees who else got it. Without it everybody gets their own.
	Combined bool `json:"combined"`
}

// SiteRecipient is someone who usually gets the reports of a site.
type SiteRecipient struct {
	SiteID    string `json:"siteId"`
	Recipient `tstype:",extends"`
}

type MailSecurity string

const (
	MailSecurityStartTLS MailSecurity = "starttls"
	MailSecurityTLS      MailSecurity = "tls"
	// MailSecurityNone is only for a mail server on this computer.
	MailSecurityNone MailSecurity = "none"
)

// MailServer is what is not secret about the mail server of a company.
type MailServer struct {
	Server      string       `json:"server"`
	Port        int          `json:"port"`
	Security    MailSecurity `json:"security"`
	UserName    string       `json:"userName"`
	FromName    string       `json:"fromName"`
	FromAddress string       `json:"fromAddress"`
	ReplyTo     string       `json:"replyTo"`
}

// PasswordState says what is known of a password that the server never gives back.
type PasswordState string

const (
	PasswordNone  PasswordState = "none"
	PasswordSaved PasswordState = "saved"
	// PasswordLost is one that cannot be read any more, because APP_SECRET has changed.
	PasswordLost PasswordState = "lost"
)

// Proxy is what GET /api/connections/proxy returns.
type Proxy struct {
	// Seen is whether a request came through another server since this one was started.
	Seen bool `json:"seen"`
}

// MailConnection is what GET /api/connections/mail returns. Server is null when nothing has been saved.
type MailConnection struct {
	Server   *MailServer   `json:"server" tstype:"MailServer | null,required"`
	Password PasswordState `json:"password"`
}

// SaveMailServer is what PUT /api/connections/mail takes. An empty password keeps the one that is saved.
type SaveMailServer struct {
	MailServer `tstype:",extends"`
	Password   string `json:"password"`
}

type TestMail struct {
	Email string `json:"email"`
}

// TestMailResult says how a test email went, in plain words.
type TestMailResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}
