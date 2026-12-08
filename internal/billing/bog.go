package billing

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
)

// Bank of Georgia's Online Payments API: https://api.bog.ge/docs.
// OAuth2 client credentials (HTTP basic) give a Bearer token. Orders are
// created with an Idempotency-Key (the panel's payment id). A card saved
// for automatic payments ("subscription") is charged by
// POST .../orders/{parent_order_id}/subscribe, which repeats the parent
// order's amount: the panel records that amount and asks the customer to
// pay at checkout when a renewal costs something else. Callbacks are signed
// with SHA256withRSA in the Callback-Signature header.

const (
	bogAuthURL = "https://oauth2.bog.ge/auth/realms/bog/protocol/openid-connect/token"
	bogAPI     = "https://api.bog.ge"
)

// BOGCallbackKey is the public key Bank of Georgia publishes for callback
// signatures (api.bog.ge/docs, Payments → Callback). The provider setting
// "public_key" replaces it if the bank rotates it.
const BOGCallbackKey = `-----BEGIN PUBLIC KEY-----
MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAu4RUyAw3+CdkS3ZNILQh
zHI9Hemo+vKB9U2BSabppkKjzjjkf+0Sm76hSMiu/HFtYhqWOESryoCDJoqffY0Q
1VNt25aTxbj068QNUtnxQ7KQVLA+pG0smf+EBWlS1vBEAFbIas9d8c9b9sSEkTrr
TYQ90WIM8bGB6S/KLVoT1a7SnzabjoLc5Qf/SLDG5fu8dH8zckyeYKdRKSBJKvhx
tcBuHV4f7qsynQT+f2UYbESX/TLHwT5qFWZDHZ0YUOUIvb8n7JujVSGZO9/+ll/g
4ZIWhC1MlJgPObDwRkRd8NFOopgxMcMsDIZIoLbWKhHVq67hdbwpAq9K9WMmEhPn
PwIDAQAB
-----END PUBLIC KEY-----`

var bogDescriptor = Descriptor{
	ID:          "bog",
	Name:        "Bank of Georgia",
	Publisher:   "RivetPanel",
	Version:     "1.0.0",
	Description: "Card payments through Bank of Georgia's online payments (Payment Manager), with saved cards for automatic renewals and signed callbacks.",
	Docs:        "/docs/billing/bank-of-georgia",
	Hosts:       []string{"oauth2.bog.ge", "api.bog.ge"},
	Features: Features{Checkout: true, SavedCards: true, FixedAmount: true, Refunds: true, PartialRefunds: true,
		Callbacks: true},
	Fields: []Field{
		{Key: "client_id", Label: "Client ID", Type: FieldString, Required: true,
			Description: "From Bank of Georgia when the business is registered for online payments (Business Manager → online payments)."},
		{Key: "client_secret", Label: "Client secret", Type: FieldSecret, Required: true,
			Description: "Issued with the Client ID. Bank of Georgia cannot change it, so keep it only here."},
		{Key: "language", Label: "Checkout language", Type: FieldEnum, Options: []string{"ka", "en"}, Default: "ka"},
		{Key: "ttl_minutes", Label: "Checkout lifetime (minutes)", Type: FieldNumber, Default: "30",
			Description: "How long the payment page stays open (2–1440)."},
		{Key: "require_signature", Label: "Refuse unsigned callbacks", Type: FieldBoolean, Default: "true",
			Description: "Every callback's Callback-Signature must verify against the bank's public key. The panel asks the bank for the payment's status either way."},
		{Key: "public_key", Label: "Callback public key (optional)", Type: FieldText,
			Description: "Leave empty to use the key the panel ships with. Paste a new PEM key only if Bank of Georgia publishes a different one."},
	},
}

func init() {
	bogDescriptor.New = newBOG
	Register(bogDescriptor)
}

type bogProvider struct {
	cfg     Config
	auth    string
	base    string
	key     *rsa.PublicKey
	mu      sync.Mutex
	token   string
	expires time.Time
}

