package api

import (
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/limiter"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/mail"
	"github.com/xenycx/rivetpanel/internal/service"
)

// mailboxInboundMax caps a forwarded message's body (Mailgun's own limit is
// 25 MB for the message itself, a little more once encoded).
const mailboxInboundMax = 40 << 20

// mailboxPublicRoutes take messages Mailgun forwards. Mailgun signs them, so
// there is no session or CSRF token; the limit caps signature guessing.
func (s *panel) mailboxPublicRoutes(v1 fiber.Router) {
	lim := newLimiter(limiter.Config{
		Max: 120, Expiration: time.Minute,
		KeyGenerator: func(c fiber.Ctx) string { return "mailbox-in:" + c.IP() },
		LimitReached: func(c fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "too many requests")
		},
	})
	v1.Post("/mailbox/inbound", lim, s.mailboxInbound)
}

func (s *panel) mailboxRoutes(authed fiber.Router) {
	use := s.requirePerm(domain.PermMailbox)
	admin := s.requirePerm(domain.PermSettingsManage)
	authed.Get("/mailbox/settings", use, s.mailboxSettings)
	authed.Put("/mailbox/settings", admin, s.mailboxPutSettings)
	authed.Get("/mailbox/messages", use, s.mailboxList)
	authed.Post("/mailbox/messages", use, s.mailboxSend)
	authed.Get("/mailbox/messages/:id", use, s.mailboxOpen)
	authed.Patch("/mailbox/messages/:id", use, s.mailboxChange)
	authed.Delete("/mailbox/messages/:id", use, s.mailboxDelete)
	authed.Get("/mailbox/messages/:id/attachments/:aid", use, s.mailboxAttachment)
}

func (s *panel) mailboxInbound(c fiber.Ctx) error {
	if len(c.Body()) > mailboxInboundMax {
		return fiber.NewError(fiber.StatusRequestEntityTooLarge, "message too large")
	}
	in := service.Inbound{
		Timestamp: c.FormValue("timestamp"), Token: c.FormValue("token"), Signature: c.FormValue("signature"),
		Recipient: c.FormValue("recipient"), From: c.FormValue("from"), Subject: c.FormValue("subject"),
		Text: c.FormValue("body-plain"), HTML: c.FormValue("body-html"),
		Headers: mail.ParseHeaders(c.FormValue("message-headers")),
	}
	if in.Subject == "" {
		in.Subject = in.Headers.Get("Subject")
	}
	if form, err := c.MultipartForm(); err == nil && form != nil {
		n, _ := strconv.Atoi(c.FormValue("attachment-count"))
		for i := 1; i <= n && i <= 100; i++ {
			for _, fh := range form.File["attachment-"+strconv.Itoa(i)] {
				f := service.InboundFile{Name: fh.Filename, ContentType: fh.Header.Get("Content-Type"), Size: fh.Size}
				if fh.Size <= 10<<20 {
					if r, err := fh.Open(); err == nil {
						f.Data, _ = io.ReadAll(io.LimitReader(r, fh.Size))
						r.Close()
					}
				}
				in.Files = append(in.Files, f)
			}
		}
	}
	m, err := s.mailbox.Receive(c.Context(), in)
	switch {
	case errors.Is(err, mail.ErrBadSignature):
		return fiber.NewError(fiber.StatusUnauthorized, err.Error())
	case errors.Is(err, service.ErrMailboxNotAccepted):
		// 406 tells Mailgun not to retry.
		return fiber.NewError(fiber.StatusNotAcceptable, err.Error())
	case err != nil:
		return err
	}
	return c.JSON(fiber.Map{"id": m.ID})
}

