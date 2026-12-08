package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/xenycx/rivetpanel/internal/billing"
	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/secrets"
)

// Billing sells plans per workspace. A plan is a price and a set of
// workspace limits; a subscription ties a workspace to a plan for a billing
// period. Payment providers (internal/billing) take the money: the customer
// pays the first invoice on the bank's own page, which saves the card, and
// later renewals charge that card. When a renewal cannot be charged the
// subscription becomes past due, is retried on the configured days and is
// then suspended: a suspended workspace keeps its apps but cannot grow until
// the open invoice is paid. [enforced: panel]
//
// Every change of billing state runs under one lock, so a callback, the
// customer's return and the background job never settle a payment twice.
// The panel never trusts a notification's content: it always asks the
// provider for the payment's status.

// BillingStore is the persistence billing needs.
type BillingStore interface {
	ListPlans(ctx context.Context) ([]domain.Plan, error)
	GetPlan(ctx context.Context, id string) (domain.Plan, error)
	PutPlan(ctx context.Context, p domain.Plan) error
	DeletePlan(ctx context.Context, id string) error
	PlanSubscriberCounts(ctx context.Context) (map[string]int, error)
	ListBillingProviders(ctx context.Context) ([]domain.BillingProviderConfig, error)
	GetBillingProvider(ctx context.Context, id string) (domain.BillingProviderConfig, error)
	PutBillingProvider(ctx context.Context, p domain.BillingProviderConfig) error
	DeleteBillingProvider(ctx context.Context, id string) error
	GetBillingProfile(ctx context.Context, workspaceID string) (domain.BillingProfile, error)
	PutBillingProfile(ctx context.Context, p domain.BillingProfile) error
	ListPaymentMethods(ctx context.Context, workspaceID string) ([]domain.PaymentMethod, error)
	GetPaymentMethod(ctx context.Context, id string) (domain.PaymentMethod, error)
	CreatePaymentMethod(ctx context.Context, m domain.PaymentMethod) error
	DeletePaymentMethod(ctx context.Context, id string, nowMS int64) error
	LiveSubscription(ctx context.Context, workspaceID string) (domain.Subscription, error)
	GetSubscription(ctx context.Context, id string) (domain.Subscription, error)
	ListSubscriptions(ctx context.Context, sinceMS int64) ([]domain.Subscription, error)
	DueSubscriptions(ctx context.Context, nowMS int64) ([]domain.Subscription, error)
	PutSubscription(ctx context.Context, s domain.Subscription) error
	CreateInvoice(ctx context.Context, v *domain.Invoice, prefix string, year int) error
	GetInvoice(ctx context.Context, id string) (domain.Invoice, error)
	PeriodInvoice(ctx context.Context, subscriptionID string, periodStartMS int64) (domain.Invoice, error)
	ListInvoices(ctx context.Context, workspaceID, status string, limit int) ([]domain.Invoice, error)
	UpdateInvoice(ctx context.Context, v domain.Invoice) error
	SetInvoicePeriod(ctx context.Context, id, subscriptionID string, start, end int64) error
	PutPayment(ctx context.Context, p domain.Payment) error
	GetPayment(ctx context.Context, id string) (domain.Payment, error)
	PaymentByRef(ctx context.Context, providerID, ref string) (domain.Payment, error)
	ListPayments(ctx context.Context, workspaceID string, limit int) ([]domain.Payment, error)
	InvoicePayments(ctx context.Context, invoiceID string) ([]domain.Payment, error)
	OpenPayments(ctx context.Context, beforeMS int64) ([]domain.Payment, error)
	GetWorkspace(ctx context.Context, id string) (domain.Workspace, error)
	GetUserByID(ctx context.Context, id string) (domain.User, error)
	Settings(ctx context.Context) (map[string]domain.Setting, error)
	PutSettings(ctx context.Context, set []domain.Setting, nowMS int64) error
}

// BillingService runs plans, subscriptions, invoices and payments.
type BillingService struct {
	Store     BillingStore
	Keys      *secrets.Keyring
	Bots      *BotService
	Notices   *NotificationService // nil: no notifications
	Audit     *Audit
	PublicURL func() string // the panel's origin
	Dev       bool          // RIVET_ENV=development: the test provider is offered and http addresses are accepted
	HTTP      *http.Client  // nil: billing.NewHTTPClient()
	Log       *slog.Logger
	Now       func() time.Time

	mu    sync.Mutex // serializes every billing state change
	pmu   sync.Mutex
	cache map[string]cachedProvider
}

type cachedProvider struct {
	updated int64
	p       billing.Provider
}

func (s *BillingService) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *BillingService) nowMS() int64 { return s.now().UnixMilli() }

func (s *BillingService) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// ManagesBilling reports whether actor administers billing.
func ManagesBilling(actor domain.User) bool {
	return actor.IsAdmin() || actor.Can(domain.PermBillingManage)
}

func (s *BillingService) requireAdmin(actor domain.User) error {
	if !ManagesBilling(actor) {
		return &domain.PermissionError{Perm: domain.PermBillingManage}
	}
	return nil
}

// ---- settings ----

// Billing settings (Administration → Billing → Settings), stored with the
// panel settings.
const (
	SetBillingInvoicePrefix = "billing_invoice_prefix"
	SetBillingSellerName    = "billing_seller_name"
	SetBillingSellerTaxID   = "billing_seller_tax_id"
	SetBillingSellerAddress = "billing_seller_address"
	SetBillingSellerEmail   = "billing_seller_email"
	SetBillingInvoiceNote   = "billing_invoice_note"
	SetBillingRetryDays     = "billing_retry_days"
)

// BillingSettings are the seller's details and the retry schedule.
type BillingSettings struct {
	InvoicePrefix string  `json:"invoice_prefix"`
	SellerName    string  `json:"seller_name"`
	SellerTaxID   string  `json:"seller_tax_id"`
	SellerAddress string  `json:"seller_address"`
	SellerEmail   string  `json:"seller_email"`
	InvoiceNote   string  `json:"invoice_note"`
	RetryDays     []int64 `json:"retry_days"` // days after the renewal date to try again before suspending
}

var defaultRetryDays = []int64{1, 3, 7}

// Settings returns the billing settings.
func (s *BillingService) Settings(ctx context.Context) (BillingSettings, error) {
	st, err := s.Store.Settings(ctx)
	if err != nil {
		return BillingSettings{}, err
	}
	get := func(k string) string { return st[k].Value }
	out := BillingSettings{InvoicePrefix: get(SetBillingInvoicePrefix), SellerName: get(SetBillingSellerName),
		SellerTaxID: get(SetBillingSellerTaxID), SellerAddress: get(SetBillingSellerAddress), SellerEmail: get(SetBillingSellerEmail),
		InvoiceNote: get(SetBillingInvoiceNote)}
	if out.InvoicePrefix == "" {
		out.InvoicePrefix = "INV"
	}
	out.RetryDays = parseRetryDays(get(SetBillingRetryDays))
	return out, nil
}

func parseRetryDays(v string) []int64 {
	if strings.TrimSpace(v) == "" {
		return append([]int64(nil), defaultRetryDays...)
	}
	var out []int64
	for _, f := range strings.Split(v, ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(f), 10, 64); err == nil && n >= 0 && n <= 60 {
			out = append(out, n)
		}
	}
	return out
}

// UpdateSettings replaces the billing settings.
func (s *BillingService) UpdateSettings(ctx context.Context, actor domain.User, in BillingSettings) (BillingSettings, error) {
	if err := s.requireAdmin(actor); err != nil {
		return BillingSettings{}, err
	}
	in.InvoicePrefix = strings.ToUpper(strings.TrimSpace(in.InvoicePrefix))
	if in.InvoicePrefix == "" {
		in.InvoicePrefix = "INV"
	}
	for _, r := range in.InvoicePrefix {
		if !(r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') || len(in.InvoicePrefix) > 12 {
			return BillingSettings{}, domain.Invalid("the invoice prefix is 1–12 letters and digits")
		}
	}
	if len(in.RetryDays) > 10 {
		return BillingSettings{}, domain.Invalid("at most 10 retries")
	}
	prev := int64(-1)
	days := make([]string, 0, len(in.RetryDays))
	for _, d := range in.RetryDays {
		if d < 0 || d > 60 || d <= prev {
			return BillingSettings{}, domain.Invalid("retry days rise from 0 to 60, each later than the one before")
		}
		prev = d
		days = append(days, strconv.FormatInt(d, 10))
	}
	for _, f := range []struct {
		v    string
		max  int
		what string
	}{{in.SellerName, 200, "seller name"}, {in.SellerTaxID, 64, "tax id"}, {in.SellerAddress, 500, "address"},
		{in.SellerEmail, 254, "email"}, {in.InvoiceNote, 1000, "invoice note"}} {
		if len(f.v) > f.max {
			return BillingSettings{}, domain.Invalid(fmt.Sprintf("the %s is at most %d characters", f.what, f.max))
		}
	}
	retry := strings.Join(days, ",")
	if len(in.RetryDays) == 0 {
		retry = "none"
	}
	set := []domain.Setting{{Key: SetBillingInvoicePrefix, Value: in.InvoicePrefix}, {Key: SetBillingSellerName, Value: strings.TrimSpace(in.SellerName)},
		{Key: SetBillingSellerTaxID, Value: strings.TrimSpace(in.SellerTaxID)}, {Key: SetBillingSellerAddress, Value: strings.TrimSpace(in.SellerAddress)},
		{Key: SetBillingSellerEmail, Value: strings.TrimSpace(in.SellerEmail)}, {Key: SetBillingInvoiceNote, Value: strings.TrimSpace(in.InvoiceNote)},
		{Key: SetBillingRetryDays, Value: retry}}
	if err := s.Store.PutSettings(ctx, set, s.nowMS()); err != nil {
		return BillingSettings{}, err
	}
	return s.Settings(ctx)
}

// ---- providers ----

// ProviderView is a payment provider extension and its configuration.
type ProviderView struct {
	billing.Descriptor
	Installed   bool              `json:"installed"`
	Enabled     bool              `json:"enabled"`
	Settings    map[string]string `json:"settings"`
	SecretsSet  map[string]bool   `json:"secrets_set"`
	CallbackURL string            `json:"callback_url,omitempty"`
	LastCheckMS int64             `json:"last_check_ms,omitempty"`
	LastError   string            `json:"last_error,omitempty"`
	UpdatedAtMS int64             `json:"updated_at_ms,omitempty"`
	InUse       int               `json:"in_use"` // live subscriptions on it
}

