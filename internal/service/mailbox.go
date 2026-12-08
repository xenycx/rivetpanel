package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/mail"
	"github.com/xenycx/rivetpanel/internal/secrets"
)

// Mailbox settings. The webhook signing key is sealed like the Mailgun key.
const (
	SetMailboxAddresses = "mailbox_addresses"
	SetMailboxName      = "mailbox_display_name"
	SetMailboxSignature = "mailbox_signature"
	SetMailboxKey       = "mailbox_webhook_key"
)

// Mailbox limits.
const (
	mailboxMaxAddresses  = 20
	mailboxMaxAttachment = 10 << 20 // kept per file
	mailboxMaxKept       = 20 << 20 // kept per message
	mailboxMaxText       = 1 << 20
	mailboxMaxHTML       = 2 << 20
	mailboxTokenMemory   = 4096
)

// ErrMailboxNotAccepted means the recipient is not one of the mailbox
// addresses (Mailgun should not retry).
var ErrMailboxNotAccepted = errors.New("this address is not a mailbox address")

// MailboxStore is the storage the mailbox uses.
type MailboxStore interface {
	LegalStore
	PutMail(ctx context.Context, m domain.MailMessage) error
	UpdateMailState(ctx context.Context, m domain.MailMessage) error
	GetMail(ctx context.Context, id string) (domain.MailMessage, error)
	MailAttachmentData(ctx context.Context, messageID, id string) (domain.MailAttachment, error)
	ListMail(ctx context.Context, q domain.MailQuery) ([]domain.MailMessage, error)
	MailThread(ctx context.Context, key string) ([]domain.MailMessage, error)
	MailThreadOf(ctx context.Context, messageIDs []string) (string, error)
	MailCounts(ctx context.Context) (unread, total map[string]int, err error)
	DeleteMail(ctx context.Context, id string) error
}

// MailboxService receives email through Mailgun routes for the panel's
// mailbox addresses and sends replies through the panel's Mailgun account.
type MailboxService struct {
	Store     MailboxStore
	Keys      *secrets.Keyring
	Mail      *MailService
	Notices   *NotificationService
	PublicURL func() string
	Log       *slog.Logger
	Now       func() time.Time

	mu     sync.Mutex
	tokens map[string]int64 // Mailgun tokens seen recently (replay guard)
}

func (s *MailboxService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *MailboxService) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// MailboxSettings are the mailbox's configuration as the editor sees it.
type MailboxSettings struct {
	Addresses   []string `json:"addresses"`
	DisplayName string   `json:"display_name"`
	Signature   string   `json:"signature"`
	KeySet      bool     `json:"webhook_key_set"`
	InboundURL  string   `json:"inbound_url"`
	MailReady   bool     `json:"mail_ready"`  // Mailgun sending is configured
	MailDomain  string   `json:"mail_domain"` // the Mailgun domain
}

// MailboxSettingsInput changes the settings; nil fields stay. An empty
// webhook key removes it.
type MailboxSettingsInput struct {
	Addresses   *[]string `json:"addresses"`
	DisplayName *string   `json:"display_name"`
	Signature   *string   `json:"signature"`
	WebhookKey  *string   `json:"webhook_key"`
}

type mailboxConfig struct {
	addresses []string
	name      string
	signature string
	key       string
}

func (s *MailboxService) config(ctx context.Context) (mailboxConfig, error) {
	st, err := s.Store.Settings(ctx)
	if err != nil {
		return mailboxConfig{}, err
	}
	c := mailboxConfig{name: st[SetMailboxName].Value, signature: st[SetMailboxSignature].Value}
	for _, a := range strings.Split(st[SetMailboxAddresses].Value, ",") {
		if a = strings.TrimSpace(a); a != "" {
			c.addresses = append(c.addresses, a)
		}
	}
	if k, ok := st[SetMailboxKey]; ok && k.Cipher != nil && s.Keys != nil {
		pt, err := s.Keys.Open("settings", SetMailboxKey, secrets.Sealed{Ciphertext: k.Cipher, Nonce: k.Nonce, KeyID: k.KeyID})
		if err != nil {
			s.log().Warn("mailbox: the webhook signing key cannot be decrypted with the current keys")
		} else {
			c.key = string(pt)
		}
	}
	return c, nil
}

// InboundURL is where a Mailgun route forwards messages.
func (s *MailboxService) InboundURL() string {
	base := ""
	if s.PublicURL != nil {
		base = strings.TrimRight(s.PublicURL(), "/")
	}
	return base + "/api/v1/mailbox/inbound"
}