func newBOG(cfg Config) (Provider, error) {
	if cfg.HTTP == nil {
		cfg.HTTP = NewHTTPClient()
	}
	if cfg.Setting(bogDescriptor, "client_id") == "" || cfg.Secrets["client_secret"] == "" {
		return nil, fmt.Errorf("Bank of Georgia: client_id and client_secret must be set")
	}
	pemText := cfg.Setting(bogDescriptor, "public_key")
	if pemText == "" {
		pemText = BOGCallbackKey
	}
	key, err := ParseRSAPublicKey(pemText)
	if err != nil {
		return nil, fmt.Errorf("Bank of Georgia callback public key: %w", err)
	}
	p := &bogProvider{cfg: cfg, auth: bogAuthURL, base: bogAPI, key: key}
	if b := cfg.Settings["_base_url"]; b != "" { // tests only
		p.auth, p.base = b+"/token", b
	}
	return p, nil
}

// ParseRSAPublicKey reads a PEM public key; the base64 may be on one line.
func ParseRSAPublicKey(text string) (*rsa.PublicKey, error) {
	text = strings.TrimSpace(text)
	body := strings.TrimPrefix(text, "-----BEGIN PUBLIC KEY-----")
	body = strings.TrimSuffix(body, "-----END PUBLIC KEY-----")
	body = strings.Join(strings.Fields(body), "")
	var der []byte
	if blk, _ := pem.Decode([]byte(text)); blk != nil {
		der = blk.Bytes
	} else {
		var err error
		if der, err = base64.StdEncoding.DecodeString(body); err != nil {
			return nil, fmt.Errorf("not a PEM public key")
		}
	}
	k, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	rk, ok := k.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA key")
	}
	return rk, nil
}

func (p *bogProvider) accessToken(ctx context.Context, renew bool) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !renew && p.token != "" && time.Now().Before(p.expires) {
		return p.token, nil
	}
	var out struct {
		AccessToken string          `json:"access_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
	}
	_, _, err := do(ctx, p.cfg.HTTP, call{method: "POST", url: p.auth, form: "grant_type=client_credentials",
		basic: [2]string{p.cfg.Setting(bogDescriptor, "client_id"), p.cfg.Secrets["client_secret"]}, out: &out})
	if err != nil {
		return "", fmt.Errorf("Bank of Georgia sign-in: %w", err)
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("Bank of Georgia sign-in returned no token")
	}
	// The documentation's example expires_in looks like a timestamp, so only
	// a plausible number of seconds is trusted.
	ttl := 5 * time.Minute
	if n, err := strconv.ParseInt(strings.Trim(string(out.ExpiresIn), `"`), 10, 64); err == nil && n > 120 && n <= 86400 {
		ttl = time.Duration(n)*time.Second - time.Minute
	}
	p.token, p.expires = out.AccessToken, time.Now().Add(ttl)
	return p.token, nil
}

func (p *bogProvider) api(ctx context.Context, c call, idem string) (int, []byte, error) {
	path := c.url
	for attempt := 0; ; attempt++ {
		tok, err := p.accessToken(ctx, attempt > 0)
		if err != nil {
			return 0, nil, err
		}
		c.header = map[string]string{"Authorization": "Bearer " + tok, "Idempotency-Key": idem,
			"Accept-Language": p.cfg.Setting(bogDescriptor, "language")}
		c.url = p.base + path
		status, raw, err := do(ctx, p.cfg.HTTP, c)
		if status == 401 && attempt == 0 {
			continue
		}
		return status, raw, err
	}
}

func (p *bogProvider) Check(ctx context.Context) error {
	_, err := p.accessToken(ctx, true)
	return err
}

type bogOrderResponse struct {
	ID    string `json:"id"`
	Links struct {
		Redirect struct {
			Href string `json:"href"`
		} `json:"redirect"`
	} `json:"_links"`
}

