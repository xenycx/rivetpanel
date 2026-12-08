package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/secrets"
	"github.com/xenycx/rivetpanel/internal/service"
	"github.com/xenycx/rivetpanel/internal/store/sqlite"
)

type billingRig struct {
	e      *env
	svc    *service.BillingService
	now    time.Time
	public string
}

func newBillingRig(t *testing.T) *billingRig {
	t.Helper()
	r := &billingRig{now: time.Now().UTC(), public: "http://panel.test"}
	r.e = newEnvWith(t, func(d *Deps, keys *secrets.Keyring) {
		db := d.Nodes.(*sqlite.DB)
		r.svc = &service.BillingService{Store: db, Keys: keys, Bots: d.Bots, Dev: true,
			PublicURL: func() string { return r.public }, Now: func() time.Time { return r.now },
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		d.Billing = r.svc
		d.Bots.Plans = db
		d.Audit = &service.Audit{Store: db, Bots: d.Bots}
	})
	return r
}

type billingView struct {
	Subscription *struct {
		ID                 string `json:"id"`
		Status             string `json:"status"`
		PlanID             string `json:"plan_id"`
		PaymentMethodID    string `json:"payment_method_id"`
		CurrentPeriodEndMS int64  `json:"current_period_end_ms"`
		RetryCount         int64  `json:"retry_count"`
	} `json:"subscription"`
	Methods  []struct{ ID, CardMask string } `json:"methods"`
	Invoices []struct {
		ID, Number, Status string
		AmountMinor        int64 `json:"amount_minor"`
	} `json:"invoices"`
	Payments []struct {
		ID, Status, Purpose string
		RefundedMinor       int64 `json:"refunded_minor"`
	} `json:"payments"`
}

func (r *billingRig) view(t *testing.T, c *client, ws string) billingView {
	t.Helper()
	var v billingView
	raw := c.mustStatus(200, "GET", "/api/v1/workspaces/"+ws+"/billing", nil)
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	// The page iterates these lists, so an empty one must be [] and not null.
	var lists map[string]json.RawMessage
	_ = json.Unmarshal(raw, &lists)
	for _, k := range []string{"plans", "providers", "methods", "invoices", "payments"} {
		if string(lists[k]) == "null" {
			t.Fatalf("%s is null in %s", k, raw)
		}
	}
	return v
}

// pay follows a checkout to the test provider's page, approves or declines
// it and comes back, the way a customer's browser would.
func (r *billingRig) pay(t *testing.T, c *client, ws string, checkout []byte, approve bool) {
	t.Helper()
	var out struct {
		RedirectURL string `json:"redirect_url"`
		Payment     struct{ ID string }
	}
	json.Unmarshal(checkout, &out)
	u, err := url.Parse(out.RedirectURL)
	if err != nil || !strings.HasPrefix(u.Path, "/api/v1/billing/test-checkout/") || out.Payment.ID == "" {
		t.Fatalf("checkout %s", checkout)
	}
	page, _ := r.e.app.Test(httptest.NewRequest("GET", u.Path, nil))
	if page.StatusCode != 200 {
		t.Fatalf("test checkout page: %d", page.StatusCode)
	}
	decision := "decline"
	if approve {
		decision = "approve"
	}
	req := httptest.NewRequest("POST", u.Path, strings.NewReader("decision="+decision))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, _ := r.e.app.Test(req)
	if resp.StatusCode != 303 || !strings.Contains(resp.Header.Get("Location"), "/settings/workspaces/"+ws+"/billing?payment="+out.Payment.ID) {
		t.Fatalf("decision: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	c.mustStatus(200, "POST", "/api/v1/workspaces/"+ws+"/billing/payments/"+out.Payment.ID+"/refresh", nil)
}

func TestBillingSubscribeRenewSuspendAndRecover(t *testing.T) {
	r := newBillingRig(t)
	e := r.e
	admin := e.user("root@x.io", domain.RoleAdmin)
	u := e.user("owner@x.io", domain.RoleUser)
	ws := personalWS(t, e, "owner@x.io")

	// Only billing administrators manage plans and providers.
	u.mustStatus(403, "GET", "/api/v1/admin/billing/plans", nil)
	var plan struct{ ID string }
	json.Unmarshal(admin.mustStatus(201, "POST", "/api/v1/admin/billing/plans", map[string]any{"name": "Pro", "price_minor": 1500,
		"currency": "GEL", "interval": "month", "public": true, "limits": map[string]any{"max_bots": 2}}), &plan)
	expect400(t, admin, "POST", "/api/v1/admin/billing/plans", map[string]any{"name": "Bad", "price_minor": 1, "currency": "BTC", "interval": "month"}, "currency")

	// The provider must be on before anyone can pay with it.
	expect400(t, u, "POST", "/api/v1/workspaces/"+ws+"/billing/subscribe", map[string]any{"plan_id": plan.ID, "provider_id": "test"}, "not set up")
	admin.mustStatus(200, "PUT", "/api/v1/admin/billing/providers/test", map[string]any{"enabled": true})
	var provs []struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	json.Unmarshal(admin.mustStatus(200, "GET", "/api/v1/admin/billing/providers", nil), &provs)
	ids := map[string]bool{}
	for _, p := range provs {
		ids[p.ID] = p.Enabled
	}
	if !ids["test"] || len(provs) != 4 {
		t.Fatalf("providers %+v", provs)
	}
	// Without a public address no payment page can open, and no invoice is
	// left behind for the refused attempt.
	r.public = ""
	expect400(t, u, "POST", "/api/v1/workspaces/"+ws+"/billing/subscribe", map[string]any{"plan_id": plan.ID, "provider_id": "test"}, "public address")
	if v := r.view(t, u, ws); len(v.Invoices) != 0 {
		t.Fatalf("a refused checkout left invoices: %+v", v.Invoices)
	}
	r.public = "http://panel.test"
	// Secrets are write-only and unknown settings are refused.
	expect400(t, admin, "PUT", "/api/v1/admin/billing/providers/tbc", map[string]any{"settings": map[string]string{"nope": "x"}}, "no setting")
	expect400(t, admin, "PUT", "/api/v1/admin/billing/providers/tbc", map[string]any{"enabled": true}, "fill in")

	// Subscribe: an open invoice, then the bank's page.
	checkout := u.mustStatus(200, "POST", "/api/v1/workspaces/"+ws+"/billing/subscribe", map[string]any{"plan_id": plan.ID, "provider_id": "test"})
	if v := r.view(t, u, ws); v.Subscription != nil || len(v.Invoices) != 1 || v.Invoices[0].Status != "open" {
		t.Fatalf("before paying: %+v", v)
	}
	r.pay(t, u, ws, checkout, true)
	v := r.view(t, u, ws)
	if v.Subscription == nil || v.Subscription.Status != "active" || len(v.Methods) != 1 || v.Subscription.PaymentMethodID != v.Methods[0].ID ||
		v.Invoices[0].Status != "paid" || !strings.HasPrefix(v.Invoices[0].Number, "INV-") {
		t.Fatalf("after paying: %+v", v)
	}
	firstPay := v.Payments[0].ID

	// The plan's limits apply.
	u.mustStatus(201, "POST", "/api/v1/bots", map[string]any{"name": "a", "runtime": "nodejs"})
	u.mustStatus(201, "POST", "/api/v1/bots", map[string]any{"name": "b", "runtime": "nodejs"})
	expect400(t, u, "POST", "/api/v1/bots", map[string]any{"name": "c", "runtime": "nodejs"}, "allows at most 2 bots")
	var lim struct {
		Sources map[string]string `json:"sources"`
		Plan    struct{ Name string }
	}
	json.Unmarshal(u.mustStatus(200, "GET", "/api/v1/workspaces/"+ws+"/limits", nil), &lim)
	if lim.Sources["bots"] != "plan" || lim.Plan.Name != "Pro" {
		t.Fatalf("limits %+v", lim)
	}

	// The renewal charges the saved card.
	end := v.Subscription.CurrentPeriodEndMS
	r.now = time.UnixMilli(end).Add(time.Minute)
	r.svc.Tick(t.Context())
	v = r.view(t, u, ws)
	if v.Subscription.Status != "active" || v.Subscription.CurrentPeriodEndMS <= end || len(v.Invoices) != 2 || v.Invoices[0].Status != "paid" ||
		v.Payments[0].Purpose != "renew" || v.Payments[0].Status != "succeeded" {
		t.Fatalf("after renewal: %+v", v)
	}

	// Declined renewals: past due on the retry days, then suspended.
	admin.mustStatus(200, "PUT", "/api/v1/admin/billing/providers/test", map[string]any{"settings": map[string]string{"decline_renewals": "true"}})
	start := time.UnixMilli(v.Subscription.CurrentPeriodEndMS)
	for i, day := range []int{0, 1, 3} {
		r.now = start.Add(time.Duration(day)*24*time.Hour + time.Minute)
		r.svc.Tick(t.Context())
		v = r.view(t, u, ws)
		if v.Subscription.Status != "past_due" || v.Subscription.RetryCount != int64(i+1) {
			t.Fatalf("day %d: %+v", day, v.Subscription)
		}
	}
	// Past due keeps the plan; nothing is suspended yet.
	r.now = start.Add(7*24*time.Hour + time.Minute)
	r.svc.Tick(t.Context())
	v = r.view(t, u, ws)
	if v.Subscription.Status != "suspended" || v.Invoices[0].Status != "open" {
		t.Fatalf("after the last retry: %+v", v)
	}
	u.mustStatus(204, "DELETE", "/api/v1/bots/"+firstBot(t, u), nil)
	expect400(t, u, "POST", "/api/v1/bots", map[string]any{"name": "c", "runtime": "nodejs"}, "suspended plan")

	// Paying the open invoice at checkout restores the plan.
	r.pay(t, u, ws, u.mustStatus(200, "POST", "/api/v1/workspaces/"+ws+"/billing/invoices/"+v.Invoices[0].ID+"/pay",
		map[string]any{"provider_id": "test"}), true)
	v = r.view(t, u, ws)
	if v.Subscription.Status != "active" || v.Subscription.RetryCount != 0 || v.Invoices[0].Status != "paid" {
		t.Fatalf("after paying the open invoice: %+v", v)
	}
	u.mustStatus(201, "POST", "/api/v1/bots", map[string]any{"name": "c", "runtime": "nodejs"})

	// Refunds: partial, then no more than what is left.
	admin.mustStatus(200, "POST", "/api/v1/admin/billing/payments/"+firstPay+"/refund", map[string]any{"amount_minor": 500})
	expect400(t, admin, "POST", "/api/v1/admin/billing/payments/"+firstPay+"/refund", map[string]any{"amount_minor": 1001}, "refund between")

	// Cancel at the period's end, then the defaults apply again.
	u.mustStatus(200, "POST", "/api/v1/workspaces/"+ws+"/billing/cancel", map[string]any{"cancel": true})
	r.now = time.UnixMilli(v.Subscription.CurrentPeriodEndMS).Add(time.Minute)
	r.svc.Tick(t.Context())
	if v = r.view(t, u, ws); v.Subscription != nil {
		t.Fatalf("after cancelling: %+v", v.Subscription)
	}

	// Another member's workspace stays private.
	other := e.user("other@x.io", domain.RoleUser)
	other.mustStatus(404, "GET", "/api/v1/workspaces/"+ws+"/billing", nil)
}

func firstBot(t *testing.T, c *client) string {
	t.Helper()
	var bl struct{ Bots []struct{ ID string } }
	json.Unmarshal(c.mustStatus(200, "GET", "/api/v1/bots", nil), &bl)
	if len(bl.Bots) == 0 {
		t.Fatal("no bots")
	}
	return bl.Bots[0].ID
}

func TestBillingBankTransferAndCallbacks(t *testing.T) {
	r := newBillingRig(t)
	e := r.e
	admin := e.user("root@x.io", domain.RoleAdmin)
	u := e.user("owner@x.io", domain.RoleUser)
	ws := personalWS(t, e, "owner@x.io")
	var plan struct{ ID string }
	json.Unmarshal(admin.mustStatus(201, "POST", "/api/v1/admin/billing/plans", map[string]any{"name": "Team", "price_minor": 9900,
		"currency": "GEL", "interval": "year", "public": true}), &plan)
	expect400(t, admin, "PUT", "/api/v1/admin/billing/providers/manual", map[string]any{"enabled": true}, "Payment instructions")
	admin.mustStatus(200, "PUT", "/api/v1/admin/billing/providers/manual", map[string]any{"enabled": true,
		"settings": map[string]string{"instructions": "IBAN GE00TB0000000000000000"}})

	var out struct {
		Invoice struct{ ID, Status string }
	}
	json.Unmarshal(u.mustStatus(200, "POST", "/api/v1/workspaces/"+ws+"/billing/subscribe", map[string]any{"plan_id": plan.ID, "provider_id": "manual"}), &out)
	if out.Invoice.Status != "open" {
		t.Fatalf("invoice %+v", out)
	}
	var inv struct {
		Instructions string `json:"instructions"`
	}
	json.Unmarshal(u.mustStatus(200, "GET", "/api/v1/billing/invoices/"+out.Invoice.ID, nil), &inv)
	if !strings.Contains(inv.Instructions, "IBAN") {
		t.Fatalf("instructions %+v", inv)
	}
	u.mustStatus(403, "POST", "/api/v1/admin/billing/invoices/"+out.Invoice.ID+"/mark-paid", map[string]any{"reference": "x"})
	admin.mustStatus(200, "POST", "/api/v1/admin/billing/invoices/"+out.Invoice.ID+"/mark-paid", map[string]any{"reference": "bank ref 42"})
	if v := r.view(t, u, ws); v.Subscription == nil || v.Subscription.Status != "active" {
		t.Fatalf("after marking paid: %+v", v)
	}

	// Callbacks: unknown or unconfigured providers are 404, never 500.
	for _, p := range []string{"nope", "tbc", "bog"} {
		resp, _ := e.app.Test(httptest.NewRequest("POST", "/api/v1/billing/callback/"+p, strings.NewReader(`{"PaymentId":"x"}`)))
		if resp.StatusCode != 404 {
			t.Fatalf("callback %s: %d", p, resp.StatusCode)
		}
	}
}
