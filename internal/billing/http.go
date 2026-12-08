package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// maxResponse bounds what the panel reads from a bank.
const maxResponse = 1 << 20

// call is one HTTP request to a bank.
type call struct {
	method string
	url    string
	header map[string]string
	json   any       // JSON body (nil = none, unless form is set)
	form   string    // form-encoded body
	basic  [2]string // HTTP basic credentials
	out    any       // decoded JSON response on success
}

// errTransport marks a failure to get an answer (connection, timeout).
type errTransport struct{ err error }

func (e errTransport) Error() string {
	return "the payment provider could not be reached: " + e.err.Error()
}
func (e errTransport) Unwrap() error { return e.err }

// isTransport reports whether err means no answer came back.
func isTransport(err error) bool {
	var t errTransport
	return errors.As(err, &t)
}

// do sends c. A non-2xx answer is a *ProviderError carrying the bank's
// message; the raw body is returned too for callers that read error fields.
func do(ctx context.Context, client *http.Client, c call) (int, []byte, error) {
	var body io.Reader
	ctype := ""
	switch {
	case c.json != nil:
		b, err := json.Marshal(c.json)
		if err != nil {
			return 0, nil, err
		}
		body, ctype = bytes.NewReader(b), "application/json"
	case c.form != "":
		body, ctype = strings.NewReader(c.form), "application/x-www-form-urlencoded"
	}
	req, err := http.NewRequestWithContext(ctx, c.method, c.url, body)
	if err != nil {
		return 0, nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.Header.Set("Accept", "application/json")
	for k, v := range c.header {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	if c.basic[0] != "" {
		req.SetBasicAuth(c.basic[0], c.basic[1])
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, errTransport{err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return resp.StatusCode, nil, errTransport{err}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.StatusCode, raw, &ProviderError{Status: resp.StatusCode, Message: errorMessage(raw, resp.Status)}
	}
	if c.out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, c.out); err != nil {
			return resp.StatusCode, raw, fmt.Errorf("the payment provider sent an unreadable answer: %w", err)
		}
	}
	return resp.StatusCode, raw, nil
}

// errorMessage picks a readable message from a bank's error body.
func errorMessage(raw []byte, fallback string) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		for _, k := range []string{"userMessage", "developerMessage", "message", "error_description", "detail", "title", "error"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return truncate(strings.TrimSpace(s), 300)
			}
		}
	}
	if s := strings.TrimSpace(string(raw)); s != "" && len(s) < 200 && !strings.Contains(s, "<") {
		return s
	}
	return fallback
}
