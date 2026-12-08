package domain

// Billing: plans sold per workspace, paid through a payment provider (see
// internal/billing). Amounts are integers in the currency's minor unit
// (tetri for GEL, cents for USD and EUR).

// Plan intervals.
const (
	IntervalMonth = "month"
	IntervalYear  = "year"
)

// Currencies plans may be priced in (every supported provider takes them).
var BillingCurrencies = []string{"GEL", "USD", "EUR"}

// ValidCurrency reports whether c is a supported currency code.
func ValidCurrency(c string) bool {
	for _, x := range BillingCurrencies {
		if x == c {
			return true
		}
	}
	return false
}

// Plan is a price and the workspace limits that come with it. A nil limit
// falls back to the panel's default allowance.
type Plan struct {
	ID          string
	Name        string
	Description string
	PriceMinor  int64
	Currency    string
	Interval    string
	TrialDays   int64
	Limits      WorkspaceQuota // WorkspaceID, UpdatedBy and times unused
	Public      bool           // offered to workspace owners; a hidden plan is assigned by administrators
	Archived    bool           // no new subscriptions; existing ones continue
	SortOrder   int64
	CreatedAtMS int64
	UpdatedAtMS int64
}

// Subscription states.
const (
	SubTrialing  = "trialing"
	SubActive    = "active"
	SubPastDue   = "past_due"  // a renewal failed; retries are scheduled, the plan still applies
	SubSuspended = "suspended" // retries ran out; growth is refused until it is paid
	SubCanceled  = "canceled"
)

// Subscription is a workspace's plan and billing period.
type Subscription struct {
	ID                   string
	WorkspaceID          string
	PlanID               string
	Status               string
	ProviderID           string
	PaymentMethodID      string // "" = none saved; renewals produce an open invoice
	CurrentPeriodStartMS int64
	CurrentPeriodEndMS   int64
	CancelAtPeriodEnd    bool
	PendingPlanID        string // switched to at the next renewal
	RetryCount           int64
	NextRetryMS          int64 // 0 = none
	CanceledAtMS         int64
	CreatedBy            string
	CreatedAtMS          int64
	UpdatedAtMS          int64
}

// Live reports whether the subscription still belongs to its workspace.
func (s Subscription) Live() bool { return s.Status != SubCanceled }

// Entitled reports whether the plan's limits apply.
func (s Subscription) Entitled() bool {
	return s.Status == SubTrialing || s.Status == SubActive || s.Status == SubPastDue
}

// BillingProfile is who a workspace's invoices are made out to.
type BillingProfile struct {
	WorkspaceID string
	Name        string
	Email       string
	TaxID       string
	Address     string
	Country     string
	UpdatedAtMS int64
}

// PaymentMethod is a card saved at a provider. Token is the provider's
// reference (sealed at rest) and is never sent to the browser.
type PaymentMethod struct {
	ID               string
	WorkspaceID      string
	ProviderID       string
	Token            []byte // plaintext only inside the billing service
	TokenCipher      []byte
	TokenNonce       []byte
	TokenKeyID       string
	CardMask         string
	CardExpiry       string
	BoundAmountMinor *int64 // the only amount the provider charges automatically (nil = any)
	BoundCurrency    string
	CreatedBy        string
	CreatedAtMS      int64
	DeletedAtMS      int64
}

// Invoice states.
const (
	InvoiceOpen = "open"
	InvoicePaid = "paid"
	InvoiceVoid = "void"
)

// Invoice is a request for payment, numbered in sequence.
type Invoice struct {
	ID             string
	Number         string
	WorkspaceID    string
	WorkspaceName  string
	SubscriptionID string
	PlanID         string
	Description    string
	AmountMinor    int64
	Currency       string
	PeriodStartMS  int64
	PeriodEndMS    int64
	Status         string
	RefundedMinor  int64
	BuyerJSON      string
	SellerJSON     string
	DueAtMS        int64
	PaidAtMS       int64
	CreatedAtMS    int64
	UpdatedAtMS    int64
}

// Payment states.
const (
	PayCreated   = "created"   // stored, not yet sent to the provider
	PayPending   = "pending"   // the provider has it; waiting for the customer or the bank
	PaySucceeded = "succeeded" // money taken
	PayFailed    = "failed"
	PayExpired   = "expired"
	PayCanceled  = "canceled"
	PayUnknown   = "unknown" // the request may have reached the provider; an administrator checks it
)

// Payment purposes.
const (
	PurposeSubscribe = "subscribe" // first payment of a new subscription
	PurposeRenew     = "renew"     // a renewal charged to a saved card
	PurposeInvoice   = "invoice"   // an open invoice paid at checkout
	PurposeCard      = "card"      // saving a card without paying (zero amount)
	PurposeManual    = "manual"    // marked paid by an administrator (bank transfer)
)

// Payment is one attempt to take money through a provider.
type Payment struct {
	ID            string
	InvoiceID     string
	WorkspaceID   string
	ProviderID    string
	ProviderRef   string
	Purpose       string
	PlanID        string
	AmountMinor   int64
	Currency      string
	Status        string
	RefundedMinor int64
	SaveMethod    bool
	MethodID      string
	Failure       string
	CheckoutURL   string
	CreatedBy     string
	CreatedAtMS   int64
	UpdatedAtMS   int64
	CompletedAtMS int64
}

// Final reports whether the payment can no longer change on its own.
func (p Payment) Final() bool {
	return p.Status == PaySucceeded || p.Status == PayFailed || p.Status == PayExpired || p.Status == PayCanceled
}

// BillingProviderConfig is a provider's stored configuration.
type BillingProviderConfig struct {
	ID           string
	Enabled      bool
	SettingsJSON string
	SecretCipher []byte
	SecretNonce  []byte
	SecretKeyID  string
	LastCheckMS  int64
	LastError    string
	UpdatedBy    string
	CreatedAtMS  int64
	UpdatedAtMS  int64
}
