package billing

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/xenycx/rivetpanel/internal/domain"
)

func TestMinorAmounts(t *testing.T) {
	for in, want := range map[string]int64{"12": 1200, "12.5": 1250, "12.50": 1250, "0.01": 1, "12.500": 1250, "": 0, "-3.2": -320} {
		if got, err := ParseMinor(in); err != nil || got != want {
			t.Errorf("ParseMinor(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := ParseMinor("1.005"); err == nil {
		t.Error("three significant decimals accepted")
	}
	if FormatMinor(1250) != "12.50" || FormatMinor(5) != "0.05" || FormatMinor(-120) != "-1.20" {
		t.Error("FormatMinor")
	}
	var a struct{ A, B, C Amount }
	json.Unmarshal([]byte(`{"A":12.5,"B":"7.25","C":null}`), &a)
	if a.A.Minor() != 1250 || a.B.Minor() != 725 || a.C.Minor() != 0 {
		t.Errorf("Amount %+v", a)
	}
	b, _ := json.Marshal(map[string]decimal{"x": 1999})
	if string(b) != `{"x":19.99}` {
		t.Errorf("decimal %s", b)
	}
}

func TestShippedBOGKeyParses(t *testing.T) {
	if _, err := ParseRSAPublicKey(BOGCallbackKey); err != nil {
		t.Fatal(err)
	}
	// The key as the bank's page shows it, on one line, parses too.
	one := strings.ReplaceAll(BOGCallbackKey, "\n", "")
	if _, err := ParseRSAPublicKey(one); err != nil {
		t.Fatal(err)
	}
}

// fakeBank records requests and answers from a handler map.
type fakeBank struct {
	mu   sync.Mutex
	reqs []*http.Request
	body map[string]string
}

func (f *fakeBank) server(t *testing.T, routes map[string]func(w http.ResponseWriter, r *http.Request, body []byte)) *httptest.Server {
	t.Helper()
	f.body = map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, r)
		f.body[r.Method+" "+r.URL.Path] = string(b)
		f.mu.Unlock()
		for pattern, h := range routes {
			m, p, _ := strings.Cut(pattern, " ")
			if r.Method == m && (r.URL.Path == p || (strings.HasSuffix(p, "*") && strings.HasPrefix(r.URL.Path, strings.TrimSuffix(p, "*")))) {
				h(w, r, b)
				return
			}
		}
		http.Error(w, `{"message":"no route"}`, 404)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestTBC(t *testing.T) {
	bank := &fakeBank{}
	tokens := 0
	srv := bank.server(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"POST /v1/tpay/access-token": func(w http.ResponseWriter, r *http.Request, b []byte) {
			if r.Header.Get("apikey") != "KEY" || !strings.Contains(string(b), "client_secret=SECRET") {
				http.Error(w, `{"title":"bad credentials"}`, 400)
				return
			}
			tokens++
			io.WriteString(w, `{"access_token":"TOK","token_type":"Bearer","expires_in":"86400"}`)
		},
		"POST /v1/tpay/payments": func(w http.ResponseWriter, r *http.Request, b []byte) {
			if r.Header.Get("Authorization") != "Bearer TOK" {
				http.Error(w, "", 401)
				return
			}
			io.WriteString(w, `{"payId":"pay1","status":"Created","links":[{"uri":"https://tpay.example/checkout/pay1","method":"REDIRECT","rel":"approval_url"}]}`)
		},
		"GET /v1/tpay/payments/pay1": func(w http.ResponseWriter, r *http.Request, b []byte) {
			io.WriteString(w, `{"payId":"pay1","status":"Succeeded","amount":15,"recurringCard":{"recId":"rec9","cardMask":"411111******1111","expiryDate":"1230"}}`)
		},
		"GET /v1/tpay/payments/pay2": func(w http.ResponseWriter, r *http.Request, b []byte) {
			io.WriteString(w, `{"payId":"pay2","status":"Failed","amount":15,"resultCode":"decline_not_sufficient_funds"}`)
		},
		"POST /v1/tpay/payments/execution": func(w http.ResponseWriter, r *http.Request, b []byte) {
			if strings.Contains(string(b), `"recId":"bad"`) {
				w.WriteHeader(400)
				io.WriteString(w, `{"resultCode":"decline_expired_card","title":"declined"}`)
				return
			}
			io.WriteString(w, `{"payId":"pay3","status":"Succeeded","amount":15}`)
		},
		"POST /v1/tpay/payments/pay1/cancel": func(w http.ResponseWriter, r *http.Request, b []byte) {},
		"POST /v1/tpay/payments/rec9/delete": func(w http.ResponseWriter, r *http.Request, b []byte) {},
	})
	p, err := tbcDescriptor.New(Config{Settings: map[string]string{"client_id": "ID", "_base_url": srv.URL, "statement_text": "RivetPanel ჩ"},
		Secrets: map[string]string{"api_key": "KEY", "client_secret": "SECRET"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	res, err := p.CreateCheckout(ctx, CheckoutRequest{PaymentID: "p-1", AmountMinor: 1500, Currency: "GEL", Description: "Pro plan, 1 month, very long text here",
		ReturnURL: "https://panel/ret", CallbackURL: "https://panel/cb", SaveCard: true})
	if err != nil || res.Ref != "pay1" || res.RedirectURL != "https://tpay.example/checkout/pay1" {
		t.Fatalf("checkout %+v %v", res, err)
	}
	var sent map[string]any
	json.Unmarshal([]byte(bank.body["POST /v1/tpay/payments"]), &sent)
	amount, _ := sent["amount"].(map[string]any)
	if amount["total"] != 15.0 || amount["currency"] != "GEL" || sent["saveCard"] != true || sent["merchantPaymentId"] != "p-1" ||
		sent["extra"] != "RivetPanel " || len(sent["description"].(string)) > 30 || sent["callbackUrl"] != "https://panel/cb" {
		t.Fatalf("sent %v", sent)
	}
	if m := sent["methods"].([]any); len(m) != 1 || m[0] != 5.0 {
		t.Fatalf("methods %v", m)
	}
	st, err := p.Status(ctx, "pay1")
	if err != nil || st.Status != domain.PaySucceeded || st.AmountMinor != 1500 || st.Card == nil || st.Card.Token != "rec9" {
		t.Fatalf("status %+v %v", st, err)
	}
	st, _ = p.Status(ctx, "pay2")
	if st.Status != domain.PayFailed || st.Failure != "Not enough funds on the card." {
		t.Fatalf("declined %+v", st)
	}
	st, err = p.Charge(ctx, ChargeRequest{PaymentID: "p-3", Token: "rec9", AmountMinor: 1500, Currency: "GEL"})
	if err != nil || st.Status != domain.PaySucceeded || st.Ref != "pay3" {
		t.Fatalf("charge %+v %v", st, err)
	}
	if !strings.Contains(bank.body["POST /v1/tpay/payments/execution"], `"initiator":"merchant"`) ||
		!strings.Contains(bank.body["POST /v1/tpay/payments/execution"], `"money":{"amount":15.00,"currency":"GEL"}`) {
		t.Fatalf("execution body %s", bank.body["POST /v1/tpay/payments/execution"])
	}
	st, err = p.Charge(ctx, ChargeRequest{PaymentID: "p-4", Token: "bad", AmountMinor: 1500, Currency: "GEL"})
	if err != nil || st.Status != domain.PayFailed || st.Failure != "The card has expired." {
		t.Fatalf("declined charge %+v %v", st, err)
	}
	if err := p.Refund(ctx, "pay1", 500, 1500, "GEL"); err != nil || bank.body["POST /v1/tpay/payments/pay1/cancel"] != `{"amount":5.00}` {
		t.Fatalf("refund %v %q", err, bank.body["POST /v1/tpay/payments/pay1/cancel"])
	}
	if err := p.DeleteCard(ctx, "rec9"); err != nil {
		t.Fatal(err)
	}
	if tokens != 1 {
		t.Fatalf("signed in %d times; the token is reused for a day", tokens)
	}

	// Callbacks: only from TBC's addresses unless that is turned off.
	cb := CallbackRequest{Body: []byte(`{"PaymentId":"pay1"}`), RemoteIP: "203.0.113.9", Header: func(string) string { return "" }}
	if _, err := p.Callback(ctx, cb); !errors.Is(err, ErrBadCallback) {
		t.Fatalf("callback from elsewhere: %v", err)
	}
	cb.RemoteIP = "185.52.80.44"
	if ref, err := p.Callback(ctx, cb); err != nil || ref != "pay1" {
		t.Fatalf("callback %q %v", ref, err)
	}

	// The connection test reports wrong credentials.
	bad, _ := tbcDescriptor.New(Config{Settings: map[string]string{"client_id": "ID", "_base_url": srv.URL},
		Secrets: map[string]string{"api_key": "KEY", "client_secret": "WRONG"}})
	// It keeps TBC's own text and says where merchant credentials come from.
	if err := bad.Check(ctx); err == nil || !strings.Contains(err.Error(), "bad credentials") || !strings.Contains(err.Error(), "ecom.tbcpayments.ge") {
		t.Fatalf("check: %v", err)
	}
}

func TestBOG(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	bank := &fakeBank{}
	var idem []string
	srv := bank.server(t, map[string]func(http.ResponseWriter, *http.Request, []byte){
		"POST /token": func(w http.ResponseWriter, r *http.Request, b []byte) {
			if u, p, ok := r.BasicAuth(); !ok || u != "ID" || p != "SECRET" || string(b) != "grant_type=client_credentials" {
				http.Error(w, `{"error_description":"invalid client"}`, 401)
				return
			}
			io.WriteString(w, `{"access_token":"JWT","token_type":"Bearer","expires_in":1634719923245}`)
		},
		"POST /payments/v1/ecommerce/orders": func(w http.ResponseWriter, r *http.Request, b []byte) {
			idem = append(idem, r.Header.Get("Idempotency-Key"))
			io.WriteString(w, `{"id":"ord1","_links":{"details":{"href":"x"},"redirect":{"href":"https://payment.bog.ge/?order_id=ord1"}}}`)
		},
		"PUT /payments/v1/orders/ord1/subscriptions": func(w http.ResponseWriter, r *http.Request, b []byte) { w.WriteHeader(202) },
		"GET /payments/v1/receipt/ord1": func(w http.ResponseWriter, r *http.Request, b []byte) {
			io.WriteString(w, `{"order_id":"ord1","order_status":{"key":"completed"},"purchase_units":{"request_amount":"15.0","transfer_amount":"15.0","currency_code":"GEL"},
				"payment_detail":{"payer_identifier":"411111xxxxxx1111","card_expiry_date":"12/30","saved_card_type":"subscription"}}`)
		},
		"GET /payments/v1/receipt/ord2": func(w http.ResponseWriter, r *http.Request, b []byte) {
			io.WriteString(w, `{"order_id":"ord2","order_status":{"key":"rejected"},"reject_reason":"expiration","purchase_units":{"request_amount":15}}`)
		},
		"GET /payments/v1/receipt/ord3": func(w http.ResponseWriter, r *http.Request, b []byte) {
			io.WriteString(w, `{"order_id":"ord3","order_status":{"key":"refunded_partially"},"purchase_units":{"request_amount":15,"refund_amount":5}}`)
		},
		"POST /payments/v1/ecommerce/orders/ord1/subscribe": func(w http.ResponseWriter, r *http.Request, b []byte) {
			idem = append(idem, r.Header.Get("Idempotency-Key"))
			io.WriteString(w, `{"id":"ord4","_links":{"details":{"href":"x"}}}`)
		},
		"POST /payments/v1/ecommerce/orders/old/subscribe": func(w http.ResponseWriter, r *http.Request, b []byte) {
			w.WriteHeader(400)
			io.WriteString(w, `{"message":"Payment declined because the card has expired"}`)
		},
		"POST /payments/v1/payment/refund/ord1": func(w http.ResponseWriter, r *http.Request, b []byte) {
			io.WriteString(w, `{"key":"request_received"}`)
		},
		"DELETE /payments/v1/charges/card/ord1": func(w http.ResponseWriter, r *http.Request, b []byte) { w.WriteHeader(202) },
	})
	p, err := bogDescriptor.New(Config{Settings: map[string]string{"client_id": "ID", "_base_url": srv.URL, "public_key": pub},
		Secrets: map[string]string{"client_secret": "SECRET"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if _, err := p.CreateCheckout(ctx, CheckoutRequest{PaymentID: "p-0", AmountMinor: 0, Currency: "GEL"}); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("zero-amount checkout: %v", err)
	}
	res, err := p.CreateCheckout(ctx, CheckoutRequest{PaymentID: "6f1c1d58-0000-4000-8000-000000000001", AmountMinor: 1500, Currency: "GEL",
		Description: "Pro", ReturnURL: "https://panel/ret", CallbackURL: "https://panel/cb", SaveCard: true})
	if err != nil || res.Ref != "ord1" || !strings.Contains(res.RedirectURL, "order_id=ord1") || res.Warning != "" {
		t.Fatalf("checkout %+v %v", res, err)
	}
	var sent map[string]any
	json.Unmarshal([]byte(bank.body["POST /payments/v1/ecommerce/orders"]), &sent)
	pu := sent["purchase_units"].(map[string]any)
	if pu["total_amount"] != 15.0 || sent["save_card"] != "subscription" || sent["external_order_id"] != "6f1c1d58-0000-4000-8000-000000000001" || idem[0] != sent["external_order_id"] {
		t.Fatalf("order %v (idempotency %v)", sent, idem)
	}
	st, err := p.Status(ctx, "ord1")
	if err != nil || st.Status != domain.PaySucceeded || st.AmountMinor != 1500 || st.Card == nil || st.Card.Token != "ord1" ||
		st.Card.BoundAmountMinor == nil || *st.Card.BoundAmountMinor != 1500 || st.Card.BoundCurrency != "GEL" {
		t.Fatalf("status %+v %v", st, err)
	}
	if st, _ := p.Status(ctx, "ord2"); st.Status != domain.PayExpired {
		t.Fatalf("expired %+v", st)
	}
	if st, _ := p.Status(ctx, "ord3"); st.Status != domain.PaySucceeded || st.RefundedMinor != 500 {
		t.Fatalf("partly refunded %+v", st)
	}
	st, err = p.Charge(ctx, ChargeRequest{PaymentID: "p-5", Token: "ord1", AmountMinor: 1500, Currency: "GEL", CallbackURL: "https://panel/cb"})
	if err != nil || st.Status != domain.PayPending || st.Ref != "ord4" || idem[len(idem)-1] != "p-5" {
		t.Fatalf("charge %+v %v", st, err)
	}
	st, err = p.Charge(ctx, ChargeRequest{PaymentID: "p-6", Token: "old", AmountMinor: 1500, Currency: "GEL"})
	if err != nil || st.Status != domain.PayFailed || !strings.Contains(st.Failure, "expired") {
		t.Fatalf("expired card %+v %v", st, err)
	}
	if err := p.Refund(ctx, "ord1", 1500, 1500, "GEL"); err != nil || bank.body["POST /payments/v1/payment/refund/ord1"] != `{}` {
		t.Fatalf("full refund %v %q", err, bank.body["POST /payments/v1/payment/refund/ord1"])
	}
	if err := p.Refund(ctx, "ord1", 250, 1500, "GEL"); err != nil || bank.body["POST /payments/v1/payment/refund/ord1"] != `{"amount":2.50}` {
		t.Fatalf("partial refund %v %q", err, bank.body["POST /payments/v1/payment/refund/ord1"])
	}
	if err := p.DeleteCard(ctx, "ord1"); err != nil {
		t.Fatal(err)
	}

	// Callbacks must carry a valid signature over the raw body.
	body := []byte(`{"event":"order_payment","zoned_request_time":"2026-12-09T10:00:00.000000Z","body":{"order_id":"ord1"}}`)
	sum := sha256.Sum256(body)
	sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	hdr := func(v string) func(string) string {
		return func(k string) string {
			if k == "Callback-Signature" {
				return v
			}
			return ""
		}
	}
	if ref, err := p.Callback(ctx, CallbackRequest{Body: body, Header: hdr(base64.StdEncoding.EncodeToString(sig))}); err != nil || ref != "ord1" {
		t.Fatalf("signed callback %q %v", ref, err)
	}
	tampered := []byte(strings.Replace(string(body), "ord1", "ord9", 1))
	if _, err := p.Callback(ctx, CallbackRequest{Body: tampered, Header: hdr(base64.StdEncoding.EncodeToString(sig))}); !errors.Is(err, ErrBadCallback) {
		t.Fatalf("tampered callback: %v", err)
	}
	if _, err := p.Callback(ctx, CallbackRequest{Body: body, Header: hdr("")}); !errors.Is(err, ErrBadCallback) {
		t.Fatalf("unsigned callback: %v", err)
	}
}