func (s *BillingService) publicURL() string {
	if s.PublicURL == nil {
		return ""
	}
	return strings.TrimRight(s.PublicURL(), "/")
}

// CallbackURL is where a provider notifies the panel.
func (s *BillingService) CallbackURL(id string) string {
	if u := s.publicURL(); u != "" {
		return u + "/api/v1/billing/callback/" + id
	}
	return ""
}

func (s *BillingService) openSecrets(c domain.BillingProviderConfig) (map[string]string, error) {
	out := map[string]string{}
	if len(c.SecretCipher) == 0 {
		return out, nil
	}
	pt, err := s.Keys.Open(secrets.BillingProviderNS(c.ID), "secrets", secrets.Sealed{Ciphertext: c.SecretCipher, Nonce: c.SecretNonce, KeyID: c.SecretKeyID})
	if err != nil {
		return nil, fmt.Errorf("open the provider's secrets: %w", err)
	}
	if err := json.Unmarshal(pt, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *BillingService) view(d billing.Descriptor, c *domain.BillingProviderConfig, inUse map[string]int) ProviderView {
	v := ProviderView{Descriptor: d, Settings: map[string]string{}, SecretsSet: map[string]bool{}, InUse: inUse[d.ID]}
	if d.Features.Callbacks {
		v.CallbackURL = s.CallbackURL(d.ID)
	}
	if c == nil {
		return v
	}
	v.Installed, v.Enabled, v.LastCheckMS, v.LastError, v.UpdatedAtMS = true, c.Enabled, c.LastCheckMS, c.LastError, c.UpdatedAtMS
	_ = json.Unmarshal([]byte(c.SettingsJSON), &v.Settings)
	if sec, err := s.openSecrets(*c); err == nil {
		for k, val := range sec {
			v.SecretsSet[k] = val != ""
		}
	} else {
		v.LastError = err.Error()
	}
	return v
}

func (s *BillingService) providersInUse(ctx context.Context) (map[string]int, error) {
	subs, err := s.Store.ListSubscriptions(ctx, s.nowMS())
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, x := range subs {
		if x.Live() {
			out[x.ProviderID]++
		}
	}
	return out, nil
}

// ProviderCatalog lists every payment provider extension with its
// configuration.
func (s *BillingService) ProviderCatalog(ctx context.Context, actor domain.User) ([]ProviderView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	cfgs, err := s.Store.ListBillingProviders(ctx)
	if err != nil {
		return nil, err
	}
	inUse, err := s.providersInUse(ctx)
	if err != nil {
		return nil, err
	}
	byID := map[string]*domain.BillingProviderConfig{}
	for i := range cfgs {
		byID[cfgs[i].ID] = &cfgs[i]
	}
	var out []ProviderView
	for _, d := range billing.Providers(s.Dev) {
		out = append(out, s.view(d, byID[d.ID], inUse))
	}
	return out, nil
}

// ProviderInput changes a provider's configuration. A nil Secrets entry
// keeps the stored secret; an empty string removes it.
type ProviderInput struct {
	Enabled  *bool              `json:"enabled"`
	Settings map[string]string  `json:"settings"`
	Secrets  map[string]*string `json:"secrets"`
}

// ConfigureProvider installs or changes a payment provider.
func (s *BillingService) ConfigureProvider(ctx context.Context, actor domain.User, id string, in ProviderInput) (ProviderView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return ProviderView{}, err
	}
	d, ok := billing.Lookup(id, s.Dev)
	if !ok {
		return ProviderView{}, domain.ErrNotFound
	}
	now := s.nowMS()
	c, err := s.Store.GetBillingProvider(ctx, id)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		c = domain.BillingProviderConfig{ID: id, SettingsJSON: "{}", CreatedAtMS: now}
	case err != nil:
		return ProviderView{}, err
	}
	settings := map[string]string{}
	_ = json.Unmarshal([]byte(c.SettingsJSON), &settings)
	sec, err := s.openSecrets(c)
	if err != nil {
		return ProviderView{}, err
	}
	fields := map[string]billing.Field{}
	for _, f := range d.Fields {
		fields[f.Key] = f
	}
	for k, v := range in.Settings {
		f, ok := fields[k]
		if !ok || f.Type == billing.FieldSecret {
			return ProviderView{}, domain.Invalid(fmt.Sprintf("%s has no setting %q", d.Name, k))
		}
		v = strings.TrimSpace(v)
		if err := checkField(f, v); err != nil {
			return ProviderView{}, err
		}
		if v == "" {
			delete(settings, k)
		} else {
			settings[k] = v
		}
	}
	for k, v := range in.Secrets {
		f, ok := fields[k]
		if !ok || f.Type != billing.FieldSecret {
			return ProviderView{}, domain.Invalid(fmt.Sprintf("%s has no secret %q", d.Name, k))
		}
		if v == nil {
			continue
		}
		if val := strings.TrimSpace(*v); val == "" {
			delete(sec, k)
		} else if len(val) > 4096 {
			return ProviderView{}, domain.Invalid(f.Label + " is too long")
		} else {
			sec[k] = val
		}
	}
	if in.Enabled != nil {
		c.Enabled = *in.Enabled
	}
	if c.Enabled {
		for _, f := range d.Fields {
			if !f.Required {
				continue
			}
			if (f.Type == billing.FieldSecret && sec[f.Key] == "") || (f.Type != billing.FieldSecret && settings[f.Key] == "") {
				return ProviderView{}, domain.Invalid(fmt.Sprintf("fill in %s before turning %s on", f.Label, d.Name))
			}
		}
		if _, err := d.New(billing.Config{Settings: settings, Secrets: sec, HTTP: s.httpClient(), PublicURL: s.publicURL()}); err != nil {
			return ProviderView{}, domain.Invalid(err.Error())
		}
	}
	sj, _ := json.Marshal(settings)
	c.SettingsJSON = string(sj)
	c.SecretCipher, c.SecretNonce, c.SecretKeyID = nil, nil, ""
	if len(sec) > 0 {
		pt, _ := json.Marshal(sec)
		sealed, err := s.Keys.Seal(secrets.BillingProviderNS(id), "secrets", pt)
		if err != nil {
			return ProviderView{}, err
		}
		c.SecretCipher, c.SecretNonce, c.SecretKeyID = sealed.Ciphertext, sealed.Nonce, sealed.KeyID
	}
	c.UpdatedBy, c.UpdatedAtMS = actor.ID, now
	if err := s.Store.PutBillingProvider(ctx, c); err != nil {
		return ProviderView{}, err
	}
	s.forget(id)
	inUse, _ := s.providersInUse(ctx)
	return s.view(d, &c, inUse), nil
}

func checkField(f billing.Field, v string) error {
	if v == "" {
		return nil
	}
	switch f.Type {
	case billing.FieldEnum:
		for _, o := range f.Options {
			if o == v {
				return nil
			}
		}
		return domain.Invalid(fmt.Sprintf("%s must be one of %s", f.Label, strings.Join(f.Options, ", ")))
	case billing.FieldBoolean:
		if _, err := strconv.ParseBool(v); err != nil {
			return domain.Invalid(f.Label + " must be true or false")
		}
	case billing.FieldNumber:
		if _, err := strconv.ParseInt(v, 10, 64); err != nil {
			return domain.Invalid(f.Label + " must be a whole number")
		}
	}
	if len(v) > 8192 {
		return domain.Invalid(f.Label + " is too long")
	}
	return nil
}

// RemoveProvider forgets a provider's configuration and secrets. Live
// subscriptions keep their provider id, so one that still has
// subscriptions is refused: turn it off instead.
func (s *BillingService) RemoveProvider(ctx context.Context, actor domain.User, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	inUse, err := s.providersInUse(ctx)
	if err != nil {
		return err
	}
	if inUse[id] > 0 {
		return domain.Invalid(fmt.Sprintf("%d subscriptions use this provider; turn it off instead, so their saved payments can still be checked", inUse[id]))
	}
	s.forget(id)
	return s.Store.DeleteBillingProvider(ctx, id)
}

// CheckProvider signs in to the provider with the stored credentials.
func (s *BillingService) CheckProvider(ctx context.Context, actor domain.User, id string) (ProviderView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return ProviderView{}, err
	}
	d, p, err := s.provider(ctx, id, false)
	if err != nil {
		return ProviderView{}, err
	}
	cerr := p.Check(ctx)
	c, err := s.Store.GetBillingProvider(ctx, id)
	if err != nil {
		return ProviderView{}, err
	}
	c.LastCheckMS, c.LastError = s.nowMS(), ""
	if cerr != nil {
		c.LastError = truncateString(cerr.Error(), 500)
	}
	if err := s.Store.PutBillingProvider(ctx, c); err != nil {
		return ProviderView{}, err
	}
	inUse, _ := s.providersInUse(ctx)
	return s.view(d, &c, inUse), nil
}

func truncateString(v string, n int) string {
	if len(v) <= n {
		return v
	}
	return v[:n]
}

func (s *BillingService) httpClient() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return billing.NewHTTPClient()
}

func (s *BillingService) forget(id string) {
	s.pmu.Lock()
	delete(s.cache, id)
	s.pmu.Unlock()
}

// provider opens a configured provider. requireEnabled refuses one that is
// turned off (new payments); settling existing payments works either way.
func (s *BillingService) provider(ctx context.Context, id string, requireEnabled bool) (billing.Descriptor, billing.Provider, error) {
	d, ok := billing.Lookup(id, s.Dev)
	if !ok {
		return billing.Descriptor{}, nil, domain.Invalid(fmt.Sprintf("the payment provider %q is not available", id))
	}
	c, err := s.Store.GetBillingProvider(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return d, nil, domain.Invalid(d.Name + " is not set up; an administrator configures it under Administration → Billing → Payment providers")
	}
	if err != nil {
		return d, nil, err
	}
	if requireEnabled && !c.Enabled {
		return d, nil, domain.Invalid(d.Name + " is turned off")
	}
	s.pmu.Lock()
	defer s.pmu.Unlock()
	if x, ok := s.cache[id]; ok && x.updated == c.UpdatedAtMS {
		return d, x.p, nil
	}
	settings := map[string]string{}
	_ = json.Unmarshal([]byte(c.SettingsJSON), &settings)
	sec, err := s.openSecrets(c)
	if err != nil {
		return d, nil, err
	}
	p, err := d.New(billing.Config{Settings: settings, Secrets: sec, HTTP: s.httpClient(), PublicURL: s.publicURL()})
	if err != nil {
		return d, nil, domain.Invalid(err.Error())
	}
	if s.cache == nil {
		s.cache = map[string]cachedProvider{}
	}
	s.cache[id] = cachedProvider{updated: c.UpdatedAtMS, p: p}
	return d, p, nil
}