func (p *bogProvider) CreateCheckout(ctx context.Context, r CheckoutRequest) (CheckoutResult, error) {
	if r.AmountMinor <= 0 {
		return CheckoutResult{}, fmt.Errorf("%w: Bank of Georgia cannot save a card without a payment", ErrNotSupported)
	}
	ttl, _ := strconv.Atoi(p.cfg.Setting(bogDescriptor, "ttl_minutes"))
	if ttl < 2 || ttl > 1440 {
		ttl = 30
	}
	desc := truncate(r.Description, 100)
	body := map[string]any{
		"callback_url":      r.CallbackURL,
		"external_order_id": r.PaymentID,
		"purchase_units": map[string]any{
			"currency":     r.Currency,
			"total_amount": decimal(r.AmountMinor),
			"basket": []map[string]any{{"product_id": "plan", "description": desc, "quantity": 1,
				"unit_price": decimal(r.AmountMinor)}},
		},
		"redirect_urls":  map[string]string{"success": r.ReturnURL, "fail": r.ReturnURL},
		"payment_method": []string{"card"},
		"ttl":            ttl,
	}
	if r.SaveCard {
		body["save_card"] = "subscription"
	}
	var out bogOrderResponse
	if _, _, err := p.api(ctx, call{method: "POST", url: "/payments/v1/ecommerce/orders", json: body, out: &out}, r.PaymentID); err != nil {
		return CheckoutResult{}, err
	}
	if out.ID == "" || out.Links.Redirect.Href == "" {
		return CheckoutResult{}, fmt.Errorf("Bank of Georgia did not return a payment page")
	}
	res := CheckoutResult{Ref: out.ID, RedirectURL: out.Links.Redirect.Href}
	if r.SaveCard {
		// The documented step that marks the order's card for automatic
		// payments, before the customer is sent to pay.
		if _, _, err := p.api(ctx, call{method: "PUT", url: "/payments/v1/orders/" + url.PathEscape(out.ID) + "/subscriptions"}, ""); err != nil {
			res.Warning = "saving the card for automatic payments: " + err.Error()
		}
	}
	return res, nil
}

type bogReceipt struct {
	OrderID     string `json:"order_id"`
	OrderStatus struct {
		Key string `json:"key"`
	} `json:"order_status"`
	PurchaseUnits struct {
		RequestAmount  Amount `json:"request_amount"`
		TransferAmount Amount `json:"transfer_amount"`
		RefundAmount   Amount `json:"refund_amount"`
		Currency       string `json:"currency_code"`
	} `json:"purchase_units"`
	PaymentDetail struct {
		PayerIdentifier string `json:"payer_identifier"`
		CardExpiry      string `json:"card_expiry_date"`
		SavedCardType   string `json:"saved_card_type"`
		ParentOrderID   string `json:"parent_order_id"`
		Code            string `json:"code"`
		CodeDescription string `json:"code_description"`
	} `json:"payment_detail"`
	RejectReason string `json:"reject_reason"`
}

func bogState(r bogReceipt) string {
	switch r.OrderStatus.Key {
	case "completed", "partial_completed", "refund_requested", "refunded", "refunded_partially":
		return domain.PaySucceeded
	case "rejected", "blocked":
		if r.RejectReason == "expiration" {
			return domain.PayExpired
		}
		return domain.PayFailed
	}
	return domain.PayPending // created, processing, auth_requested
}

func (p *bogProvider) Status(ctx context.Context, ref string) (PaymentStatus, error) {
	var r bogReceipt
	if _, _, err := p.api(ctx, call{method: "GET", url: "/payments/v1/receipt/" + url.PathEscape(ref), out: &r}, ""); err != nil {
		return PaymentStatus{}, err
	}
	if r.OrderID == "" {
		r.OrderID = ref
	}
	st := PaymentStatus{Ref: r.OrderID, Status: bogState(r), AmountMinor: r.PurchaseUnits.RequestAmount.Minor()}
	switch r.OrderStatus.Key {
	case "refunded":
		st.RefundedMinor = st.AmountMinor
	case "refunded_partially":
		st.RefundedMinor = r.PurchaseUnits.RefundAmount.Minor()
	}
	if st.Status == domain.PayFailed {
		st.Failure = firstNonEmpty(r.PaymentDetail.CodeDescription, r.RejectReason, "The payment was declined.")
	}
	// A card saved for automatic payments on this order: the order itself
	// is the parent that later charges name. (The billing service uses it
	// only for checkouts that asked to save a card.)
	if st.Status == domain.PaySucceeded && r.PaymentDetail.SavedCardType == "subscription" {
		amt := st.AmountMinor
		st.Card = &SavedCard{Token: r.OrderID, Mask: r.PaymentDetail.PayerIdentifier, Expiry: r.PaymentDetail.CardExpiry,
			BoundAmountMinor: &amt, BoundCurrency: r.PurchaseUnits.Currency}
	}
	return st, nil
}

