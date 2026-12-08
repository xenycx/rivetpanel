package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
)

// TBC Bank's E-Commerce (TBC Checkout) API: https://developers.tbcbank.ge.
// Every request carries the developer app's "apikey" header; a Bearer
// token comes from the merchant's client id and secret and lasts a day.
// Callbacks carry only {"PaymentId": "..."} and are not signed, so the
// panel always asks for the status and, by default, accepts callbacks only
// from TBC's published addresses.

const tbcBase = "https://api.tbcbank.ge"

// TBCCallbackIPs are the addresses TBC sends callbacks from.
var TBCCallbackIPs = []string{"193.104.20.44", "193.104.20.45", "185.52.80.44", "185.52.80.45"}

// TBC payment methods (the "methods" setting).
var tbcMethods = map[string]int{"card": 5, "qr": 4, "internet_bank": 7, "installment": 8, "apple_pay": 9, "google_pay": 14}

var tbcDescriptor = Descriptor{
	ID:          "tbc",
	Name:        "TBC Bank",
	Publisher:   "RivetPanel",
	Version:     "1.0.0",
	Description: "Card payments through TBC Bank's E-Commerce checkout (tpay), with saved cards for automatic renewals.",
	Docs:        "/docs/billing/tbc",
	Hosts:       []string{"api.tbcbank.ge"},
	Features: Features{Checkout: true, SavedCards: true, ZeroAmountCard: true, Refunds: true, PartialRefunds: true,
		Callbacks: true},
	Fields: []Field{
		{Key: "api_key", Label: "API key (apikey)", Type: FieldSecret, Required: true,
			Description: "From your app on developers.tbcbank.ge (My apps → the app with the E-Commerce product)."},
		{Key: "client_id", Label: "Client ID", Type: FieldString, Required: true,
			Description: "From the merchant dashboard (ecom.tbcpayments.ge → Website Management → Details)."},
		{Key: "client_secret", Label: "Client secret", Type: FieldSecret, Required: true,
			Description: "From the same page as the Client ID."},
		{Key: "methods", Label: "Payment methods", Type: FieldString, Default: "card",
			Description: "Comma-separated: card, google_pay, apple_pay, internet_bank, qr, installment. Each needs activation by TBC. A checkout that saves a card shows only card (and Google Pay where TBC allows it)."},
		{Key: "language", Label: "Checkout language", Type: FieldEnum, Options: []string{"KA", "EN"}, Default: "KA"},
		{Key: "statement_text", Label: "Statement text (optional)", Type: FieldString,
			Description: "Up to 25 Latin characters shown on the customer's card statement (TBC's \"extra\" field)."},
		{Key: "expiration_minutes", Label: "Checkout lifetime (minutes)", Type: FieldNumber, Default: "30",
			Description: "How long the payment page stays open."},
		{Key: "restrict_callbacks", Label: "Accept callbacks only from TBC's addresses", Type: FieldBoolean, Default: "true",
			Description: "193.104.20.44, 193.104.20.45, 185.52.80.44 and 185.52.80.45. Turn off only if a proxy in front of the panel hides the caller's address and you cannot pass it through."},
	},
}

func init() {
	tbcDescriptor.New = newTBC
	Register(tbcDescriptor)
}

type tbcProvider struct {
	cfg     Config
	base    string
	mu      sync.Mutex
	token   string
	expires time.Time
}

func newTBC(cfg Config) (Provider, error) {
	if cfg.HTTP == nil {
		cfg.HTTP = NewHTTPClient()
	}
	for _, k := range []string{"api_key", "client_secret"} {
		if cfg.Secrets[k] == "" {
			return nil, fmt.Errorf("TBC: %s is not set", k)
		}
	}
	if cfg.Setting(tbcDescriptor, "client_id") == "" {
		return nil, fmt.Errorf("TBC: client_id is not set")
	}
	base := tbcBase
	if b := cfg.Settings["_base_url"]; b != "" { // tests only
		base = b
	}
	return &tbcProvider{cfg: cfg, base: base}, nil
}

func (p *tbcProvider) accessToken(ctx context.Context, renew bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !renew && p.token != "" && time.Now().Before(p.expires) {
		return p.token, nil
	}
	form := url.Values{"client_id": {p.cfg.Setting(tbcDescriptor, "client_id")}, "client_secret": {p.cfg.Secrets["client_secret"]}}
	var out struct {
		AccessToken string          `json:"access_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
	}
	status, _, err := do(ctx, p.cfg.HTTP, call{method: "POST", url: p.base + "/v1/tpay/access-token",
		header: map[string]string{"apikey": p.cfg.Secrets["api_key"]}, form: form.Encode(), out: &out})
	switch {
	case status == 400:
		// TBC documents 400 here as wrong merchant credentials.
		return "", fmt.Errorf("TBC refused the Client ID or Client secret (400). They are the merchant credentials from ecom.tbcpayments.ge → Website Management → Details, not the developer app's ID or secret: %w", err)
	case status == 401 || status == 403:
		return "", fmt.Errorf("TBC refused the API key (%d). Use the API key of a developer app that has the E-Commerce product and is Active: %w", status, err)
	case err != nil:
		return "", fmt.Errorf("TBC sign-in: %w", err)
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("TBC sign-in returned no token")
	}
	ttl := time.Hour
	if n, err := strconv.ParseInt(strings.Trim(string(out.ExpiresIn), `"`), 10, 64); err == nil && n > 120 && n <= 86400 {
		ttl = time.Duration(n)*time.Second - time.Minute
	}
	p.token, p.expires = out.AccessToken, time.Now().Add(ttl)
	return p.token, nil
}