// manualInstructions returns the bank-transfer instructions ("" when that
// provider is off).
func (s *BillingService) manualInstructions(ctx context.Context) (string, int64) {
	c, err := s.Store.GetBillingProvider(ctx, "manual")
	if err != nil || !c.Enabled {
		return "", 0
	}
	m := map[string]string{}
	_ = json.Unmarshal([]byte(c.SettingsJSON), &m)
	days, _ := strconv.ParseInt(m["due_days"], 10, 64)
	if days <= 0 || days > 365 {
		days = 14
	}
	return m["instructions"], days
}

// ---- plans ----

// PlanInput creates or changes a plan.
type PlanInput struct {
	Name        string     `json:"name"`
	Description string     `json:"description"`
	PriceMinor  int64      `json:"price_minor"`
	Currency    string     `json:"currency"`
	Interval    string     `json:"interval"`
	TrialDays   int64      `json:"trial_days"`
	Limits      QuotaInput `json:"-"`
	Public      bool       `json:"public"`
	Archived    bool       `json:"archived"`
	SortOrder   int64      `json:"sort_order"`
}

func validatePlan(in PlanInput) error {
	switch {
	case strings.TrimSpace(in.Name) == "" || len(in.Name) > 64:
		return domain.Invalid("a plan name is 1–64 characters")
	case len(in.Description) > 500:
		return domain.Invalid("the description is at most 500 characters")
	case in.PriceMinor < 0 || in.PriceMinor > 100000000000:
		return domain.Invalid("the price must be between 0 and 1,000,000,000")
	case !domain.ValidCurrency(in.Currency):
		return domain.Invalid("the currency must be GEL, USD or EUR")
	case in.Interval != domain.IntervalMonth && in.Interval != domain.IntervalYear:
		return domain.Invalid("the billing interval is month or year")
	case in.TrialDays < 0 || in.TrialDays > 365:
		return domain.Invalid("a trial is 0–365 days")
	}
	return validateQuota(in.Limits)
}

func planOf(in PlanInput) domain.Plan {
	l := in.Limits
	return domain.Plan{Name: strings.TrimSpace(in.Name), Description: strings.TrimSpace(in.Description), PriceMinor: in.PriceMinor,
		Currency: in.Currency, Interval: in.Interval, TrialDays: in.TrialDays, Public: in.Public, Archived: in.Archived, SortOrder: in.SortOrder,
		Limits: domain.WorkspaceQuota{MaxApps: l.MaxApps, MaxBots: l.MaxBots, MaxGames: l.MaxGames, MaxWebApps: l.MaxWebApps,
			MaxSites: l.MaxSites, MemoryBytes: l.MemoryBytes, NanoCPUs: l.NanoCPUs}}
}

// PlanView is a plan with how many live subscriptions use it.
type PlanView struct {
	domain.Plan
	Subscribers int
}

// ListPlans returns every plan to billing administrators.
func (s *BillingService) ListPlans(ctx context.Context, actor domain.User) ([]PlanView, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	plans, err := s.Store.ListPlans(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.Store.PlanSubscriberCounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]PlanView, len(plans))
	for i, p := range plans {
		out[i] = PlanView{Plan: p, Subscribers: counts[p.ID]}
	}
	return out, nil
}

// CreatePlan adds a plan.
func (s *BillingService) CreatePlan(ctx context.Context, actor domain.User, in PlanInput) (domain.Plan, error) {
	if err := s.requireAdmin(actor); err != nil {
		return domain.Plan{}, err
	}
	if err := validatePlan(in); err != nil {
		return domain.Plan{}, err
	}
	p := planOf(in)
	p.ID, p.CreatedAtMS, p.UpdatedAtMS = uuid.NewString(), s.nowMS(), s.nowMS()
	return p, s.Store.PutPlan(ctx, p)
}

// UpdatePlan changes a plan. A new price applies from each subscription's
// next renewal; new limits apply at once.
func (s *BillingService) UpdatePlan(ctx context.Context, actor domain.User, id string, in PlanInput) (domain.Plan, error) {
	if err := s.requireAdmin(actor); err != nil {
		return domain.Plan{}, err
	}
	old, err := s.Store.GetPlan(ctx, id)
	if err != nil {
		return domain.Plan{}, err
	}
	if err := validatePlan(in); err != nil {
		return domain.Plan{}, err
	}
	p := planOf(in)
	p.ID, p.CreatedAtMS, p.UpdatedAtMS = id, old.CreatedAtMS, s.nowMS()
	return p, s.Store.PutPlan(ctx, p)
}

// DeletePlan removes a plan nobody ever subscribed to.
func (s *BillingService) DeletePlan(ctx context.Context, actor domain.User, id string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	return s.Store.DeletePlan(ctx, id)
}

// ---- workspace view ----

// MethodView is a saved card without its token.
type MethodView struct {
	ID               string `json:"id"`
	ProviderID       string `json:"provider_id"`
	CardMask         string `json:"card_mask"`
	CardExpiry       string `json:"card_expiry"`
	BoundAmountMinor *int64 `json:"bound_amount_minor"`
	BoundCurrency    string `json:"bound_currency,omitempty"`
	CreatedAtMS      int64  `json:"created_at_ms"`
}

func methodView(m domain.PaymentMethod) MethodView {
	return MethodView{ID: m.ID, ProviderID: m.ProviderID, CardMask: m.CardMask, CardExpiry: m.CardExpiry,
		BoundAmountMinor: m.BoundAmountMinor, BoundCurrency: m.BoundCurrency, CreatedAtMS: m.CreatedAtMS}
}

// OfferedProvider is a provider a customer may pay with.
type OfferedProvider struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Features billing.Features `json:"features"`
}

// WorkspaceBilling is everything the workspace Billing page shows.
type WorkspaceBilling struct {
	Workspace    domain.Workspace
	Role         string
	CanManage    bool
	Subscription *domain.Subscription
	Plan         *domain.Plan
	PendingPlan  *domain.Plan
	Plans        []domain.Plan // offered: public and not archived
	Providers    []OfferedProvider
	Methods      []MethodView
	Invoices     []domain.Invoice
	Payments     []domain.Payment
	Profile      domain.BillingProfile
	Instructions string // bank transfer details, when that provider is on
}

func (s *BillingService) offeredProviders(ctx context.Context) []OfferedProvider {
	cfgs, err := s.Store.ListBillingProviders(ctx)
	if err != nil {
		return nil
	}
	var out []OfferedProvider
	for _, c := range cfgs {
		if !c.Enabled {
			continue
		}
		if d, ok := billing.Lookup(c.ID, s.Dev); ok {
			out = append(out, OfferedProvider{ID: d.ID, Name: d.Name, Features: d.Features})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// WorkspaceBillingFor returns a workspace's billing to its owner and admins
// (administrators of the panel's billing see every workspace's).
func (s *BillingService) WorkspaceBillingFor(ctx context.Context, actor domain.User, wid string) (WorkspaceBilling, error) {
	role, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceAdmin)
	if err != nil {
		return WorkspaceBilling{}, err
	}
	w, err := s.Store.GetWorkspace(ctx, wid)
	if err != nil {
		return WorkspaceBilling{}, err
	}
	out := WorkspaceBilling{Workspace: w, Role: role, CanManage: role == domain.WorkspaceOwner || ManagesBilling(actor)}
	if sub, err := s.Store.LiveSubscription(ctx, wid); err == nil {
		out.Subscription = &sub
		if p, err := s.Store.GetPlan(ctx, sub.PlanID); err == nil {
			out.Plan = &p
		}
		if sub.PendingPlanID != "" {
			if p, err := s.Store.GetPlan(ctx, sub.PendingPlanID); err == nil {
				out.PendingPlan = &p
			}
		}
	} else if !errors.Is(err, domain.ErrNotFound) {
		return WorkspaceBilling{}, err
	}
	plans, err := s.Store.ListPlans(ctx)
	if err != nil {
		return WorkspaceBilling{}, err
	}
	for _, p := range plans {
		if p.Public && !p.Archived {
			out.Plans = append(out.Plans, p)
		}
	}
	out.Providers = s.offeredProviders(ctx)
	methods, err := s.Store.ListPaymentMethods(ctx, wid)
	if err != nil {
		return WorkspaceBilling{}, err
	}
	for _, m := range methods {
		out.Methods = append(out.Methods, methodView(m))
	}
	if out.Invoices, err = s.Store.ListInvoices(ctx, wid, "", 100); err != nil {
		return WorkspaceBilling{}, err
	}
	if out.Payments, err = s.Store.ListPayments(ctx, wid, 50); err != nil {
		return WorkspaceBilling{}, err
	}
	if out.Profile, err = s.Store.GetBillingProfile(ctx, wid); err != nil {
		return WorkspaceBilling{}, err
	}
	out.Instructions, _ = s.manualInstructions(ctx)
	return out, nil
}

// workspaceAccess checks the actor's workspace role (min) unless they
// administer billing, who may act on every workspace.
func (s *BillingService) workspaceAccess(ctx context.Context, actor domain.User, wid, min string) (string, error) {
	if ManagesBilling(actor) {
		if _, err := s.Store.GetWorkspace(ctx, wid); err != nil {
			return "", err
		}
		return domain.WorkspaceOwner, nil
	}
	return s.Bots.RequireWorkspaceRole(ctx, actor, wid, min)
}

// ProfileInput is a workspace's billing details.
type ProfileInput struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	TaxID   string `json:"tax_id"`
	Address string `json:"address"`
	Country string `json:"country"`
}

// SetProfile changes who the workspace's invoices are made out to. Invoices
// already issued keep the details they were issued with.
func (s *BillingService) SetProfile(ctx context.Context, actor domain.User, wid string, in ProfileInput) (domain.BillingProfile, error) {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceOwner); err != nil {
		return domain.BillingProfile{}, err
	}
	p := domain.BillingProfile{WorkspaceID: wid, Name: strings.TrimSpace(in.Name), Email: strings.TrimSpace(in.Email),
		TaxID: strings.TrimSpace(in.TaxID), Address: strings.TrimSpace(in.Address), Country: strings.ToUpper(strings.TrimSpace(in.Country)),
		UpdatedAtMS: s.nowMS()}
	switch {
	case len(p.Name) > 200, len(p.Email) > 254, len(p.TaxID) > 64, len(p.Address) > 500:
		return p, domain.Invalid("a billing detail is too long")
	case p.Country != "" && len(p.Country) != 2:
		return p, domain.Invalid("the country is a two-letter code, such as GE")
	case p.Email != "" && !strings.Contains(p.Email, "@"):
		return p, domain.Invalid("the billing email is not an address")
	}
	return p, s.Store.PutBillingProfile(ctx, p)
}