// Settings returns the mailbox configuration.
func (s *MailboxService) Settings(ctx context.Context) (MailboxSettings, error) {
	c, err := s.config(ctx)
	if err != nil {
		return MailboxSettings{}, err
	}
	v := MailboxSettings{Addresses: c.addresses, DisplayName: c.name, Signature: c.signature, KeySet: c.key != "", InboundURL: s.InboundURL()}
	if v.Addresses == nil {
		v.Addresses = []string{}
	}
	if s.Mail != nil {
		if mc, err := s.Mail.Config(ctx); err == nil {
			v.MailReady, v.MailDomain = mc.Configured(), mc.Domain
		}
	}
	return v, nil
}

// UpdateSettings changes the mailbox configuration.
func (s *MailboxService) UpdateSettings(ctx context.Context, in MailboxSettingsInput) (MailboxSettings, error) {
	var set []domain.Setting
	if in.Addresses != nil {
		var keep []string
		for _, a := range *in.Addresses {
			if strings.TrimSpace(a) == "" {
				continue
			}
			addr, err := mail.ValidateAddress(a)
			if err != nil {
				return MailboxSettings{}, domain.Invalid(fmt.Sprintf("%q: %s", strings.ToValidUTF8(a, "?"), err.Error()))
			}
			addr = strings.ToLower(addr)
			if !containsFold(keep, addr) {
				keep = append(keep, addr)
			}
		}
		if len(keep) > mailboxMaxAddresses {
			return MailboxSettings{}, domain.Invalid(fmt.Sprintf("at most %d mailbox addresses", mailboxMaxAddresses))
		}
		set = append(set, domain.Setting{Key: SetMailboxAddresses, Value: strings.Join(keep, ",")})
	}
	if in.DisplayName != nil {
		v := strings.TrimSpace(*in.DisplayName)
		if len(v) > 100 || strings.ContainsAny(v, "\r\n<>\"") {
			return MailboxSettings{}, domain.Invalid("the sender name is one line of at most 100 characters, without < > or quotes")
		}
		set = append(set, domain.Setting{Key: SetMailboxName, Value: v})
	}
	if in.Signature != nil {
		v := strings.TrimSpace(strings.ReplaceAll(*in.Signature, "\r\n", "\n"))
		if len(v) > 2000 {
			return MailboxSettings{}, domain.Invalid("the signature is at most 2000 characters")
		}
		set = append(set, domain.Setting{Key: SetMailboxSignature, Value: v})
	}
	if in.WebhookKey != nil {
		v := strings.TrimSpace(*in.WebhookKey)
		switch {
		case v == "":
			set = append(set, domain.Setting{Key: SetMailboxKey})
		case len(v) > 200 || strings.ContainsAny(v, " \t\r\n"):
			return MailboxSettings{}, domain.Invalid("that signing key looks wrong; copy the HTTP webhook signing key again from Mailgun")
		default:
			sl, err := s.Keys.Seal("settings", SetMailboxKey, []byte(v))
			if err != nil {
				return MailboxSettings{}, err
			}
			set = append(set, domain.Setting{Key: SetMailboxKey, Cipher: sl.Ciphertext, Nonce: sl.Nonce, KeyID: sl.KeyID})
		}
	}
	if err := s.Store.PutSettings(ctx, set, s.now().UnixMilli()); err != nil {
		return MailboxSettings{}, err
	}
	return s.Settings(ctx)
}

func containsFold(list []string, v string) bool {
	for _, x := range list {
		if strings.EqualFold(x, v) {
			return true
		}
	}
	return false
}

// InboundFile is one attachment of a forwarded message.
type InboundFile struct {
	Name, ContentType string
	Size              int64
	Data              []byte // nil when it was too large to read
}

// Inbound is a message Mailgun forwarded (its route's forward() action).
type Inbound struct {
	Timestamp, Token, Signature string
	Recipient, From, Subject    string
	Text, HTML                  string
	Headers                     mail.Headers
	Files                       []InboundFile
}

// seen records a Mailgun token and reports whether it was used before.
func (s *MailboxService) seen(token string, now int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tokens == nil {
		s.tokens = map[string]int64{}
	}
	if _, ok := s.tokens[token]; ok {
		return true
	}
	if len(s.tokens) >= mailboxTokenMemory {
		cutoff := now - (2 * mail.SignatureWindow).Milliseconds()
		for k, t := range s.tokens {
			if t < cutoff {
				delete(s.tokens, k)
			}
		}
		if len(s.tokens) >= mailboxTokenMemory {
			s.tokens = map[string]int64{}
		}
	}
	s.tokens[token] = now
	return false
}

