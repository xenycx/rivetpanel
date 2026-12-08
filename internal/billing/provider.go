// Package billing holds the payment provider extensions: one adapter per
// payment provider (TBC Bank, Bank of Georgia, bank transfer and, in
// development, a test provider) behind one interface. The panel's billing
// service (internal/service/billing.go) decides what to charge and when; a
// provider only talks to its bank.
//
// Providers never see or store card numbers: customers enter cards on the
// bank's own checkout page, and the panel keeps only the bank's token for a
// saved card.
package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Field types for provider settings.
const (
	FieldString  = "string"
	FieldSecret  = "secret" // write-only; sealed with the panel keyring
	FieldBoolean = "boolean"
	FieldEnum    = "enum"
	FieldText    = "text" // multi-line
	FieldNumber  = "number"
)

// Field is one setting an administrator fills in.
type Field struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Options     []string `json:"options,omitempty"`
	Default     string   `json:"default,omitempty"`
}

// Features says what a provider can do; the billing service and the
// interface adapt to it.
type Features struct {
	Checkout       bool `json:"checkout"`         // a hosted payment page the customer is sent to
	SavedCards     bool `json:"saved_cards"`      // saves a card and charges it later without the customer
	FixedAmount    bool `json:"fixed_amount"`     // a saved card is charged only the amount it was saved with
	ZeroAmountCard bool `json:"zero_amount_card"` // saves a card without taking money
	Refunds        bool `json:"refunds"`
	PartialRefunds bool `json:"partial_refunds"`
	Callbacks      bool `json:"callbacks"` // the provider notifies the panel's callback address
}

// Descriptor describes one payment provider extension.
type Descriptor struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Publisher   string   `json:"publisher"`
	Version     string   `json:"version"`
	Description string   `json:"description"`
	Docs        string   `json:"docs"`  // the panel guide page
	Hosts       []string `json:"hosts"` // the only hosts it connects to
	Fields      []Field  `json:"fields"`
	Features    Features `json:"features"`
	// DevOnly providers are offered only when the panel runs with
	// RIVET_ENV=development.
	DevOnly bool `json:"dev_only,omitempty"`
	// New builds a provider from its configuration.
	New func(Config) (Provider, error) `json:"-"`
}

// Config is a provider's settings, secrets included, as the billing service
// opens them.
type Config struct {
	Settings  map[string]string
	Secrets   map[string]string
	HTTP      *http.Client
	PublicURL string // the panel's public address, for pages it serves
}

// Setting returns a setting or its default.
func (c Config) Setting(d Descriptor, key string) string {
	if v := strings.TrimSpace(c.Settings[key]); v != "" {
		return v
	}
	for _, f := range d.Fields {
		if f.Key == key {
			return f.Default
		}
	}
	return ""
}

// Bool reads a boolean setting.
func (c Config) Bool(d Descriptor, key string) bool {
	v, _ := strconv.ParseBool(c.Setting(d, key))
	return v
}

// CheckoutRequest opens the provider's payment page.
type CheckoutRequest struct {
	PaymentID   string // the panel's payment id (a UUID); sent as the merchant's reference
	AmountMinor int64
	Currency    string
	Description string
	ReturnURL   string // where the bank sends the customer afterwards
	CallbackURL string // where the bank notifies the panel
	SaveCard    bool
	Language    string // "ka" or "en"
}

// CheckoutResult is where to send the customer.
type CheckoutResult struct {
	Ref         string
	RedirectURL string
	Warning     string // something to log that did not stop the checkout
}

// ChargeRequest charges a saved card without the customer.
type ChargeRequest struct {
	PaymentID   string
	Token       string
	AmountMinor int64
	Currency    string
	CallbackURL string
	Description string
}

// SavedCard is a card the provider saved during a payment.
type SavedCard struct {
	Token            string
	Mask             string
	Expiry           string
	BoundAmountMinor *int64
	BoundCurrency    string
}

// PaymentStatus is what the provider reports for one payment. Status is a
// domain payment state.
type PaymentStatus struct {
	Ref           string
	Status        string
	AmountMinor   int64
	RefundedMinor int64
	Failure       string
	Card          *SavedCard
}