// ---- checkout ----

// CheckoutResult tells the browser what happened.
type CheckoutResult struct {
	RedirectURL  string               `json:"redirect_url,omitempty"` // send the customer to the bank
	Payment      *domain.Payment      `json:"-"`
	Invoice      *domain.Invoice      `json:"-"`
	Subscription *domain.Subscription `json:"-"`
}

func addInterval(ms int64, interval string) int64 {
	t := time.UnixMilli(ms).UTC()
	y, m, d := t.Date()
	if interval == domain.IntervalYear {
		y++
	} else {
		m++
	}
	// Keep the day of month, or the month's last day when it has fewer.
	last := time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if d > last {
		d = last
	}
	return time.Date(y, m, d, t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), time.UTC).UnixMilli()
}

func (s *BillingService) checkoutURLs(wid, pid, providerID string) (ret, cb string, err error) {
	base := s.publicURL()
	if base == "" {
		return "", "", domain.Invalid("set the panel's public address (Panel settings → Panel address) before taking payments: the bank sends customers and notifications back to it")
	}
	if !strings.HasPrefix(base, "https://") && !s.Dev {
		return "", "", domain.Invalid("the panel's public address must use https to take payments")
	}
	return base + "/settings/workspaces/" + wid + "/billing?payment=" + pid, base + "/api/v1/billing/callback/" + providerID, nil
}

// issueInvoice numbers and stores an open invoice with the buyer and seller
// details as they are now.
func (s *BillingService) issueInvoice(ctx context.Context, w domain.Workspace, sub *domain.Subscription, plan domain.Plan, start, end, due int64, desc string) (domain.Invoice, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return domain.Invoice{}, err
	}
	prof, err := s.Store.GetBillingProfile(ctx, w.ID)
	if err != nil {
		return domain.Invoice{}, err
	}
	buyer := map[string]string{"workspace": w.Name, "name": prof.Name, "email": prof.Email, "tax_id": prof.TaxID,
		"address": prof.Address, "country": prof.Country}
	if buyer["email"] == "" {
		if u, err := s.Store.GetUserByID(ctx, w.OwnerID); err == nil {
			buyer["email"] = u.Email
		}
	}
	seller := map[string]string{"name": set.SellerName, "tax_id": set.SellerTaxID, "address": set.SellerAddress,
		"email": set.SellerEmail, "note": set.InvoiceNote}
	bj, _ := json.Marshal(buyer)
	sj, _ := json.Marshal(seller)
	now := s.nowMS()
	v := domain.Invoice{ID: uuid.NewString(), WorkspaceID: w.ID, WorkspaceName: w.Name, PlanID: plan.ID, Description: desc,
		AmountMinor: plan.PriceMinor, Currency: plan.Currency, PeriodStartMS: start, PeriodEndMS: end, Status: domain.InvoiceOpen,
		BuyerJSON: string(bj), SellerJSON: string(sj), DueAtMS: due, CreatedAtMS: now, UpdatedAtMS: now}
	if sub != nil {
		v.SubscriptionID = sub.ID
	}
	if err := s.Store.CreateInvoice(ctx, &v, set.InvoicePrefix, s.now().UTC().Year()); err != nil {
		return domain.Invoice{}, err
	}
	return v, nil
}

func planPeriodText(p domain.Plan) string {
	if p.Interval == domain.IntervalYear {
		return "1 year"
	}
	return "1 month"
}

// Subscribe starts a plan for a workspace. A free plan or one with a trial
// starts at once; otherwise the first invoice is issued and, with a card
// provider, the customer is sent to the bank to pay it (saving the card for
// renewals). The plan starts when that payment succeeds. A workspace on a
// free or suspended subscription may subscribe again; the old one ends when
// the new one starts.
func (s *BillingService) Subscribe(ctx context.Context, actor domain.User, wid, planID, providerID string) (CheckoutResult, error) {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceOwner); err != nil {
		return CheckoutResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.Store.GetWorkspace(ctx, wid)
	if err != nil {
		return CheckoutResult{}, err
	}
	plan, err := s.Store.GetPlan(ctx, planID)
	if err != nil {
		return CheckoutResult{}, err
	}
	if plan.Archived || (!plan.Public && !ManagesBilling(actor)) {
		return CheckoutResult{}, domain.Invalid("this plan is not offered")
	}
	live, err := s.Store.LiveSubscription(ctx, wid)
	hasLive := err == nil
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return CheckoutResult{}, err
	}
	if hasLive {
		cur, err := s.Store.GetPlan(ctx, live.PlanID)
		if err != nil {
			return CheckoutResult{}, err
		}
		if cur.PriceMinor > 0 && live.Status != domain.SubSuspended && live.Status != domain.SubTrialing {
			return CheckoutResult{}, domain.Invalid("the workspace already has a paid plan; change the plan instead (it switches at the next renewal)")
		}
		if live.Status == domain.SubTrialing && live.PlanID == planID {
			return CheckoutResult{}, domain.Invalid("the workspace is already trying this plan")
		}
	}
	now := s.nowMS()
	// Free plans and trials need no payment now.
	if plan.PriceMinor == 0 || (plan.TrialDays > 0 && !hasLive) {
		sub := domain.Subscription{ID: uuid.NewString(), WorkspaceID: wid, PlanID: plan.ID, Status: domain.SubActive,
			ProviderID: providerID, CurrentPeriodStartMS: now, CurrentPeriodEndMS: addInterval(now, plan.Interval),
			CreatedBy: actor.ID, CreatedAtMS: now, UpdatedAtMS: now}
		if plan.PriceMinor > 0 {
			if _, _, err := s.provider(ctx, providerID, true); err != nil {
				return CheckoutResult{}, err
			}
			sub.Status, sub.CurrentPeriodEndMS = domain.SubTrialing, now+plan.TrialDays*86400000
		} else {
			sub.ProviderID = ""
		}
		if hasLive {
			s.endSubscription(ctx, live, now)
		}
		if err := s.Store.PutSubscription(ctx, sub); err != nil {
			return CheckoutResult{}, err
		}
		s.notifyOwner(ctx, w, "Plan started: "+plan.Name, fmt.Sprintf("%s is now on the %s plan.", w.Name, plan.Name))
		return CheckoutResult{Subscription: &sub}, nil
	}
	d, p, err := s.provider(ctx, providerID, true)
	if err != nil {
		return CheckoutResult{}, err
	}
	desc := fmt.Sprintf("%s plan, %s", plan.Name, planPeriodText(plan))
	if !d.Features.Checkout {
		// Bank transfer: an open invoice the customer pays by transfer.
		_, days := s.manualInstructions(ctx)
		inv, err := s.issueInvoice(ctx, w, nil, plan, 0, 0, now+days*86400000, desc)
		if err != nil {
			return CheckoutResult{}, err
		}
		s.notifyOwner(ctx, w, "Invoice "+inv.Number+" issued", fmt.Sprintf("Pay %s %s by bank transfer to start the %s plan.",
			billing.FormatMinor(inv.AmountMinor), inv.Currency, plan.Name))
		return CheckoutResult{Invoice: &inv}, nil
	}
	// Refuse before numbering an invoice when the payment page cannot open.
	if _, _, err := s.checkoutURLs(w.ID, "", d.ID); err != nil {
		return CheckoutResult{}, err
	}
	inv, err := s.issueInvoice(ctx, w, nil, plan, 0, 0, now, desc)
	if err != nil {
		return CheckoutResult{}, err
	}
	r, err := s.checkout(ctx, actor, w, d, p, inv, domain.PurposeSubscribe, plan.ID)
	if err != nil {
		// The bank never showed a page: nothing is owed for this attempt.
		inv.Status, inv.UpdatedAtMS = domain.InvoiceVoid, s.nowMS()
		_ = s.Store.UpdateInvoice(ctx, inv)
	}
	return r, err
}

// checkout opens the bank's page for an invoice (or, with no invoice and a
// zero amount, for saving a card).
func (s *BillingService) checkout(ctx context.Context, actor domain.User, w domain.Workspace, d billing.Descriptor, p billing.Provider,
	inv domain.Invoice, purpose, planID string) (CheckoutResult, error) {
	now := s.nowMS()
	pay := domain.Payment{ID: uuid.NewString(), InvoiceID: inv.ID, WorkspaceID: w.ID, ProviderID: d.ID, Purpose: purpose, PlanID: planID,
		AmountMinor: inv.AmountMinor, Currency: inv.Currency, Status: domain.PayCreated, SaveMethod: d.Features.SavedCards,
		CreatedBy: actor.ID, CreatedAtMS: now, UpdatedAtMS: now}
	ret, cb, err := s.checkoutURLs(w.ID, pay.ID, d.ID)
	if err != nil {
		return CheckoutResult{}, err
	}
	if err := s.Store.PutPayment(ctx, pay); err != nil {
		return CheckoutResult{}, err
	}
	desc := inv.Description
	if desc == "" {
		desc = "Save a card"
	}
	res, err := p.CreateCheckout(ctx, billing.CheckoutRequest{PaymentID: pay.ID, AmountMinor: pay.AmountMinor, Currency: pay.Currency,
		Description: desc, ReturnURL: ret, CallbackURL: cb, SaveCard: pay.SaveMethod})
	pay.UpdatedAtMS = s.nowMS()
	if err != nil {
		pay.Status, pay.Failure = domain.PayFailed, truncateString(err.Error(), 500)
		_ = s.Store.PutPayment(ctx, pay)
		s.log().Warn("billing: checkout", "provider", d.ID, "payment", pay.ID, "err", err)
		return CheckoutResult{}, domain.Invalid("the payment page could not be opened: " + err.Error())
	}
	if res.Warning != "" {
		s.log().Warn("billing: checkout", "provider", d.ID, "payment", pay.ID, "warning", res.Warning)
	}
	pay.ProviderRef, pay.CheckoutURL, pay.Status = res.Ref, res.RedirectURL, domain.PayPending
	if err := s.Store.PutPayment(ctx, pay); err != nil {
		return CheckoutResult{}, err
	}
	return CheckoutResult{RedirectURL: res.RedirectURL, Payment: &pay, Invoice: &inv}, nil
}