func (p *bogProvider) Charge(ctx context.Context, r ChargeRequest) (PaymentStatus, error) {
	body := map[string]any{"external_order_id": r.PaymentID}
	if r.CallbackURL != "" {
		body["callback_url"] = r.CallbackURL
	}
	var out bogOrderResponse
	status, _, err := p.api(ctx, call{method: "POST", url: "/payments/v1/ecommerce/orders/" + url.PathEscape(r.Token) + "/subscribe",
		json: body, out: &out}, r.PaymentID)
	var pe *ProviderError
	switch {
	case err != nil && isTransport(err), err != nil && status >= 500:
		// The Idempotency-Key makes a retry safe, but the panel does not
		// retry on its own: an administrator checks it.
		return PaymentStatus{}, fmt.Errorf("%w: %v", ErrUncertain, err)
	case err != nil && status == 400 && errors.As(err, &pe):
		return PaymentStatus{Status: domain.PayFailed, Failure: pe.Message}, nil
	case err != nil:
		return PaymentStatus{}, err
	}
	if out.ID == "" {
		return PaymentStatus{}, fmt.Errorf("%w: Bank of Georgia returned no order id", ErrUncertain)
	}
	// The charge completes asynchronously: the callback (or the next
	// status check) settles it.
	return PaymentStatus{Ref: out.ID, Status: domain.PayPending, AmountMinor: r.AmountMinor}, nil
}

func (p *bogProvider) Refund(ctx context.Context, ref string, amountMinor, paymentMinor int64, currency string) error {
	body := map[string]any{}
	if amountMinor < paymentMinor {
		body["amount"] = decimal(amountMinor)
	}
	_, _, err := p.api(ctx, call{method: "POST", url: "/payments/v1/payment/refund/" + url.PathEscape(ref), json: body}, "")
	return err
}

func (p *bogProvider) DeleteCard(ctx context.Context, token string) error {
	_, _, err := p.api(ctx, call{method: "DELETE", url: "/payments/v1/charges/card/" + url.PathEscape(token)}, "")
	return err
}

func (p *bogProvider) Callback(ctx context.Context, r CallbackRequest) (string, error) {
	sig := strings.TrimSpace(r.Header("Callback-Signature"))
	switch {
	case sig != "":
		raw, err := base64.StdEncoding.DecodeString(sig)
		if err != nil {
			return "", fmt.Errorf("%w: the signature is not base64", ErrBadCallback)
		}
		sum := sha256.Sum256(r.Body)
		if err := rsa.VerifyPKCS1v15(p.key, crypto.SHA256, sum[:], raw); err != nil {
			return "", fmt.Errorf("%w: the signature does not match", ErrBadCallback)
		}
	case p.cfg.Bool(bogDescriptor, "require_signature"):
		return "", fmt.Errorf("%w: no Callback-Signature", ErrBadCallback)
	}
	var m struct {
		Event string `json:"event"`
		Body  struct {
			OrderID string `json:"order_id"`
		} `json:"body"`
	}
	if err := json.Unmarshal(r.Body, &m); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadCallback, err)
	}
	if m.Body.OrderID == "" || len(m.Body.OrderID) > 128 {
		return "", fmt.Errorf("%w: no order_id", ErrBadCallback)
	}
	return m.Body.OrderID, nil
}
