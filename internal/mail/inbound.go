package mail

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/mail"
	"strconv"
	"strings"
	"time"
)

// ErrBadSignature means an inbound request was not signed by Mailgun with
// the configured webhook signing key, or is too old.
var ErrBadSignature = errors.New("the request is not signed by Mailgun")

// SignatureWindow is how far a Mailgun timestamp may be from now.
const SignatureWindow = 15 * time.Minute

// VerifySignature checks Mailgun's webhook signature: the hex HMAC-SHA256 of
// timestamp+token under the HTTP webhook signing key.
func VerifySignature(key, timestamp, token, signature string, now time.Time) error {
	if key == "" || timestamp == "" || token == "" || signature == "" || len(token) > 256 {
		return ErrBadSignature
	}
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || math.Abs(now.Sub(time.Unix(ts, 0)).Seconds()) > SignatureWindow.Seconds() {
		return ErrBadSignature
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(timestamp + token))
	want := mac.Sum(nil)
	got, err := hex.DecodeString(strings.TrimSpace(signature))
	if err != nil || !hmac.Equal(want, got) {
		return ErrBadSignature
	}
	return nil
}

// Headers are a message's headers in order, as Mailgun's "message-headers"
// field lists them.
type Headers [][2]string

// ParseHeaders reads Mailgun's message-headers JSON ([["Name","value"],…]).
func ParseHeaders(s string) Headers {
	var raw [][]string
	if json.Unmarshal([]byte(s), &raw) != nil {
		return nil
	}
	out := make(Headers, 0, len(raw))
	for _, h := range raw {
		if len(h) == 2 {
			out = append(out, [2]string{h[0], h[1]})
		}
	}
	return out
}

// Get returns the first value of a header, case-insensitively.
func (h Headers) Get(name string) string {
	for _, kv := range h {
		if strings.EqualFold(kv[0], name) {
			return strings.TrimSpace(kv[1])
		}
	}
	return ""
}

// Address is a parsed name and address.
type Address struct {
	Name    string
	Address string
}

// ParseList reads an address list ("A <a@x>, b@y"). Unreadable entries are
// skipped.
func ParseList(s string) []Address {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if list, err := mail.ParseAddressList(s); err == nil {
		out := make([]Address, 0, len(list))
		for _, a := range list {
			out = append(out, Address{Name: a.Name, Address: strings.ToLower(a.Address)})
		}
		return out
	}
	var out []Address
	for _, part := range strings.Split(s, ",") {
		if a, err := mail.ParseAddress(strings.TrimSpace(part)); err == nil {
			out = append(out, Address{Name: a.Name, Address: strings.ToLower(a.Address)})
		}
	}
	return out
}

// MessageIDs splits a References or In-Reply-To header into ids.
func MessageIDs(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		if strings.HasPrefix(f, "<") && strings.HasSuffix(f, ">") && len(f) > 2 {
			out = append(out, f)
		}
	}
	return out
}
