package mail

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"testing"
	"time"
)

func sign(key, ts, token string) string {
	m := hmac.New(sha256.New, []byte(key))
	m.Write([]byte(ts + token))
	return hex.EncodeToString(m.Sum(nil))
}

func TestVerifySignature(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ts := strconv.FormatInt(now.Unix(), 10)
	good := sign("key-1", ts, "tok")
	if err := VerifySignature("key-1", ts, "tok", good, now); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string][4]string{
		"wrong key":   {"key-2", ts, "tok", good},
		"wrong token": {"key-1", ts, "other", good},
		"no key":      {"", ts, "tok", good},
		"old":         {"key-1", strconv.FormatInt(now.Add(-time.Hour).Unix(), 10), "tok", sign("key-1", strconv.FormatInt(now.Add(-time.Hour).Unix(), 10), "tok")},
		"not hex":     {"key-1", ts, "tok", "zz"},
	} {
		if VerifySignature(c[0], c[1], c[2], c[3], now) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParseInboundParts(t *testing.T) {
	h := ParseHeaders(`[["Message-Id","<a@x>"],["In-Reply-To","<b@y>"],["References","<r@z> <b@y>"]]`)
	if h.Get("message-id") != "<a@x>" || len(MessageIDs(h.Get("References"))) != 2 {
		t.Fatalf("headers %v", h)
	}
	l := ParseList(`"Nino B" <Nino@Example.GE>, plain@example.com`)
	if len(l) != 2 || l[0].Name != "Nino B" || l[0].Address != "nino@example.ge" {
		t.Fatalf("list %+v", l)
	}
}
