package billing

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/xenycx/rivetpanel/internal/domain"
)

// Bank transfer: no bank API. Invoices stay open with the payment
// instructions below until an administrator marks them paid.

var manualDescriptor = Descriptor{
	ID:          "manual",
	Name:        "Bank transfer",
	Publisher:   "RivetPanel",
	Version:     "1.0.0",
	Description: "Customers pay invoices by bank transfer using the details you give; an administrator marks each invoice paid.",
	Docs:        "/docs/billing/bank-transfer-and-testing",
	Fields: []Field{
		{Key: "instructions", Label: "Payment instructions", Type: FieldText, Required: true,
			Placeholder: "Recipient: Example LLC\nIBAN: GE00TB0000000000000000\nBank: TBC Bank (TBCBGE22)\nPurpose: the invoice number",
			Description: "Shown on every open invoice paid by bank transfer: the recipient, IBAN, bank and what to write as the purpose."},
		{Key: "due_days", Label: "Days to pay", Type: FieldNumber, Default: "14",
			Description: "An invoice's due date, counted from when it is issued."},
	},
}

func init() {
	manualDescriptor.New = func(Config) (Provider, error) { return manualProvider{}, nil }
	Register(manualDescriptor)
}

type manualProvider struct{}

func (manualProvider) Check(context.Context) error { return nil }
func (manualProvider) CreateCheckout(context.Context, CheckoutRequest) (CheckoutResult, error) {
	return CheckoutResult{}, ErrNotSupported
}
func (manualProvider) Charge(context.Context, ChargeRequest) (PaymentStatus, error) {
	return PaymentStatus{}, ErrNotSupported
}
func (manualProvider) Status(context.Context, string) (PaymentStatus, error) {
	return PaymentStatus{}, ErrNotSupported
}
func (manualProvider) Refund(context.Context, string, int64, int64, string) error {
	return ErrNotSupported
}
func (manualProvider) DeleteCard(context.Context, string) error { return ErrNotSupported }
func (manualProvider) Callback(context.Context, CallbackRequest) (string, error) {
	return "", ErrNotSupported
}

// The test provider (development only) imitates a bank: its payment page is
// served by the panel itself, and approving or declining there settles the
// payment. It never moves money.

var testDescriptor = Descriptor{
	ID:          "test",
	Name:        "Test payments",
	Publisher:   "RivetPanel",
	Version:     "1.0.0",
	Description: "A pretend bank for trying billing: a payment page with Approve and Decline, saved cards and refunds. Only offered when the panel runs in development mode; it never moves money.",
	Docs:        "/docs/billing/bank-transfer-and-testing",
	DevOnly:     true,
	Features: Features{Checkout: true, SavedCards: true, ZeroAmountCard: true, Refunds: true, PartialRefunds: true,
		Callbacks: false},
	Fields: []Field{
		{Key: "decline_renewals", Label: "Decline automatic renewals", Type: FieldBoolean, Default: "false",
			Description: "Every charge to a saved card fails, to try past-due and suspension."},
	},
}

func init() {
	testDescriptor.New = func(cfg Config) (Provider, error) { return &testProvider{cfg: cfg}, nil }
	Register(testDescriptor)
}

// TestPayment is one payment at the test provider.
type TestPayment struct {
	Ref, Currency, Description, ReturnURL, Status string
	AmountMinor, RefundedMinor                    int64
	SaveCard                                      bool
}

var testStore = struct {
	sync.Mutex
	m map[string]*TestPayment
}{m: map[string]*TestPayment{}}

// TestCheckout returns a test payment for its payment page.
func TestCheckout(ref string) (TestPayment, bool) {
	testStore.Lock()
	defer testStore.Unlock()
	p, ok := testStore.m[ref]
	if !ok {
		return TestPayment{}, false
	}
	return *p, true
}

// TestCheckoutDecide approves or declines a pending test payment and
// returns where to send the customer.
func TestCheckoutDecide(ref string, approve bool) (string, bool) {
	testStore.Lock()
	defer testStore.Unlock()
	p, ok := testStore.m[ref]
	if !ok || p.Status != domain.PayPending {
		return "", false
	}
	p.Status = domain.PayFailed
	if approve {
		p.Status = domain.PaySucceeded
	}
	return p.ReturnURL, true
}

type testProvider struct{ cfg Config }

func (t *testProvider) Check(context.Context) error { return nil }

func (t *testProvider) CreateCheckout(_ context.Context, r CheckoutRequest) (CheckoutResult, error) {
	ref := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
	testStore.Lock()
	testStore.m[ref] = &TestPayment{Ref: ref, Currency: r.Currency, Description: r.Description, ReturnURL: r.ReturnURL,
		Status: domain.PayPending, AmountMinor: r.AmountMinor, SaveCard: r.SaveCard}
	testStore.Unlock()
	return CheckoutResult{Ref: ref, RedirectURL: strings.TrimRight(t.cfg.PublicURL, "/") + "/api/v1/billing/test-checkout/" + ref}, nil
}

func (t *testProvider) Status(_ context.Context, ref string) (PaymentStatus, error) {
	p, ok := TestCheckout(ref)
	if !ok {
		return PaymentStatus{}, &ProviderError{Status: 404, Message: "unknown test payment (the test provider forgets payments when the panel restarts)"}
	}
	st := PaymentStatus{Ref: ref, Status: p.Status, AmountMinor: p.AmountMinor, RefundedMinor: p.RefundedMinor}
	if p.Status == domain.PayFailed {
		st.Failure = "Declined on the test payment page."
	}
	if p.Status == domain.PaySucceeded && p.SaveCard {
		st.Card = &SavedCard{Token: "tok_" + ref, Mask: "411111******1111", Expiry: "12/30"}
	}
	return st, nil
}

func (t *testProvider) Charge(_ context.Context, r ChargeRequest) (PaymentStatus, error) {
	ref := "test_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
	status := domain.PaySucceeded
	if t.cfg.Bool(testDescriptor, "decline_renewals") {
		status = domain.PayFailed
	}
	testStore.Lock()
	testStore.m[ref] = &TestPayment{Ref: ref, Currency: r.Currency, Status: status, AmountMinor: r.AmountMinor}
	testStore.Unlock()
	st := PaymentStatus{Ref: ref, Status: status, AmountMinor: r.AmountMinor}
	if status == domain.PayFailed {
		st.Failure = "Declined by the test provider (Decline automatic renewals is on)."
	}
	return st, nil
}

func (t *testProvider) Refund(_ context.Context, ref string, amountMinor, _ int64, _ string) error {
	testStore.Lock()
	defer testStore.Unlock()
	p, ok := testStore.m[ref]
	if !ok {
		return &ProviderError{Status: 404, Message: "unknown test payment"}
	}
	if p.RefundedMinor+amountMinor > p.AmountMinor {
		return fmt.Errorf("refund exceeds the payment")
	}
	p.RefundedMinor += amountMinor
	return nil
}

func (t *testProvider) DeleteCard(context.Context, string) error { return nil }

func (t *testProvider) Callback(context.Context, CallbackRequest) (string, error) {
	return "", ErrNotSupported
}