func (s *panel) mailboxSettings(c fiber.Ctx) error {
	v, err := s.mailbox.Settings(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (s *panel) mailboxPutSettings(c fiber.Ctx) error {
	var in service.MailboxSettingsInput
	if err := decode(c, &in); err != nil {
		return err
	}
	v, err := s.mailbox.UpdateSettings(c.Context(), in)
	if err != nil {
		return err
	}
	return c.JSON(v)
}

type mailAttachmentDTO struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
	Kept        bool   `json:"kept"`
}

type mailAddressDTO struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

type mailDTO struct {
	ID          string              `json:"id"`
	Direction   string              `json:"direction"`
	Folder      string              `json:"folder"`
	Mailbox     string              `json:"mailbox"`
	From        mailAddressDTO      `json:"from"`
	To          []mailAddressDTO    `json:"to"`
	Cc          []mailAddressDTO    `json:"cc"`
	ReplyTo     string              `json:"reply_to"`
	Subject     string              `json:"subject"`
	Snippet     string              `json:"snippet"`
	Text        string              `json:"text,omitempty"`
	HTML        string              `json:"html,omitempty"`
	ThreadKey   string              `json:"thread_key"`
	Status      string              `json:"status"`
	Failure     string              `json:"failure,omitempty"`
	Spam        bool                `json:"spam"`
	Read        bool                `json:"read"`
	SentBy      string              `json:"sent_by,omitempty"`
	CreatedAtMS int64               `json:"created_at_ms"`
	Attachments []mailAttachmentDTO `json:"attachments"`
}

func toMailAddrs(l []domain.MailAddress) []mailAddressDTO {
	out := make([]mailAddressDTO, 0, len(l))
	for _, a := range l {
		out = append(out, mailAddressDTO{Name: a.Name, Address: a.Address})
	}
	return out
}

func toMail(m domain.MailMessage, body bool) mailDTO {
	d := mailDTO{ID: m.ID, Direction: m.Direction, Folder: m.Folder, Mailbox: m.Mailbox,
		From: mailAddressDTO{Name: m.FromName, Address: m.FromAddr}, To: toMailAddrs(m.To), Cc: toMailAddrs(m.Cc),
		ReplyTo: m.ReplyTo, Subject: m.Subject, Snippet: m.Snippet, ThreadKey: m.ThreadKey, Status: m.Status,
		Failure: m.Failure, Spam: m.Spam, Read: m.ReadAtMS != 0, SentBy: m.SentBy, CreatedAtMS: m.CreatedAtMS,
		Attachments: []mailAttachmentDTO{}}
	if body {
		d.Text, d.HTML = m.BodyText, m.BodyHTML
	}
	for _, a := range m.Attachments {
		d.Attachments = append(d.Attachments, mailAttachmentDTO{ID: a.ID, Name: a.Name, ContentType: a.ContentType, Size: a.Size, Kept: a.Kept})
	}
	return d
}

func (s *panel) mailboxList(c fiber.Ctx) error {
	q := domain.MailQuery{Folder: c.Query("folder", domain.MailInbox), Mailbox: strings.Clone(c.Query("mailbox")),
		Search: strings.Clone(c.Query("q")), Unread: c.Query("unread") == "1", Limit: 50}
	if b, err := strconv.ParseInt(c.Query("before"), 10, 64); err == nil {
		q.BeforeMS = b
	}
	v, err := s.mailbox.List(c.Context(), q)
	if err != nil {
		return err
	}
	msgs := make([]mailDTO, 0, len(v.Messages))
	for _, m := range v.Messages {
		msgs = append(msgs, toMail(m, false))
	}
	return c.JSON(fiber.Map{"messages": msgs, "unread": v.Unread, "total": v.Total, "addresses": v.Addresses, "more": len(msgs) == q.Limit})
}

func (s *panel) mailboxOpen(c fiber.Ctx) error {
	m, thread, err := s.mailbox.Open(c.Context(), c.Params("id"))
	if err != nil {
		return err
	}
	th := make([]mailDTO, 0, len(thread))
	for _, t := range thread {
		th = append(th, toMail(t, true))
	}
	return c.JSON(fiber.Map{"message": toMail(m, true), "thread": th})
}

func (s *panel) mailboxChange(c fiber.Ctx) error {
	var in service.MailChange
	if err := decode(c, &in); err != nil {
		return err
	}
	m, err := s.mailbox.Change(c.Context(), c.Params("id"), in)
	if err != nil {
		return err
	}
	return c.JSON(toMail(m, false))
}

func (s *panel) mailboxDelete(c fiber.Ctx) error {
	if err := s.mailbox.Delete(c.Context(), c.Params("id")); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) mailboxSend(c fiber.Ctx) error {
	var d service.MailDraft
	if err := decode(c, &d); err != nil {
		return err
	}
	m, err := s.mailbox.Send(c.Context(), currentUser(c), d)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(toMail(m, true))
}

func (s *panel) mailboxAttachment(c fiber.Ctx) error {
	a, err := s.mailbox.Attachment(c.Context(), c.Params("id"), c.Params("aid"))
	if err != nil {
		return err
	}
	// Always a download: a received file is never rendered by the panel.
	c.Set(fiber.HeaderContentType, "application/octet-stream")
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set(fiber.HeaderContentDisposition, "attachment; filename*=UTF-8''"+url.PathEscape(a.Name))
	return c.Send(a.Data)
}