// api sends an authenticated request, signing in again once on 401.
func (p *tbcProvider) api(ctx context.Context, c call) (int, []byte, error) {
	for attempt := 0; ; attempt++ {
		tok, err := p.accessToken(ctx, attempt > 0)
		if err != nil {
			return 0, nil, err
		}
		c.header = map[string]string{"apikey": p.cfg.Secrets["api_key"], "Authorization": "Bearer " + tok}
		c.url = p.base + c.url
		status, raw, err := do(ctx, p.cfg.HTTP, c)
		if status == 401 && attempt == 0 {
			c.url = strings.TrimPrefix(c.url, p.base)
			continue
		}
		return status, raw, err
	}
}

func (p *tbcProvider) Check(ctx context.Context) error {
	_, err := p.accessToken(ctx, true)
	return err
}

func (p *tbcProvider) methods(saveCard bool) []int {
	var out []int
	for _, m := range strings.Split(p.cfg.Setting(tbcDescriptor, "methods"), ",") {
		id, ok := tbcMethods[strings.TrimSpace(strings.ToLower(m))]
		if !ok {
			continue
		}
		// TBC refuses saving a card with QR, Apple Pay and installments.
		if saveCard && (id == 4 || id == 9 || id == 8 || id == 7) {
			continue
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		out = []int{5}
	}
	return out
}

type tbcAmount struct {
	Currency string  `json:"currency"`
	Total    decimal `json:"total"`
}

type tbcLink struct {
	URI    string `json:"uri"`
	Method string `json:"method"`
	Rel    string `json:"rel"`
}

type tbcCard struct {
	RecID      string `json:"recId"`
	CardMask   string `json:"cardMask"`
	ExpiryDate string `json:"expiryDate"`
}

type tbcPayment struct {
	PayID           string    `json:"payId"`
	Status          string    `json:"status"`
	Amount          Amount    `json:"amount"`
	ConfirmedAmount Amount    `json:"confirmedAmount"`
	ReturnedAmount  Amount    `json:"returnedAmount"`
	Links           []tbcLink `json:"links"`
	RecID           string    `json:"recId"`
	RecurringCard   *tbcCard  `json:"recurringCard"`
	ResultCode      string    `json:"resultCode"`
	CardNumber      string    `json:"paymentCardNumber"`
	CardNumberAlt   string    `json:"PaymentCardNumber"`
	UserMessage     string    `json:"userMessage"`
	DeveloperMsg    string    `json:"developerMessage"`
}

func (p *tbcProvider) CreateCheckout(ctx context.Context, r CheckoutRequest) (CheckoutResult, error) {
	lang := strings.ToUpper(p.cfg.Setting(tbcDescriptor, "language"))
	if r.Language != "" {
		lang = strings.ToUpper(r.Language)
	}
	if lang != "EN" {
		lang = "KA"
	}
	exp, _ := strconv.Atoi(p.cfg.Setting(tbcDescriptor, "expiration_minutes"))
	if exp < 5 || exp > 1440 {
		exp = 30
	}
	body := map[string]any{
		"amount":            tbcAmount{Currency: r.Currency, Total: decimal(r.AmountMinor)},
		"returnurl":         r.ReturnURL,
		"callbackUrl":       r.CallbackURL,
		"methods":           p.methods(r.SaveCard),
		"merchantPaymentId": r.PaymentID,
		"language":          lang,
		"expirationMinutes": exp,
		"description":       truncate(r.Description, 30),
	}
	if r.SaveCard {
		body["saveCard"] = true
	}
	if t := truncate(ascii(p.cfg.Setting(tbcDescriptor, "statement_text")), 25); t != "" {
		body["extra"] = t
	}
	var out tbcPayment
	if _, _, err := p.api(ctx, call{method: "POST", url: "/v1/tpay/payments", json: body, out: &out}); err != nil {
		return CheckoutResult{}, err
	}
	res := CheckoutResult{Ref: out.PayID}
	for _, l := range out.Links {
		if l.Rel == "approval_url" {
			res.RedirectURL = l.URI
		}
	}
	if res.Ref == "" || res.RedirectURL == "" {
		return CheckoutResult{}, fmt.Errorf("TBC did not return a payment page")
	}
	return res, nil
}

// tbcState maps TBC's payment status to a payment state.
func tbcState(s string) string {
	switch strings.ToLower(s) {
	case "succeeded", "returned", "partialreturned":
		return domain.PaySucceeded
	case "failed":
		return domain.PayFailed
	case "expired":
		return domain.PayExpired
	}
	return domain.PayPending // Created, Processing, WaitingConfirm, *Processing
}

func (p *tbcProvider) status(out tbcPayment) PaymentStatus {
	st := PaymentStatus{Ref: out.PayID, Status: tbcState(out.Status), AmountMinor: out.Amount.Minor()}
	switch strings.ToLower(out.Status) {
	case "returned":
		st.RefundedMinor = st.AmountMinor
	case "partialreturned":
		st.RefundedMinor = out.ReturnedAmount.Minor()
	}
	if st.Status == domain.PayFailed {
		st.Failure = tbcFailure(out.ResultCode, out.UserMessage)
	}
	card := out.RecurringCard
	if card == nil && out.RecID != "" {
		card = &tbcCard{RecID: out.RecID}
	}
	if card != nil && card.RecID != "" && st.Status == domain.PaySucceeded {
		mask := card.CardMask
		if mask == "" {
			mask = firstNonEmpty(out.CardNumber, out.CardNumberAlt)
		}
		st.Card = &SavedCard{Token: card.RecID, Mask: mask, Expiry: card.ExpiryDate}
	}
	return st
}

func tbcFailure(code, msg string) string {
	switch code {
	case "decline_not_sufficient_funds":
		return "Not enough funds on the card."
	case "decline_expired_card":
		return "The card has expired."
	case "decline_restricted_card", "decline_card_not_effective":
		return "The card cannot be used for this payment."
	case "decline_invalid_card_number":
		return "The card number is not valid."
	case "decline_suspected_fraud":
		return "The bank declined the payment."
	case "decline_general", "check_with_acquirer":
		return "The bank declined the payment (" + code + ")."
	}
	if msg != "" {
		return truncate(msg, 300)
	}
	if code != "" {
		return "Declined (" + code + ")."
	}
	return "The payment failed."
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func (p *tbcProvider) Status(ctx context.Context, ref string) (PaymentStatus, error) {
	var out tbcPayment
	if _, _, err := p.api(ctx, call{method: "GET", url: "/v1/tpay/payments/" + url.PathEscape(ref), out: &out}); err != nil {
		return PaymentStatus{}, err
	}
	if out.PayID == "" {
		out.PayID = ref
	}
	return p.status(out), nil
}

func (p *tbcProvider) Charge(ctx context.Context, r ChargeRequest) (PaymentStatus, error) {
	body := map[string]any{
		"recId":             r.Token,
		"money":             map[string]any{"amount": decimal(r.AmountMinor), "currency": r.Currency},
		"initiator":         "merchant",
		"merchantPaymentId": r.PaymentID,
	}
	if t := truncate(ascii(p.cfg.Setting(tbcDescriptor, "statement_text")), 25); t != "" {
		body["extra"] = t
	}
	var out tbcPayment
	status, raw, err := p.api(ctx, call{method: "POST", url: "/v1/tpay/payments/execution", json: body, out: &out})
	switch {
	case err != nil && isTransport(err):
		return PaymentStatus{}, fmt.Errorf("%w: %v", ErrUncertain, err)
	case err != nil && status == 400:
		// A decline: TBC answers 400 with a resultCode.
		var e tbcPayment
		_ = json.Unmarshal(raw, &e)
		return PaymentStatus{Ref: e.PayID, Status: domain.PayFailed, Failure: tbcFailure(e.ResultCode, e.UserMessage)}, nil
	case err != nil && status >= 500:
		return PaymentStatus{}, fmt.Errorf("%w: %v", ErrUncertain, err)
	case err != nil:
		return PaymentStatus{}, err
	}
	st := p.status(out)
	if st.AmountMinor == 0 {
		st.AmountMinor = r.AmountMinor
	}
	st.Card = nil // the card is already saved
	return st, nil
}

func (p *tbcProvider) Refund(ctx context.Context, ref string, amountMinor, paymentMinor int64, currency string) error {
	_, _, err := p.api(ctx, call{method: "POST", url: "/v1/tpay/payments/" + url.PathEscape(ref) + "/cancel",
		json: map[string]any{"amount": decimal(amountMinor)}})
	return err
}

func (p *tbcProvider) DeleteCard(ctx context.Context, token string) error {
	_, _, err := p.api(ctx, call{method: "POST", url: "/v1/tpay/payments/" + url.PathEscape(token) + "/delete"})
	return err
}

func (p *tbcProvider) Callback(ctx context.Context, r CallbackRequest) (string, error) {
	if p.cfg.Bool(tbcDescriptor, "restrict_callbacks") {
		ok := false
		for _, ip := range TBCCallbackIPs {
			if r.RemoteIP == ip {
				ok = true
			}
		}
		if !ok {
			return "", fmt.Errorf("%w: TBC callbacks come only from TBC's addresses, not %s", ErrBadCallback, r.RemoteIP)
		}
	}
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadCallback, err)
	}
	for k, v := range m {
		if strings.EqualFold(k, "PaymentId") || strings.EqualFold(k, "payId") {
			if s, ok := v.(string); ok && s != "" && len(s) <= 128 {
				return s, nil
			}
		}
	}
	return "", fmt.Errorf("%w: no PaymentId", ErrBadCallback)
}