// PayInvoice opens the bank's page for an open invoice of the workspace.
func (s *BillingService) PayInvoice(ctx context.Context, actor domain.User, wid, invoiceID, providerID string) (CheckoutResult, error) {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceOwner); err != nil {
		return CheckoutResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, err := s.Store.GetInvoice(ctx, invoiceID)
	if err != nil || inv.WorkspaceID != wid {
		return CheckoutResult{}, domain.ErrNotFound
	}
	if inv.Status != domain.InvoiceOpen {
		return CheckoutResult{}, domain.Invalid("this invoice is not open")
	}
	if inv.AmountMinor == 0 {
		return CheckoutResult{}, domain.Invalid("this invoice has nothing to pay")
	}
	d, p, err := s.provider(ctx, providerID, true)
	if err != nil {
		return CheckoutResult{}, err
	}
	if !d.Features.Checkout {
		return CheckoutResult{}, domain.Invalid(d.Name + " has no payment page; pay by bank transfer using the instructions on the invoice")
	}
	w, err := s.Store.GetWorkspace(ctx, wid)
	if err != nil {
		return CheckoutResult{}, err
	}
	purpose := domain.PurposeInvoice
	if inv.SubscriptionID == "" {
		purpose = domain.PurposeSubscribe
	}
	return s.checkout(ctx, actor, w, d, p, inv, purpose, inv.PlanID)
}

// AddCard saves a card without taking money, with providers that allow it.
func (s *BillingService) AddCard(ctx context.Context, actor domain.User, wid, providerID string) (CheckoutResult, error) {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceOwner); err != nil {
		return CheckoutResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, p, err := s.provider(ctx, providerID, true)
	if err != nil {
		return CheckoutResult{}, err
	}
	if !d.Features.ZeroAmountCard {
		return CheckoutResult{}, domain.Invalid(d.Name + " saves a card only with a payment: the card you pay the next invoice with is saved")
	}
	w, err := s.Store.GetWorkspace(ctx, wid)
	if err != nil {
		return CheckoutResult{}, err
	}
	cur := "GEL"
	if sub, err := s.Store.LiveSubscription(ctx, wid); err == nil {
		if pl, err := s.Store.GetPlan(ctx, sub.PlanID); err == nil {
			cur = pl.Currency
		}
	}
	return s.checkout(ctx, actor, w, d, p, domain.Invoice{Currency: cur}, domain.PurposeCard, "")
}

// RemoveCard deletes a saved card at the provider and here. Renewals then
// produce an open invoice to pay at checkout.
func (s *BillingService) RemoveCard(ctx context.Context, actor domain.User, wid, methodID string) error {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceOwner); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.Store.GetPaymentMethod(ctx, methodID)
	if err != nil || m.WorkspaceID != wid || m.DeletedAtMS != 0 {
		return domain.ErrNotFound
	}
	if _, p, err := s.provider(ctx, m.ProviderID, false); err == nil {
		if tok, err := s.methodToken(m); err == nil {
			if err := p.DeleteCard(ctx, tok); err != nil && !errors.Is(err, billing.ErrNotSupported) {
				// The card is forgotten here either way: the panel will not
				// charge it again.
				s.log().Warn("billing: delete card at provider", "provider", m.ProviderID, "method", m.ID, "err", err)
			}
		}
	}
	return s.Store.DeletePaymentMethod(ctx, methodID, s.nowMS())
}

func (s *BillingService) methodToken(m domain.PaymentMethod) (string, error) {
	pt, err := s.Keys.Open(secrets.BillingMethodNS(m.ID), "token", secrets.Sealed{Ciphertext: m.TokenCipher, Nonce: m.TokenNonce, KeyID: m.TokenKeyID})
	return string(pt), err
}

// ---- plan changes ----