// CallbackRequest is an incoming notification.
type CallbackRequest struct {
	Body     []byte
	Header   func(string) string
	RemoteIP string
}

// Provider talks to one bank.
type Provider interface {
	// Check verifies the credentials (for "Test connection").
	Check(ctx context.Context) error
	CreateCheckout(ctx context.Context, r CheckoutRequest) (CheckoutResult, error)
	// Charge charges a saved card. A declined card is a PaymentStatus with
	// Status failed, not an error. ErrUncertain means the request may have
	// reached the bank.
	Charge(ctx context.Context, r ChargeRequest) (PaymentStatus, error)
	Status(ctx context.Context, ref string) (PaymentStatus, error)
	// Refund returns amountMinor of a payment (the whole amount when it
	// equals the payment).
	Refund(ctx context.Context, ref string, amountMinor, paymentMinor int64, currency string) error
	DeleteCard(ctx context.Context, token string) error
	// Callback authenticates a notification and returns the payment it is
	// about. The billing service always asks the provider for the status
	// itself; a notification only says when to ask.
	Callback(ctx context.Context, r CallbackRequest) (ref string, err error)
}

// Errors providers return.
var (
	ErrNotSupported = errors.New("the payment provider does not support this")
	ErrBadCallback  = errors.New("the notification could not be verified")
	ErrUncertain    = errors.New("the payment provider did not answer; the request may have reached it")
)

// ProviderError is an error the bank answered with, safe to show.
type ProviderError struct {
	Status  int
	Message string
}

func (e *ProviderError) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("the payment provider refused the request (%d): %s", e.Status, e.Message)
	}
	return "the payment provider refused the request: " + e.Message
}

var registry = map[string]Descriptor{}

// Register adds a provider extension. Called from init.
func Register(d Descriptor) {
	if _, dup := registry[d.ID]; dup {
		panic("billing provider registered twice: " + d.ID)
	}
	registry[d.ID] = d
}

// Providers lists the registered providers by name (development-only ones
// only when dev is set).
func Providers(dev bool) []Descriptor {
	out := make([]Descriptor, 0, len(registry))
	for _, d := range registry {
		if d.DevOnly && !dev {
			continue
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Lookup finds a provider.
func Lookup(id string, dev bool) (Descriptor, bool) {
	d, ok := registry[id]
	if !ok || (d.DevOnly && !dev) {
		return Descriptor{}, false
	}
	return d, true
}

// NewHTTPClient is the client providers use: bounded, no cookies.
func NewHTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second}
}

// FormatMinor writes an amount in minor units as a decimal ("12.50").
func FormatMinor(minor int64) string {
	sign := ""
	if minor < 0 {
		sign, minor = "-", -minor
	}
	return fmt.Sprintf("%s%d.%02d", sign, minor/100, minor%100)
}

// ParseMinor reads a decimal amount ("12.5", "12.50", "12") as minor units.
func ParseMinor(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 2 {
		// Banks send at most two decimals; anything further must be zeros.
		if strings.Trim(frac[2:], "0") != "" {
			return 0, fmt.Errorf("amount %q has more than two decimals", s)
		}
		frac = frac[:2]
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("amount %q: %w", s, err)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("amount %q: %w", s, err)
	}
	v := w*100 + f
	if neg {
		v = -v
	}
	return v, nil
}

// Amount is a JSON amount a bank may send as a number or a string.
type Amount string

// UnmarshalJSON accepts 12.5, "12.5" and null.
func (a *Amount) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "null" {
		s = ""
	}
	*a = Amount(s)
	return nil
}

// Minor converts the amount to minor units (0 when absent or unreadable).
func (a Amount) Minor() int64 {
	v, err := ParseMinor(string(a))
	if err != nil {
		return 0
	}
	return v
}

// decimal is a JSON number written from minor units without float rounding.
type decimal int64

func (d decimal) MarshalJSON() ([]byte, error) { return []byte(FormatMinor(int64(d))), nil }

// truncate cuts s to n bytes on a rune boundary.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8Start(s[n]) {
		n--
	}
	return s[:n]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// ascii keeps printable ASCII (TBC's statement text allows nothing else).
func ascii(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0x20 && r < 0x7f {
			b.WriteRune(r)
		}
	}
	return b.String()
}
