package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/mail"
	"github.com/xenycx/rivetpanel/internal/oauth"
	"github.com/xenycx/rivetpanel/internal/service"
)

// forward builds a Mailgun route forward() request signed with key.
func forward(t *testing.T, key, token string, fields map[string]string, file string) ([]byte, string) {
	t.Helper()
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + token))
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	all := map[string]string{"timestamp": ts, "token": token, "signature": hex.EncodeToString(mac.Sum(nil))}
	for k, v := range fields {
		all[k] = v
	}
	for k, v := range all {
		w.WriteField(k, v)
	}
	if file != "" {
		w.WriteField("attachment-count", "1")
		fw, _ := w.CreateFormFile("attachment-1", "../invoice.pdf")
		fw.Write([]byte(file))
	}
	w.Close()
	return b.Bytes(), w.FormDataContentType()
}

type mailListDTO struct {
	Messages []struct {
		ID, Folder, Subject, Snippet, Mailbox, Direction string
		Read                                             bool
		From                                             struct{ Name, Address string }
		Attachments                                      []struct {
			ID, Name string
			Kept     bool
		}
	} `json:"messages"`
	Unread map[string]int `json:"unread"`
}

// Mail Mailgun forwards lands in the inbox once signed for a mailbox address;
// a reply goes out from that address, threaded, and shows in Sent.
func TestMailbox(t *testing.T) {
	e := newEnv(t)
	fm := newFakeMailgun(t)
	o := &service.OAuthService{Store: e.db, Auth: e.auth, Keys: e.bots.Keys, Providers: map[string]oauth.Provider{}, States: oauth.NewStateStore()}
	st := &service.SettingsService{Store: e.db, Keys: e.bots.Keys, OAuth: o, Auth: e.auth, Env: service.EnvSettings{Production: true}}
	ms := &service.MailService{Settings: st, Recipients: e.db, Client: &mail.Client{BaseURL: fm.srv.URL}}
	mb := &service.MailboxService{Store: e.db, Keys: e.bots.Keys, Mail: ms, PublicURL: func() string { return "https://panel.example.com" }}
	e.app = New(Deps{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), DB: e.db, Auth: e.auth, Bots: e.bots, OAuth: o, Settings: st,
		Mail: ms, MailPrefs: e.db, Mailbox: mb, SecureCookies: true})
	admin := e.user("root@x.io", domain.RoleAdmin)
	u := e.user("user@x.io", domain.RoleUser)
	anon := &client{e: e}
	configureMail(t, admin, nil)

	u.mustStatus(403, "GET", "/api/v1/mailbox/messages", nil)
	var set service.MailboxSettings
	json.Unmarshal(admin.mustStatus(200, "PUT", "/api/v1/mailbox/settings", map[string]any{
		"addresses": []string{"Support@Example.com", "support@example.com"}, "display_name": "Example Support", "webhook_key": "whsec-1"}), &set)
	if len(set.Addresses) != 1 || set.Addresses[0] != "support@example.com" || !set.KeySet || !set.MailReady || set.InboundURL != "https://panel.example.com/api/v1/mailbox/inbound" {
		t.Fatalf("settings: %+v", set)
	}
	raw, _ := json.Marshal(set)
	if strings.Contains(string(raw), "whsec-1") {
		t.Fatal("the signing key leaked")
	}

	msg := map[string]string{"recipient": "support@example.com", "from": "Ana <ana@customer.ge>", "subject": "Help with my bot",
		"body-plain": "Hi,\nmy bot stops.\n\n> quoted", "body-html": "<p>Hi</p><img src=https://track.example/x.gif>",
		"message-headers": `[["Message-Id","<m1@customer.ge>"],["To","support@example.com"],["From","Ana <ana@customer.ge>"]]`}

	// Wrong key, wrong recipient.
	body, ct := forward(t, "nope", "tok-0", msg, "")
	if r, _ := anon.raw("POST", "/api/v1/mailbox/inbound", body, ct); r.StatusCode != 401 {
		t.Fatalf("bad signature: %d", r.StatusCode)
	}
	other := map[string]string{"recipient": "sales@example.com", "from": "x@y.z", "subject": "x"}
	body, ct = forward(t, "whsec-1", "tok-1", other, "")
	if r, _ := anon.raw("POST", "/api/v1/mailbox/inbound", body, ct); r.StatusCode != 406 {
		t.Fatalf("other recipient: %d", r.StatusCode)
	}

	body, ct = forward(t, "whsec-1", "tok-2", msg, "PDFDATA")
	if r, b := anon.raw("POST", "/api/v1/mailbox/inbound", body, ct); r.StatusCode != 200 {
		t.Fatalf("inbound: %d %s", r.StatusCode, b)
	}
	// A replayed token is refused; a retry with a new token is not stored twice.
	if r, _ := anon.raw("POST", "/api/v1/mailbox/inbound", body, ct); r.StatusCode != 401 {
		t.Fatalf("replay: %d", r.StatusCode)
	}
	body, ct = forward(t, "whsec-1", "tok-3", msg, "PDFDATA")
	if r, _ := anon.raw("POST", "/api/v1/mailbox/inbound", body, ct); r.StatusCode != 200 {
		t.Fatalf("retry: %d", r.StatusCode)
	}

	var inbox mailListDTO
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/mailbox/messages?folder=inbox", nil), &inbox)
	if len(inbox.Messages) != 1 || inbox.Unread["inbox"] != 1 {
		t.Fatalf("inbox: %+v", inbox)
	}
	m := inbox.Messages[0]
	if m.From.Address != "ana@customer.ge" || m.From.Name != "Ana" || m.Snippet != "Hi, my bot stops." || m.Read {
		t.Fatalf("message: %+v", m)
	}
	var open struct {
		Message struct {
			HTML        string
			Attachments []struct {
				ID, Name string
				Kept     bool
			}
		}
	}
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/mailbox/messages/"+m.ID, nil), &open)
	if a := open.Message.Attachments; len(a) != 1 || a[0].Name != "invoice.pdf" || !a[0].Kept || open.Message.HTML == "" {
		t.Fatalf("opened: %+v", open)
	}
	r, data := admin.raw("GET", "/api/v1/mailbox/messages/"+m.ID+"/attachments/"+open.Message.Attachments[0].ID, nil, "")
	if string(data) != "PDFDATA" || r.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("attachment: %q %s", data, r.Header.Get("Content-Type"))
	}
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/mailbox/messages?folder=inbox", nil), &inbox)
	if inbox.Unread["inbox"] != 0 || !inbox.Messages[0].Read {
		t.Fatalf("not read: %+v", inbox)
	}

	// Reply.
	expect400(t, admin, "POST", "/api/v1/mailbox/messages", map[string]any{"from": "noreply@example.com", "to": []string{"ana@customer.ge"}, "subject": "x", "text": "y"}, "mailbox addresses")
	admin.mustStatus(201, "POST", "/api/v1/mailbox/messages", map[string]any{"from": "support@example.com", "to": []string{"ana@customer.ge"},
		"subject": "Re: Help with my bot", "text": "Restart it.", "reply_to_id": m.ID})
	sent := fm.next(t)
	if sent["from"] != "Example Support <support@example.com>" || sent["to"] != "ana@customer.ge" || sent["h:In-Reply-To"] != "<m1@customer.ge>" ||
		sent["h:References"] != "<m1@customer.ge>" || sent["text"] != "Restart it." {
		t.Fatalf("sent: %v", sent)
	}
	var outbox mailListDTO
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/mailbox/messages?folder=sent", nil), &outbox)
	if len(outbox.Messages) != 1 || outbox.Messages[0].Direction != "out" {
		t.Fatalf("sent folder: %+v", outbox)
	}
	var thread struct {
		Thread []json.RawMessage `json:"thread"`
	}
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/mailbox/messages/"+m.ID, nil), &thread)
	if len(thread.Thread) != 2 {
		t.Fatalf("thread: %d", len(thread.Thread))
	}

	// Their answer to our reply joins the thread.
	msg["message-headers"] = `[["Message-Id","<m2@customer.ge>"],["In-Reply-To","<1@mg.example.com>"]]`
	body, ct = forward(t, "whsec-1", "tok-4", msg, "")
	anon.raw("POST", "/api/v1/mailbox/inbound", body, ct)
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/mailbox/messages/"+m.ID, nil), &thread)
	if len(thread.Thread) != 3 {
		t.Fatalf("thread after answer: %d", len(thread.Thread))
	}

	admin.mustStatus(200, "PATCH", "/api/v1/mailbox/messages/"+m.ID, map[string]any{"folder": "archive"})
	expect400(t, admin, "PATCH", "/api/v1/mailbox/messages/"+m.ID, map[string]any{"folder": "sent"}, "Inbox, Archive or Spam")
	admin.mustStatus(204, "DELETE", "/api/v1/mailbox/messages/"+m.ID, nil)
	admin.mustStatus(404, "GET", "/api/v1/mailbox/messages/"+m.ID, nil)
}