// Receive verifies and stores a forwarded message.
func (s *MailboxService) Receive(ctx context.Context, in Inbound) (domain.MailMessage, error) {
	c, err := s.config(ctx)
	if err != nil {
		return domain.MailMessage{}, err
	}
	now := s.now()
	if err := mail.VerifySignature(c.key, in.Timestamp, in.Token, in.Signature, now); err != nil {
		return domain.MailMessage{}, err
	}
	if s.seen(in.Token, now.UnixMilli()) {
		return domain.MailMessage{}, mail.ErrBadSignature
	}
	// A route may match several recipients; keep the first mailbox address.
	var box string
	for _, r := range mail.ParseList(in.Recipient) {
		if containsFold(c.addresses, r.Address) {
			box = r.Address
			break
		}
	}
	if box == "" {
		return domain.MailMessage{}, ErrMailboxNotAccepted
	}
	from := mail.ParseList(in.From)
	if len(from) == 0 {
		from = mail.ParseList(in.Headers.Get("From"))
	}
	m := domain.MailMessage{ID: uuid.NewString(), Direction: "in", Folder: domain.MailInbox, Mailbox: box, Status: "received",
		Subject: clipBytes(flatLine(in.Subject), 1000), BodyText: clipBytes(in.Text, mailboxMaxText), BodyHTML: clipBytes(in.HTML, mailboxMaxHTML),
		MessageID: clipBytes(in.Headers.Get("Message-Id"), 1000), InReplyTo: clipBytes(in.Headers.Get("In-Reply-To"), 1000),
		To: addrs(mail.ParseList(in.Headers.Get("To"))), Cc: addrs(mail.ParseList(in.Headers.Get("Cc"))), CreatedAtMS: now.UnixMilli()}
	if len(from) > 0 {
		m.FromAddr, m.FromName = clipBytes(from[0].Address, 254), clipBytes(from[0].Name, 200)
	}
	if rt := mail.ParseList(in.Headers.Get("Reply-To")); len(rt) > 0 {
		m.ReplyTo = clipBytes(rt[0].Address, 254)
	}
	if strings.EqualFold(in.Headers.Get("X-Mailgun-Sflag"), "yes") {
		m.Spam, m.Folder = true, domain.MailSpam
	}
	m.Snippet = snippet(m.BodyText, m.BodyHTML)
	refs := append(mail.MessageIDs(m.InReplyTo), mail.MessageIDs(in.Headers.Get("References"))...)
	if m.ThreadKey, err = s.Store.MailThreadOf(ctx, refs); err != nil {
		return domain.MailMessage{}, err
	}
	if m.ThreadKey == "" {
		m.ThreadKey = m.MessageID
		if m.ThreadKey == "" {
			m.ThreadKey = m.ID
		}
	}
	var kept int64
	for _, f := range in.Files {
		a := domain.MailAttachment{ID: uuid.NewString(), Name: clipBytes(attachmentName(f.Name), 255), ContentType: clipBytes(f.ContentType, 200), Size: f.Size}
		if a.ContentType == "" {
			a.ContentType = "application/octet-stream"
		}
		if f.Data != nil && f.Size <= mailboxMaxAttachment && kept+f.Size <= mailboxMaxKept {
			a.Data, a.Kept, kept = f.Data, true, kept+f.Size
		}
		m.Attachments = append(m.Attachments, a)
	}
	if err := s.Store.PutMail(ctx, m); err != nil {
		if errors.Is(err, domain.ErrConflict) { // Mailgun retried a stored message
			return m, nil
		}
		return domain.MailMessage{}, err
	}
	if !m.Spam && s.Notices != nil {
		who := m.FromName
		if who == "" {
			who = m.FromAddr
		}
		subj := m.Subject
		if subj == "" {
			subj = "(no subject)"
		}
		s.Notices.NotifyHolders(ctx, domain.PermMailbox, Notice{Category: domain.NotifyMailbox, Title: "New email to " + box,
			Body: who + ": " + subj, Link: "/admin/mailbox?m=" + m.ID})
	}
	return m, nil
}

func addrs(l []mail.Address) []domain.MailAddress {
	out := make([]domain.MailAddress, 0, len(l))
	for _, a := range l {
		out = append(out, domain.MailAddress{Name: clipBytes(a.Name, 200), Address: clipBytes(a.Address, 254)})
	}
	return out
}

func flatLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// clip cuts s to at most n bytes on a character boundary.
func clipBytes(s string, n int) string {
	s = strings.ToValidUTF8(s, "�")
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func attachmentName(n string) string {
	n = strings.TrimSpace(n)
	if i := strings.LastIndexAny(n, `/\`); i >= 0 {
		n = n[i+1:]
	}
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, n)
	if n == "" {
		n = "attachment"
	}
	return n
}

func snippet(text, html string) string {
	src := text
	if strings.TrimSpace(src) == "" {
		src = mail.PlainText(html)
	}
	var lines []string
	for _, l := range strings.Split(src, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, ">") {
			continue
		}
		lines = append(lines, l)
		if len(lines) >= 6 {
			break
		}
	}
	return clipBytes(flatLine(strings.Join(lines, " ")), 280)
}

// MailboxOverview is a folder page with counts.
type MailboxOverview struct {
	Messages  []domain.MailMessage
	Unread    map[string]int
	Total     map[string]int
	Addresses []string
}

// List returns a folder page.
func (s *MailboxService) List(ctx context.Context, q domain.MailQuery) (MailboxOverview, error) {
	switch q.Folder {
	case domain.MailInbox, domain.MailSent, domain.MailArchive, domain.MailSpam:
	default:
		return MailboxOverview{}, domain.Invalid("unknown folder")
	}
	msgs, err := s.Store.ListMail(ctx, q)
	if err != nil {
		return MailboxOverview{}, err
	}
	unread, total, err := s.Store.MailCounts(ctx)
	if err != nil {
		return MailboxOverview{}, err
	}
	c, err := s.config(ctx)
	if err != nil {
		return MailboxOverview{}, err
	}
	if c.addresses == nil {
		c.addresses = []string{}
	}
	return MailboxOverview{Messages: msgs, Unread: unread, Total: total, Addresses: c.addresses}, nil
}

// Open returns a message with its whole thread and marks it read.
func (s *MailboxService) Open(ctx context.Context, id string) (domain.MailMessage, []domain.MailMessage, error) {
	m, err := s.Store.GetMail(ctx, id)
	if err != nil {
		return m, nil, err
	}
	if m.ReadAtMS == 0 {
		m.ReadAtMS = s.now().UnixMilli()
		if err := s.Store.UpdateMailState(ctx, m); err != nil {
			return m, nil, err
		}
	}
	thread, err := s.Store.MailThread(ctx, m.ThreadKey)
	if err != nil {
		return m, nil, err
	}
	return m, thread, nil
}

// MailChange moves a message or marks it read or unread.
type MailChange struct {
	Folder *string `json:"folder"`
	Read   *bool   `json:"read"`
}

// Change applies a MailChange.
func (s *MailboxService) Change(ctx context.Context, id string, in MailChange) (domain.MailMessage, error) {
	m, err := s.Store.GetMail(ctx, id)
	if err != nil {
		return m, err
	}
	if in.Folder != nil {
		f := *in.Folder
		switch {
		case m.Direction == "out" && f != domain.MailSent && f != domain.MailArchive:
			return m, domain.Invalid("a sent message can only be in Sent or Archive")
		case m.Direction == "in" && f != domain.MailInbox && f != domain.MailArchive && f != domain.MailSpam:
			return m, domain.Invalid("a received message can be in Inbox, Archive or Spam")
		}
		m.Folder = f
	}
	if in.Read != nil {
		if *in.Read && m.ReadAtMS == 0 {
			m.ReadAtMS = s.now().UnixMilli()
		} else if !*in.Read {
			m.ReadAtMS = 0
		}
	}
	return m, s.Store.UpdateMailState(ctx, m)
}

// Delete removes a message for good.
func (s *MailboxService) Delete(ctx context.Context, id string) error {
	return s.Store.DeleteMail(ctx, id)
}

// Attachment returns a kept attachment.
func (s *MailboxService) Attachment(ctx context.Context, messageID, id string) (domain.MailAttachment, error) {
	a, err := s.Store.MailAttachmentData(ctx, messageID, id)
	if err != nil {
		return a, err
	}
	if !a.Kept {
		return a, domain.Invalid("this attachment was too large to keep; ask the sender to send it another way")
	}
	return a, nil
}

// MailDraft is a message to send from a mailbox address.
type MailDraft struct {
	From      string   `json:"from"` // one of the mailbox addresses
	To        []string `json:"to"`
	Cc        []string `json:"cc"`
	Subject   string   `json:"subject"`
	Text      string   `json:"text"`
	ReplyToID string   `json:"reply_to_id"` // the message answered, if any
}

// Send delivers a message through Mailgun and keeps it in Sent.
func (s *MailboxService) Send(ctx context.Context, actor domain.User, d MailDraft) (domain.MailMessage, error) {
	c, err := s.config(ctx)
	if err != nil {
		return domain.MailMessage{}, err
	}
	from := strings.ToLower(strings.TrimSpace(d.From))
	if !containsFold(c.addresses, from) {
		return domain.MailMessage{}, domain.Invalid("send from one of the mailbox addresses")
	}
	if s.Mail == nil {
		return domain.MailMessage{}, domain.Invalid("email is not set up: add the Mailgun key, domain and sender in Panel settings")
	}
	cfg, err := s.Mail.Config(ctx)
	if err != nil {
		return domain.MailMessage{}, err
	}
	if !cfg.Configured() {
		return domain.MailMessage{}, domain.Invalid("email is not set up: add the Mailgun key, domain and sender in Panel settings")
	}
	var to, cc []domain.MailAddress
	for _, list := range []struct {
		in  []string
		out *[]domain.MailAddress
	}{{d.To, &to}, {d.Cc, &cc}} {
		for _, a := range list.in {
			if strings.TrimSpace(a) == "" {
				continue
			}
			v, err := mail.ValidateAddress(a)
			if err != nil {
				return domain.MailMessage{}, domain.Invalid(fmt.Sprintf("%q: %s", strings.ToValidUTF8(a, "?"), err.Error()))
			}
			*list.out = append(*list.out, domain.MailAddress{Address: strings.ToLower(v)})
		}
	}
	if len(to) != 1 {
		return domain.MailMessage{}, domain.Invalid("send to exactly one address (add others as Cc)")
	}
	if len(cc) > 10 {
		return domain.MailMessage{}, domain.Invalid("at most 10 Cc addresses")
	}
	subject := flatLine(d.Subject)
	text := strings.TrimRight(strings.ReplaceAll(d.Text, "\r\n", "\n"), " \n")
	if subject == "" || utf8.RuneCountInString(subject) > 200 {
		return domain.MailMessage{}, domain.Invalid("the subject must be 1 to 200 characters")
	}
	if strings.TrimSpace(text) == "" {
		return domain.MailMessage{}, domain.Invalid("write a message")
	}
	if c.signature != "" {
		text += "\n\n-- \n" + c.signature
	}
	if len(text) > 60<<10 {
		return domain.MailMessage{}, domain.Invalid("the message is too long (at most about 60,000 characters)")
	}
	now := s.now()
	m := domain.MailMessage{ID: uuid.NewString(), Direction: "out", Folder: domain.MailSent, Mailbox: from, FromAddr: from, FromName: c.name,
		To: to, Cc: cc, Subject: subject, BodyText: text, Snippet: snippet(text, ""), Status: "sent", ReadAtMS: now.UnixMilli(),
		SentBy: actor.ID, CreatedAtMS: now.UnixMilli()}
	headers := map[string]string{}
	if d.ReplyToID != "" {
		parent, err := s.Store.GetMail(ctx, d.ReplyToID)
		if err != nil {
			return domain.MailMessage{}, err
		}
		m.ThreadKey = parent.ThreadKey
		if parent.MessageID != "" {
			m.InReplyTo = parent.MessageID
			headers["In-Reply-To"] = parent.MessageID
			refs := parent.MessageID
			if parent.ThreadKey != parent.MessageID && strings.HasPrefix(parent.ThreadKey, "<") {
				refs = parent.ThreadKey + " " + refs
			}
			headers["References"] = refs
		}
	}
	if m.ThreadKey == "" {
		m.ThreadKey = m.ID
	}
	sender := from
	if c.name != "" {
		sender = fmt.Sprintf("%s <%s>", c.name, from)
	}
	if !s.Mail.allow(to[0].Address) {
		return domain.MailMessage{}, domain.Invalid("too many emails were sent recently; try again later")
	}
	ccs := make([]string, 0, len(cc))
	for _, a := range cc {
		ccs = append(ccs, a.Address)
	}
	id, err := s.Mail.client().Send(ctx, cfg, mail.Message{To: to[0].Address, Cc: ccs, From: sender, Subject: subject, Text: text,
		Headers: headers, Tag: "mailbox"})
	if err != nil {
		m.Status, m.Failure = "failed", clipBytes(err.Error(), 500)
	} else {
		// Mailgun's id is the Message-Id the recipient sees, so their reply
		// threads back to this message.
		m.MessageID = clipBytes(id, 1000)
		if m.ThreadKey == m.ID && m.MessageID != "" {
			m.ThreadKey = m.MessageID
		}
	}
	if perr := s.Store.PutMail(ctx, m); perr != nil {
		return m, perr
	}
	if err != nil {
		return m, domain.Invalid("Mailgun did not accept the message: " + err.Error())
	}
	return m, nil
}
