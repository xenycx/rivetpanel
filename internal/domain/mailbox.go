package domain

// Mailbox folders.
const (
	MailInbox   = "inbox"
	MailSent    = "sent"
	MailArchive = "archive"
	MailSpam    = "spam"
)

// MailAddress is one named address.
type MailAddress struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address"`
}

// MailMessage is an email received for a mailbox address or sent from the
// panel's mailbox.
type MailMessage struct {
	ID          string
	Direction   string // "in" or "out"
	Folder      string
	Mailbox     string // our address
	FromAddr    string
	FromName    string
	To          []MailAddress
	Cc          []MailAddress
	ReplyTo     string
	Subject     string
	BodyText    string
	BodyHTML    string
	Snippet     string
	MessageID   string
	InReplyTo   string
	ThreadKey   string
	Status      string // received, sent, failed
	Failure     string
	Spam        bool
	ReadAtMS    int64
	SentBy      string
	CreatedAtMS int64
	Attachments []MailAttachment
}

// MailAttachment is a received attachment. Data is nil when it was too
// large to keep.
type MailAttachment struct {
	ID          string
	MessageID   string
	Name        string
	ContentType string
	Size        int64
	Data        []byte
	Kept        bool
	Position    int
}

// MailQuery selects a folder page.
type MailQuery struct {
	Folder   string
	Mailbox  string // optional filter
	Search   string
	Unread   bool
	BeforeMS int64
	Limit    int
}