// ChangePlan switches a workspace's paid subscription to another plan at
// its next renewal (a trial switches at once). Choosing the current plan
// again cancels a pending change.
func (s *BillingService) ChangePlan(ctx context.Context, actor domain.User, wid, planID string) (domain.Subscription, error) {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceOwner); err != nil {
		return domain.Subscription{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, err := s.Store.LiveSubscription(ctx, wid)
	if err != nil {
		return domain.Subscription{}, err
	}
	plan, err := s.Store.GetPlan(ctx, planID)
	if err != nil {
		return domain.Subscription{}, err
	}
	if plan.Archived || (!plan.Public && !ManagesBilling(actor)) {
		return domain.Subscription{}, domain.Invalid("this plan is not offered")
	}
	switch {
	case planID == sub.PlanID:
		sub.PendingPlanID = ""
	case sub.Status == domain.SubTrialing:
		sub.PlanID, sub.PendingPlanID = planID, ""
	default:
		sub.PendingPlanID = planID
	}
	sub.UpdatedAtMS = s.nowMS()
	return sub, s.Store.PutSubscription(ctx, sub)
}

// Cancel ends a subscription at the end of its period (at once for a free
// or suspended one). Resume undoes a cancellation that has not happened yet.
func (s *BillingService) Cancel(ctx context.Context, actor domain.User, wid string, cancel bool) (domain.Subscription, error) {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceOwner); err != nil {
		return domain.Subscription{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, err := s.Store.LiveSubscription(ctx, wid)
	if err != nil {
		return domain.Subscription{}, err
	}
	now := s.nowMS()
	plan, _ := s.Store.GetPlan(ctx, sub.PlanID)
	if cancel && (plan.PriceMinor == 0 || sub.Status == domain.SubSuspended) {
		s.endSubscription(ctx, sub, now)
		sub.Status, sub.CanceledAtMS = domain.SubCanceled, now
		return sub, nil
	}
	sub.CancelAtPeriodEnd, sub.UpdatedAtMS = cancel, now
	return sub, s.Store.PutSubscription(ctx, sub)
}

// endSubscription cancels a subscription now and voids its open invoices.
func (s *BillingService) endSubscription(ctx context.Context, sub domain.Subscription, now int64) {
	sub.Status, sub.CanceledAtMS, sub.NextRetryMS, sub.UpdatedAtMS = domain.SubCanceled, now, 0, now
	if err := s.Store.PutSubscription(ctx, sub); err != nil {
		s.log().Warn("billing: cancel subscription", "subscription", sub.ID, "err", err)
	}
	invs, err := s.Store.ListInvoices(ctx, sub.WorkspaceID, domain.InvoiceOpen, 100)
	if err != nil {
		return
	}
	for _, v := range invs {
		if v.SubscriptionID == sub.ID {
			v.Status, v.UpdatedAtMS = domain.InvoiceVoid, now
			_ = s.Store.UpdateInvoice(ctx, v)
		}
	}
}

// AssignInput is an administrator's direct assignment of a plan.
type AssignInput struct {
	PlanID     string `json:"plan_id"`
	PeriodDays int64  `json:"period_days"` // the first period's length (0 = the plan's interval)
}

// AssignPlan puts a workspace on a plan without payment (replacing any live
// subscription). Renewals then invoice as usual; for a plan that is never
// charged, assign a free (hidden) plan.
func (s *BillingService) AssignPlan(ctx context.Context, actor domain.User, wid string, in AssignInput) (domain.Subscription, error) {
	if err := s.requireAdmin(actor); err != nil {
		return domain.Subscription{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := s.Store.GetWorkspace(ctx, wid)
	if err != nil {
		return domain.Subscription{}, err
	}
	plan, err := s.Store.GetPlan(ctx, in.PlanID)
	if err != nil {
		return domain.Subscription{}, err
	}
	if in.PeriodDays < 0 || in.PeriodDays > 3660 {
		return domain.Subscription{}, domain.Invalid("the first period is 1–3660 days")
	}
	now := s.nowMS()
	end := addInterval(now, plan.Interval)
	if in.PeriodDays > 0 {
		end = now + in.PeriodDays*86400000
	}
	sub := domain.Subscription{ID: uuid.NewString(), WorkspaceID: wid, PlanID: plan.ID, Status: domain.SubActive,
		CurrentPeriodStartMS: now, CurrentPeriodEndMS: end, CreatedBy: actor.ID, CreatedAtMS: now, UpdatedAtMS: now}
	if live, err := s.Store.LiveSubscription(ctx, wid); err == nil {
		sub.ProviderID, sub.PaymentMethodID = live.ProviderID, live.PaymentMethodID
		s.endSubscription(ctx, live, now)
	}
	if err := s.Store.PutSubscription(ctx, sub); err != nil {
		return domain.Subscription{}, err
	}
	s.notifyOwner(ctx, w, "Plan changed: "+plan.Name, fmt.Sprintf("An administrator put %s on the %s plan.", w.Name, plan.Name))
	return sub, nil
}

// AdminCancel ends a workspace's subscription now.
func (s *BillingService) AdminCancel(ctx context.Context, actor domain.User, wid string) error {
	if err := s.requireAdmin(actor); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sub, err := s.Store.LiveSubscription(ctx, wid)
	if err != nil {
		return err
	}
	s.endSubscription(ctx, sub, s.nowMS())
	return nil
}

// ---- settling payments ----

// RefreshPayment asks the provider about one of the workspace's payments
// (the customer's return from the bank).
func (s *BillingService) RefreshPayment(ctx context.Context, actor domain.User, wid, paymentID string) (domain.Payment, error) {
	if _, err := s.workspaceAccess(ctx, actor, wid, domain.WorkspaceAdmin); err != nil {
		return domain.Payment{}, err
	}
	pay, err := s.Store.GetPayment(ctx, paymentID)
	if err != nil || pay.WorkspaceID != wid {
		return domain.Payment{}, domain.ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sync(ctx, paymentID)
}

// Callback handles a provider's notification: it authenticates it, then
// asks the provider for the payment's status. An unknown payment is
// acknowledged and ignored.
func (s *BillingService) Callback(ctx context.Context, providerID string, r billing.CallbackRequest) error {
	_, p, err := s.provider(ctx, providerID, false)
	if err != nil {
		return err
	}
	ref, err := p.Callback(ctx, r)
	if err != nil {
		return err
	}
	pay, err := s.Store.PaymentByRef(ctx, providerID, ref)
	if errors.Is(err, domain.ErrNotFound) {
		s.log().Info("billing: callback for an unknown payment", "provider", providerID, "ref", ref)
		return nil
	}
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.sync(ctx, pay.ID)
	return err
}

// sync settles a payment from the provider's status. Callers hold mu.
func (s *BillingService) sync(ctx context.Context, paymentID string) (domain.Payment, error) {
	pay, err := s.Store.GetPayment(ctx, paymentID)
	if err != nil {
		return pay, err
	}
	if pay.Final() || pay.ProviderRef == "" || pay.Status == domain.PayUnknown {
		return pay, nil
	}
	_, p, err := s.provider(ctx, pay.ProviderID, false)
	if err != nil {
		return pay, err
	}
	st, err := p.Status(ctx, pay.ProviderRef)
	if err != nil {
		pay.UpdatedAtMS = s.nowMS()
		_ = s.Store.PutPayment(ctx, pay)
		return pay, err
	}
	return s.apply(ctx, pay, st)
}

// apply records what the provider reported. Callers hold mu.
func (s *BillingService) apply(ctx context.Context, pay domain.Payment, st billing.PaymentStatus) (domain.Payment, error) {
	now := s.nowMS()
	pay.UpdatedAtMS = now
	if st.Ref != "" && pay.ProviderRef == "" {
		pay.ProviderRef = st.Ref
	}
	switch st.Status {
	case domain.PaySucceeded:
		if st.AmountMinor != 0 && st.AmountMinor != pay.AmountMinor {
			pay.Status, pay.Failure = domain.PayUnknown, fmt.Sprintf("the bank reports %s %s, not %s %s; check it at the bank",
				billing.FormatMinor(st.AmountMinor), pay.Currency, billing.FormatMinor(pay.AmountMinor), pay.Currency)
			s.notifyAdmins(ctx, "Payment needs checking", "A payment's amount does not match its invoice: "+pay.Failure)
			return pay, s.Store.PutPayment(ctx, pay)
		}
		if st.RefundedMinor > pay.RefundedMinor {
			pay.RefundedMinor = st.RefundedMinor
		}
		pay.Status, pay.CompletedAtMS, pay.Failure = domain.PaySucceeded, now, ""
		if pay.SaveMethod && st.Card != nil && st.Card.Token != "" && pay.MethodID == "" {
			if id, err := s.saveCard(ctx, pay, *st.Card); err != nil {
				s.log().Warn("billing: save card", "payment", pay.ID, "err", err)
			} else {
				pay.MethodID = id
			}
		}
		if err := s.Store.PutPayment(ctx, pay); err != nil {
			return pay, err
		}
		if pay.InvoiceID != "" {
			if err := s.invoicePaid(ctx, pay.InvoiceID, pay); err != nil {
				return pay, err
			}
		} else if pay.Purpose == domain.PurposeCard && pay.MethodID != "" {
			if sub, err := s.Store.LiveSubscription(ctx, pay.WorkspaceID); err == nil {
				sub.PaymentMethodID, sub.ProviderID, sub.UpdatedAtMS = pay.MethodID, pay.ProviderID, now
				_ = s.Store.PutSubscription(ctx, sub)
			}
		}
		return pay, nil
	case domain.PayFailed, domain.PayExpired, domain.PayCanceled:
		pay.Status, pay.CompletedAtMS = st.Status, now
		pay.Failure = truncateString(st.Failure, 500)
		if err := s.Store.PutPayment(ctx, pay); err != nil {
			return pay, err
		}
		if pay.Purpose == domain.PurposeRenew {
			s.renewalFailed(ctx, pay)
		}
		return pay, nil
	}
	pay.Status = domain.PayPending
	return pay, s.Store.PutPayment(ctx, pay)
}

func (s *BillingService) saveCard(ctx context.Context, pay domain.Payment, c billing.SavedCard) (string, error) {
	id := uuid.NewString()
	sealed, err := s.Keys.Seal(secrets.BillingMethodNS(id), "token", []byte(c.Token))
	if err != nil {
		return "", err
	}
	m := domain.PaymentMethod{ID: id, WorkspaceID: pay.WorkspaceID, ProviderID: pay.ProviderID, TokenCipher: sealed.Ciphertext,
		TokenNonce: sealed.Nonce, TokenKeyID: sealed.KeyID, CardMask: truncateString(c.Mask, 64), CardExpiry: truncateString(c.Expiry, 16),
		BoundAmountMinor: c.BoundAmountMinor, BoundCurrency: c.BoundCurrency, CreatedBy: pay.CreatedBy, CreatedAtMS: s.nowMS()}
	return id, s.Store.CreatePaymentMethod(ctx, m)
}

// invoicePaid marks an invoice paid and starts or extends its subscription.
// Callers hold mu.
func (s *BillingService) invoicePaid(ctx context.Context, invoiceID string, pay domain.Payment) error {
	inv, err := s.Store.GetInvoice(ctx, invoiceID)
	if err != nil {
		return err
	}
	if inv.Status == domain.InvoicePaid {
		return nil
	}
	now := s.nowMS()
	inv.Status, inv.PaidAtMS, inv.UpdatedAtMS = domain.InvoicePaid, now, now
	if err := s.Store.UpdateInvoice(ctx, inv); err != nil {
		return err
	}
	w, err := s.Store.GetWorkspace(ctx, inv.WorkspaceID)
	if err != nil {
		return nil // the workspace was deleted: the invoice is paid, nothing to start
	}
	if inv.SubscriptionID == "" {
		if inv.PlanID == "" {
			return nil
		}
		plan, err := s.Store.GetPlan(ctx, inv.PlanID)
		if err != nil {
			return err
		}
		sub := domain.Subscription{ID: uuid.NewString(), WorkspaceID: w.ID, PlanID: plan.ID, Status: domain.SubActive,
			ProviderID: pay.ProviderID, PaymentMethodID: pay.MethodID, CurrentPeriodStartMS: now,
			CurrentPeriodEndMS: addInterval(now, plan.Interval), CreatedBy: pay.CreatedBy, CreatedAtMS: now, UpdatedAtMS: now}
		if live, err := s.Store.LiveSubscription(ctx, w.ID); err == nil {
			if sub.PaymentMethodID == "" && live.ProviderID == sub.ProviderID {
				sub.PaymentMethodID = live.PaymentMethodID
			}
			s.endSubscription(ctx, live, now)
		}
		if err := s.Store.PutSubscription(ctx, sub); err != nil {
			return err
		}
		// Record the period the first invoice paid for.
		inv.SubscriptionID, inv.PeriodStartMS, inv.PeriodEndMS = sub.ID, sub.CurrentPeriodStartMS, sub.CurrentPeriodEndMS
		s.notifyOwner(ctx, w, "Payment received: "+plan.Name, fmt.Sprintf("%s is now on the %s plan until %s.", w.Name, plan.Name,
			time.UnixMilli(sub.CurrentPeriodEndMS).UTC().Format("2 Jan 2006")))
		return s.setInvoicePeriod(ctx, inv)
	}
	sub, err := s.Store.GetSubscription(ctx, inv.SubscriptionID)
	if err != nil || !sub.Live() {
		return nil
	}
	if inv.PeriodStartMS >= sub.CurrentPeriodEndMS-1000 || sub.Status != domain.SubActive {
		if inv.PeriodEndMS > sub.CurrentPeriodEndMS {
			sub.CurrentPeriodStartMS, sub.CurrentPeriodEndMS = inv.PeriodStartMS, inv.PeriodEndMS
		}
		sub.Status, sub.RetryCount, sub.NextRetryMS = domain.SubActive, 0, 0
	}
	if pay.MethodID != "" {
		sub.PaymentMethodID, sub.ProviderID = pay.MethodID, pay.ProviderID
	}
	sub.UpdatedAtMS = now
	if err := s.Store.PutSubscription(ctx, sub); err != nil {
		return err
	}
	s.notifyOwner(ctx, w, "Payment received: invoice "+inv.Number, fmt.Sprintf("%s %s received for %s.",
		billing.FormatMinor(inv.AmountMinor), inv.Currency, w.Name))
	return nil
}

// setInvoicePeriod is the one invoice change besides state: the first
// invoice learns its subscription and period when the subscription starts.
func (s *BillingService) setInvoicePeriod(ctx context.Context, inv domain.Invoice) error {
	return s.Store.SetInvoicePeriod(ctx, inv.ID, inv.SubscriptionID, inv.PeriodStartMS, inv.PeriodEndMS)
}

// ---- renewals ----

// Run renews subscriptions and settles open payments every minute until
// ctx ends.
func (s *BillingService) Run(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick runs one pass: due renewals, then payments still waiting on a
// provider.
func (s *BillingService) Tick(ctx context.Context) {
	now := s.nowMS()
	subs, err := s.Store.DueSubscriptions(ctx, now)
	if err != nil {
		s.log().Warn("billing: due subscriptions", "err", err)
	}
	for _, sub := range subs {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		if err := s.renew(ctx, sub.ID); err != nil {
			s.log().Warn("billing: renew", "subscription", sub.ID, "err", err)
		}
		s.mu.Unlock()
	}
	open, err := s.Store.OpenPayments(ctx, now-2*60000)
	if err != nil {
		s.log().Warn("billing: open payments", "err", err)
		return
	}
	for _, pay := range open {
		if ctx.Err() != nil {
			return
		}
		s.mu.Lock()
		s.settleOpen(ctx, pay.ID, now)
		s.mu.Unlock()
	}
}

// settleOpen checks a payment that is still waiting. Callers hold mu.
func (s *BillingService) settleOpen(ctx context.Context, id string, now int64) {
	pay, err := s.Store.GetPayment(ctx, id)
	if err != nil || pay.Final() || pay.Status == domain.PayUnknown {
		return
	}
	if pay.ProviderRef == "" {
		// Stored but never handed to the provider (the panel stopped in
		// between). A checkout's page was never shown, so it is dropped; a
		// renewal might have reached the bank, so an administrator checks.
		if now-pay.CreatedAtMS < 10*60000 {
			return
		}
		if pay.Purpose == domain.PurposeRenew {
			pay.Status, pay.Failure = domain.PayUnknown, "the panel stopped while charging; check the bank before charging again"
			s.notifyAdmins(ctx, "Renewal needs checking", "A renewal charge was interrupted; check the payment at the bank.")
		} else {
			pay.Status, pay.Failure, pay.CompletedAtMS = domain.PayExpired, "never sent to the payment provider", now
		}
		pay.UpdatedAtMS = now
		_ = s.Store.PutPayment(ctx, pay)
		return
	}
	if _, err := s.sync(ctx, id); err != nil {
		s.log().Warn("billing: payment status", "payment", id, "err", err)
	}
	// A checkout nobody finished in a week is given up.
	if pay, err := s.Store.GetPayment(ctx, id); err == nil && !pay.Final() && pay.Status != domain.PayUnknown &&
		pay.Purpose != domain.PurposeRenew && now-pay.CreatedAtMS > 7*86400000 {
		pay.Status, pay.Failure, pay.CompletedAtMS, pay.UpdatedAtMS = domain.PayExpired, "not completed within a week", now, now
		_ = s.Store.PutPayment(ctx, pay)
	}
}

// renew moves one due subscription on. Callers hold mu.
func (s *BillingService) renew(ctx context.Context, id string) error {
	sub, err := s.Store.GetSubscription(ctx, id)
	if err != nil {
		return err
	}
	now := s.nowMS()
	if !sub.Live() || sub.Status == domain.SubSuspended {
		return nil
	}
	if sub.Status == domain.SubPastDue && sub.NextRetryMS > now {
		return nil
	}
	if sub.Status != domain.SubPastDue && sub.CurrentPeriodEndMS > now {
		return nil
	}
	w, err := s.Store.GetWorkspace(ctx, sub.WorkspaceID)
	if err != nil {
		return err
	}
	if sub.CancelAtPeriodEnd && sub.CurrentPeriodEndMS <= now {
		s.endSubscription(ctx, sub, now)
		s.notifyOwner(ctx, w, "Plan ended", fmt.Sprintf("The plan of %s ended as requested. The panel's default allowance applies now.", w.Name))
		return nil
	}
	// A pending change applies from the period being renewed.
	if sub.PendingPlanID != "" && sub.Status != domain.SubPastDue {
		sub.PlanID, sub.PendingPlanID = sub.PendingPlanID, ""
	}
	plan, err := s.Store.GetPlan(ctx, sub.PlanID)
	if err != nil {
		return err
	}
	start := sub.CurrentPeriodEndMS
	end := addInterval(start, plan.Interval)
	if plan.PriceMinor == 0 {
		sub.CurrentPeriodStartMS, sub.CurrentPeriodEndMS, sub.Status, sub.RetryCount, sub.NextRetryMS, sub.UpdatedAtMS =
			start, end, domain.SubActive, 0, 0, now
		return s.Store.PutSubscription(ctx, sub)
	}
	inv, err := s.Store.PeriodInvoice(ctx, sub.ID, start)
	if errors.Is(err, domain.ErrNotFound) {
		inv, err = s.issueInvoice(ctx, w, &sub, plan, start, end, start, fmt.Sprintf("%s plan, %s – %s", plan.Name,
			time.UnixMilli(start).UTC().Format("2 Jan 2006"), time.UnixMilli(end).UTC().Format("2 Jan 2006")))
	}
	if err != nil {
		return err
	}
	if err := s.Store.PutSubscription(ctx, sub); err != nil { // the plan switch, if any
		return err
	}
	if inv.Status == domain.InvoicePaid {
		// Paid already (for example by hand): move to the paid period.
		sub.CurrentPeriodStartMS, sub.CurrentPeriodEndMS = inv.PeriodStartMS, inv.PeriodEndMS
		sub.Status, sub.RetryCount, sub.NextRetryMS, sub.UpdatedAtMS = domain.SubActive, 0, 0, now
		return s.Store.PutSubscription(ctx, sub)
	}
	// Wait for a charge that is still in flight.
	pays, err := s.Store.InvoicePayments(ctx, inv.ID)
	if err != nil {
		return err
	}
	for _, p := range pays {
		if p.Status == domain.PayPending || p.Status == domain.PayCreated || p.Status == domain.PayUnknown {
			return nil
		}
	}
	reason := s.chargeSaved(ctx, w, &sub, inv)
	if reason == "" {
		return nil // charged, or the charge is pending
	}
	return s.dunning(ctx, w, sub, inv, reason)
}

// chargeSaved charges the subscription's saved card for an invoice. It
// returns "" when the charge succeeded or is pending, else why the invoice
// stays open. Callers hold mu.
func (s *BillingService) chargeSaved(ctx context.Context, w domain.Workspace, sub *domain.Subscription, inv domain.Invoice) string {
	if sub.PaymentMethodID == "" {
		return "no card is saved for automatic payments"
	}
	m, err := s.Store.GetPaymentMethod(ctx, sub.PaymentMethodID)
	if err != nil || m.DeletedAtMS != 0 {
		return "the saved card was removed"
	}
	d, p, err := s.provider(ctx, m.ProviderID, true)
	if err != nil {
		return err.Error()
	}
	if !d.Features.SavedCards {
		return d.Name + " cannot charge saved cards"
	}
	if d.Features.FixedAmount && m.BoundAmountMinor != nil && (*m.BoundAmountMinor != inv.AmountMinor || m.BoundCurrency != inv.Currency) {
		return fmt.Sprintf("%s charges the saved card only the %s %s it was saved with; this invoice is %s %s, so pay it once at checkout",
			d.Name, billing.FormatMinor(*m.BoundAmountMinor), m.BoundCurrency, billing.FormatMinor(inv.AmountMinor), inv.Currency)
	}
	tok, err := s.methodToken(m)
	if err != nil {
		return "the saved card could not be read: " + err.Error()
	}
	now := s.nowMS()
	pay := domain.Payment{ID: uuid.NewString(), InvoiceID: inv.ID, WorkspaceID: w.ID, ProviderID: d.ID, Purpose: domain.PurposeRenew,
		PlanID: inv.PlanID, AmountMinor: inv.AmountMinor, Currency: inv.Currency, Status: domain.PayCreated, MethodID: m.ID,
		CreatedAtMS: now, UpdatedAtMS: now}
	if err := s.Store.PutPayment(ctx, pay); err != nil {
		return err.Error()
	}
	_, cb, _ := s.checkoutURLs(w.ID, pay.ID, d.ID)
	st, err := p.Charge(ctx, billing.ChargeRequest{PaymentID: pay.ID, Token: tok, AmountMinor: inv.AmountMinor, Currency: inv.Currency,
		CallbackURL: cb, Description: inv.Description})
	if err != nil {
		pay.UpdatedAtMS = s.nowMS()
		if errors.Is(err, billing.ErrUncertain) {
			pay.Status, pay.Failure = domain.PayUnknown, truncateString(err.Error(), 500)
			_ = s.Store.PutPayment(ctx, pay)
			s.notifyAdmins(ctx, "Renewal needs checking", fmt.Sprintf("Charging %s for invoice %s got no clear answer from %s. Check the bank, then settle the payment under Administration → Billing.",
				w.Name, inv.Number, d.Name))
			return "" // nothing more until an administrator settles it
		}
		pay.Status, pay.Failure, pay.CompletedAtMS = domain.PayFailed, truncateString(err.Error(), 500), pay.UpdatedAtMS
		_ = s.Store.PutPayment(ctx, pay)
		return err.Error()
	}
	st.Card = nil
	pay.ProviderRef = st.Ref
	settled, err := s.applyNoDunning(ctx, pay, st)
	if err != nil {
		return err.Error()
	}
	switch settled.Status {
	case domain.PaySucceeded, domain.PayPending, domain.PayUnknown:
		return ""
	}
	return firstNonEmptyString(settled.Failure, "the card was declined")
}

// applyNoDunning applies a renewal charge's first answer; a decline is
// handled by the caller (renew) instead of renewalFailed.
func (s *BillingService) applyNoDunning(ctx context.Context, pay domain.Payment, st billing.PaymentStatus) (domain.Payment, error) {
	if st.Status == domain.PayFailed || st.Status == domain.PayExpired || st.Status == domain.PayCanceled {
		now := s.nowMS()
		pay.Status, pay.Failure, pay.CompletedAtMS, pay.UpdatedAtMS = st.Status, truncateString(st.Failure, 500), now, now
		return pay, s.Store.PutPayment(ctx, pay)
	}
	return s.apply(ctx, pay, st)
}

func firstNonEmptyString(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// renewalFailed handles a renewal charge that failed later (after a
// pending answer). Callers hold mu.
func (s *BillingService) renewalFailed(ctx context.Context, pay domain.Payment) {
	inv, err := s.Store.GetInvoice(ctx, pay.InvoiceID)
	if err != nil || inv.SubscriptionID == "" {
		return
	}
	sub, err := s.Store.GetSubscription(ctx, inv.SubscriptionID)
	if err != nil || !sub.Live() {
		return
	}
	w, err := s.Store.GetWorkspace(ctx, sub.WorkspaceID)
	if err != nil {
		return
	}
	if err := s.dunning(ctx, w, sub, inv, firstNonEmptyString(pay.Failure, "the card was declined")); err != nil {
		s.log().Warn("billing: dunning", "subscription", sub.ID, "err", err)
	}
}

// dunning records a renewal that could not be charged: past due with the
// next retry scheduled, or suspended once the retries ran out. Callers hold
// mu.
func (s *BillingService) dunning(ctx context.Context, w domain.Workspace, sub domain.Subscription, inv domain.Invoice, reason string) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	now := s.nowMS()
	sub.RetryCount++
	sub.UpdatedAtMS = now
	amount := billing.FormatMinor(inv.AmountMinor) + " " + inv.Currency
	if int(sub.RetryCount) <= len(set.RetryDays) {
		sub.Status = domain.SubPastDue
		sub.NextRetryMS = inv.PeriodStartMS + set.RetryDays[sub.RetryCount-1]*86400000
		if sub.NextRetryMS <= now {
			sub.NextRetryMS = now + 3600000
		}
		s.notifyOwner(ctx, w, "Payment due: invoice "+inv.Number, fmt.Sprintf("%s for %s could not be charged (%s). Pay it on the workspace's Billing page before %s, or the plan is suspended.",
			amount, w.Name, reason, time.UnixMilli(s.lastRetry(sub, inv, set)).UTC().Format("2 Jan 2006")))
	} else {
		sub.Status, sub.NextRetryMS = domain.SubSuspended, 0
		s.notifyOwner(ctx, w, "Plan suspended: invoice "+inv.Number, fmt.Sprintf("%s for %s is unpaid (%s). Apps keep running, but nothing new can be created until the invoice is paid on the workspace's Billing page.",
			amount, w.Name, reason))
	}
	return s.Store.PutSubscription(ctx, sub)
}

func (s *BillingService) lastRetry(sub domain.Subscription, inv domain.Invoice, set BillingSettings) int64 {
	if len(set.RetryDays) == 0 {
		return sub.NextRetryMS
	}
	return inv.PeriodStartMS + set.RetryDays[len(set.RetryDays)-1]*86400000
}

// ---- administration ----

// AdminOverview is the Billing page for administrators.
type AdminOverview struct {
	Subscriptions []domain.Subscription
	Plans         map[string]domain.Plan
	Workspaces    map[string]string // id → name
	Payments      []domain.Payment
	Invoices      []domain.Invoice
	Attention     []domain.Payment // payments in state unknown
}

// Overview returns subscriptions, recent payments and invoices.
func (s *BillingService) Overview(ctx context.Context, actor domain.User) (AdminOverview, error) {
	if err := s.requireAdmin(actor); err != nil {
		return AdminOverview{}, err
	}
	var out AdminOverview
	var err error
	if out.Subscriptions, err = s.Store.ListSubscriptions(ctx, s.nowMS()-90*86400000); err != nil {
		return out, err
	}
	plans, err := s.Store.ListPlans(ctx)
	if err != nil {
		return out, err
	}
	out.Plans = map[string]domain.Plan{}
	for _, p := range plans {
		out.Plans[p.ID] = p
	}
	if out.Payments, err = s.Store.ListPayments(ctx, "", 200); err != nil {
		return out, err
	}
	if out.Invoices, err = s.Store.ListInvoices(ctx, "", "", 200); err != nil {
		return out, err
	}
	out.Workspaces = map[string]string{}
	for _, x := range out.Subscriptions {
		if _, ok := out.Workspaces[x.WorkspaceID]; !ok {
			if w, err := s.Store.GetWorkspace(ctx, x.WorkspaceID); err == nil {
				out.Workspaces[w.ID] = w.Name
			}
		}
	}
	for _, v := range out.Invoices {
		if _, ok := out.Workspaces[v.WorkspaceID]; !ok {
			out.Workspaces[v.WorkspaceID] = v.WorkspaceName
		}
	}
	for _, p := range out.Payments {
		if p.Status == domain.PayUnknown {
			out.Attention = append(out.Attention, p)
		}
	}
	return out, nil
}

// InvoiceDetail is one invoice with its payments.
type InvoiceDetail struct {
	Invoice      domain.Invoice
	Payments     []domain.Payment
	Instructions string
}

// Invoice returns an invoice to its workspace's owner and admins and to
// billing administrators.
func (s *BillingService) Invoice(ctx context.Context, actor domain.User, invoiceID string) (InvoiceDetail, error) {
	inv, err := s.Store.GetInvoice(ctx, invoiceID)
	if err != nil {
		return InvoiceDetail{}, err
	}
	if !ManagesBilling(actor) {
		if _, err := s.Bots.RequireWorkspaceRole(ctx, actor, inv.WorkspaceID, domain.WorkspaceAdmin); err != nil {
			return InvoiceDetail{}, domain.ErrNotFound
		}
	}
	pays, err := s.Store.InvoicePayments(ctx, inv.ID)
	if err != nil {
		return InvoiceDetail{}, err
	}
	out := InvoiceDetail{Invoice: inv, Payments: pays}
	if inv.Status == domain.InvoiceOpen {
		out.Instructions, _ = s.manualInstructions(ctx)
	}
	return out, nil
}

// MarkPaid records a bank transfer (or other payment made outside the
// panel) for an open invoice.
func (s *BillingService) MarkPaid(ctx context.Context, actor domain.User, invoiceID, reference string) (domain.Invoice, error) {
	if err := s.requireAdmin(actor); err != nil {
		return domain.Invoice{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, err := s.Store.GetInvoice(ctx, invoiceID)
	if err != nil {
		return inv, err
	}
	if inv.Status != domain.InvoiceOpen {
		return inv, domain.Invalid("only an open invoice can be marked paid")
	}
	now := s.nowMS()
	pay := domain.Payment{ID: uuid.NewString(), InvoiceID: inv.ID, WorkspaceID: inv.WorkspaceID, ProviderID: "manual",
		Purpose: domain.PurposeManual, PlanID: inv.PlanID, AmountMinor: inv.AmountMinor, Currency: inv.Currency, Status: domain.PaySucceeded,
		Failure: truncateString(strings.TrimSpace(reference), 500), CreatedBy: actor.ID, CreatedAtMS: now, UpdatedAtMS: now, CompletedAtMS: now}
	if err := s.Store.PutPayment(ctx, pay); err != nil {
		return inv, err
	}
	if err := s.invoicePaid(ctx, inv.ID, pay); err != nil {
		return inv, err
	}
	return s.Store.GetInvoice(ctx, inv.ID)
}

// VoidInvoice cancels an open invoice. A void renewal invoice does not
// end its subscription: the next pass issues a new one, so void one only
// together with cancelling or changing the subscription.
func (s *BillingService) VoidInvoice(ctx context.Context, actor domain.User, invoiceID string) (domain.Invoice, error) {
	if err := s.requireAdmin(actor); err != nil {
		return domain.Invoice{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	inv, err := s.Store.GetInvoice(ctx, invoiceID)
	if err != nil {
		return inv, err
	}
	if inv.Status != domain.InvoiceOpen {
		return inv, domain.Invalid("only an open invoice can be voided")
	}
	inv.Status, inv.UpdatedAtMS = domain.InvoiceVoid, s.nowMS()
	return inv, s.Store.UpdateInvoice(ctx, inv)
}

// Refund returns money from a successful payment: through the provider for
// card payments, or recorded only for bank transfers (send the money back
// yourself).
func (s *BillingService) Refund(ctx context.Context, actor domain.User, paymentID string, amountMinor int64) (domain.Payment, error) {
	if err := s.requireAdmin(actor); err != nil {
		return domain.Payment{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pay, err := s.Store.GetPayment(ctx, paymentID)
	if err != nil {
		return pay, err
	}
	if pay.Status != domain.PaySucceeded {
		return pay, domain.Invalid("only a successful payment can be refunded")
	}
	left := pay.AmountMinor - pay.RefundedMinor
	if amountMinor == 0 {
		amountMinor = left
	}
	if amountMinor <= 0 || amountMinor > left {
		return pay, domain.Invalid(fmt.Sprintf("refund between 0.01 and %s %s", billing.FormatMinor(left), pay.Currency))
	}
	if pay.Purpose != domain.PurposeManual {
		d, p, err := s.provider(ctx, pay.ProviderID, false)
		if err != nil {
			return pay, err
		}
		if !d.Features.Refunds || (amountMinor < pay.AmountMinor && !d.Features.PartialRefunds) {
			return pay, domain.Invalid(d.Name + " cannot refund this amount from the panel; refund it in the bank's dashboard")
		}
		if err := p.Refund(ctx, pay.ProviderRef, amountMinor, pay.AmountMinor, pay.Currency); err != nil {
			return pay, domain.Invalid("the refund was refused: " + err.Error())
		}
	}
	now := s.nowMS()
	pay.RefundedMinor += amountMinor
	pay.UpdatedAtMS = now
	if err := s.Store.PutPayment(ctx, pay); err != nil {
		return pay, err
	}
	if pay.InvoiceID != "" {
		if inv, err := s.Store.GetInvoice(ctx, pay.InvoiceID); err == nil {
			inv.RefundedMinor += amountMinor
			inv.UpdatedAtMS = now
			_ = s.Store.UpdateInvoice(ctx, inv)
		}
	}
	return pay, nil
}

// ResolvePayment settles a payment in state unknown after an administrator
// checked it at the bank.
func (s *BillingService) ResolvePayment(ctx context.Context, actor domain.User, paymentID string, succeeded bool) (domain.Payment, error) {
	if err := s.requireAdmin(actor); err != nil {
		return domain.Payment{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pay, err := s.Store.GetPayment(ctx, paymentID)
	if err != nil {
		return pay, err
	}
	if pay.Status != domain.PayUnknown {
		return pay, domain.Invalid("only a payment that needs checking can be settled by hand")
	}
	now := s.nowMS()
	pay.UpdatedAtMS, pay.CompletedAtMS = now, now
	if !succeeded {
		pay.Status = domain.PayFailed
		if err := s.Store.PutPayment(ctx, pay); err != nil {
			return pay, err
		}
		if pay.Purpose == domain.PurposeRenew {
			s.renewalFailed(ctx, pay)
		}
		return pay, nil
	}
	pay.Status, pay.Failure = domain.PaySucceeded, ""
	if err := s.Store.PutPayment(ctx, pay); err != nil {
		return pay, err
	}
	if pay.InvoiceID != "" {
		if err := s.invoicePaid(ctx, pay.InvoiceID, pay); err != nil {
			return pay, err
		}
	}
	return pay, nil
}

// ---- notifications ----

func (s *BillingService) notifyOwner(ctx context.Context, w domain.Workspace, title, body string) {
	if s.Notices == nil || w.OwnerID == "" {
		return
	}
	s.Notices.Notify(ctx, w.OwnerID, Notice{Category: domain.NotifyBilling, Title: title, Body: body,
		Link: "/settings/workspaces/" + w.ID + "/billing"})
}

func (s *BillingService) notifyAdmins(ctx context.Context, title, body string) {
	if s.Notices == nil {
		return
	}
	s.Notices.NotifyHolders(ctx, domain.PermBillingManage, Notice{Category: domain.NotifyBilling, Title: title, Body: body,
		Link: "/admin/billing"})
}
