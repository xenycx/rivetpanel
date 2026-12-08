package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/limiter"

	"github.com/xenycx/rivetpanel/internal/billing"
	"github.com/xenycx/rivetpanel/internal/domain"
	"github.com/xenycx/rivetpanel/internal/service"
)

// Billing routes (module "billing"). Workspace owners and admins use the
// /workspaces/:wid/billing routes; billing administrators (billing.manage)
// use /admin/billing. Payment providers notify the panel at
// /billing/callback/:provider: it is unauthenticated, so the panel only
// learns from it which payment to ask the provider about.

// billingPublicRoutes are the routes banks and the test payment page reach
// without a session; they are registered before the session middleware.
func (s *panel) billingPublicRoutes(v1 fiber.Router) {
	cbLimit := newLimiter(limiter.Config{
		Max: 120, Expiration: time.Minute,
		KeyGenerator: func(c fiber.Ctx) string { return "billing-cb:" + c.IP() },
		LimitReached: func(c fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "too many requests")
		},
	})
	v1.Post("/billing/callback/:provider", cbLimit, s.billingCallback)
	if s.billing.Dev {
		v1.Get("/billing/test-checkout/:ref", s.testCheckoutPage)
		v1.Post("/billing/test-checkout/:ref", cbLimit, s.testCheckoutDecide)
	}
}

func (s *panel) billingRoutes(authed fiber.Router) {
	authed.Get("/workspaces/:wid/billing", s.workspaceBilling)
	authed.Put("/workspaces/:wid/billing/profile", s.putBillingProfile)
	authed.Post("/workspaces/:wid/billing/subscribe", s.billingSubscribe)
	authed.Post("/workspaces/:wid/billing/change-plan", s.billingChangePlan)
	authed.Post("/workspaces/:wid/billing/cancel", s.billingCancel)
	authed.Post("/workspaces/:wid/billing/invoices/:inv/pay", s.billingPayInvoice)
	authed.Post("/workspaces/:wid/billing/cards", s.billingAddCard)
	authed.Delete("/workspaces/:wid/billing/cards/:mid", s.billingRemoveCard)
	authed.Post("/workspaces/:wid/billing/payments/:pid/refresh", s.billingRefreshPayment)
	authed.Get("/billing/invoices/:inv", s.billingInvoice)

	admin := s.requirePerm(domain.PermBillingManage)
	authed.Get("/admin/billing", admin, s.adminBillingOverview)
	authed.Get("/admin/billing/plans", admin, s.adminListPlans)
	authed.Post("/admin/billing/plans", admin, s.adminCreatePlan)
	authed.Put("/admin/billing/plans/:id", admin, s.adminUpdatePlan)
	authed.Delete("/admin/billing/plans/:id", admin, s.adminDeletePlan)
	authed.Get("/admin/billing/providers", admin, s.adminListProviders)
	authed.Put("/admin/billing/providers/:id", admin, s.adminConfigureProvider)
	authed.Post("/admin/billing/providers/:id/check", admin, s.adminCheckProvider)
	authed.Delete("/admin/billing/providers/:id", admin, s.adminRemoveProvider)
	authed.Get("/admin/billing/settings", admin, s.adminBillingSettings)
	authed.Put("/admin/billing/settings", admin, s.adminPutBillingSettings)
	authed.Post("/admin/billing/workspaces/:wid/assign", admin, s.adminAssignPlan)
	authed.Post("/admin/billing/workspaces/:wid/cancel", admin, s.adminCancelSubscription)
	authed.Post("/admin/billing/invoices/:inv/mark-paid", admin, s.adminMarkPaid)
	authed.Post("/admin/billing/invoices/:inv/void", admin, s.adminVoidInvoice)
	authed.Post("/admin/billing/payments/:pid/refund", admin, s.adminRefund)
	authed.Post("/admin/billing/payments/:pid/resolve", admin, s.adminResolvePayment)
}

// ---- JSON shapes ----

func planJSON(p domain.Plan) fiber.Map {
	return fiber.Map{"id": p.ID, "name": p.Name, "description": p.Description, "price_minor": p.PriceMinor, "currency": p.Currency,
		"interval": p.Interval, "trial_days": p.TrialDays, "limits": toQuota(p.Limits), "public": p.Public, "archived": p.Archived,
		"sort_order": p.SortOrder, "created_at_ms": p.CreatedAtMS, "updated_at_ms": p.UpdatedAtMS}
}

func subJSON(x domain.Subscription) fiber.Map {
	return fiber.Map{"id": x.ID, "workspace_id": x.WorkspaceID, "plan_id": x.PlanID, "status": x.Status, "provider_id": x.ProviderID,
		"payment_method_id": x.PaymentMethodID, "current_period_start_ms": x.CurrentPeriodStartMS,
		"current_period_end_ms": x.CurrentPeriodEndMS, "cancel_at_period_end": x.CancelAtPeriodEnd, "pending_plan_id": x.PendingPlanID,
		"retry_count": x.RetryCount, "next_retry_ms": x.NextRetryMS, "canceled_at_ms": x.CanceledAtMS, "created_at_ms": x.CreatedAtMS}
}

func invoiceJSON(v domain.Invoice) fiber.Map {
	var buyer, seller map[string]string
	_ = json.Unmarshal([]byte(v.BuyerJSON), &buyer)
	_ = json.Unmarshal([]byte(v.SellerJSON), &seller)
	return fiber.Map{"id": v.ID, "number": v.Number, "workspace_id": v.WorkspaceID, "workspace_name": v.WorkspaceName,
		"subscription_id": v.SubscriptionID, "plan_id": v.PlanID, "description": v.Description, "amount_minor": v.AmountMinor,
		"currency": v.Currency, "period_start_ms": v.PeriodStartMS, "period_end_ms": v.PeriodEndMS, "status": v.Status,
		"refunded_minor": v.RefundedMinor, "buyer": buyer, "seller": seller, "due_at_ms": v.DueAtMS, "paid_at_ms": v.PaidAtMS,
		"created_at_ms": v.CreatedAtMS}
}

func paymentJSON(p domain.Payment) fiber.Map {
	return fiber.Map{"id": p.ID, "invoice_id": p.InvoiceID, "workspace_id": p.WorkspaceID, "provider_id": p.ProviderID,
		"provider_ref": p.ProviderRef, "purpose": p.Purpose, "plan_id": p.PlanID, "amount_minor": p.AmountMinor, "currency": p.Currency,
		"status": p.Status, "refunded_minor": p.RefundedMinor, "method_id": p.MethodID, "failure": p.Failure,
		"created_at_ms": p.CreatedAtMS, "completed_at_ms": p.CompletedAtMS}
}

func mapList[T any](xs []T, f func(T) fiber.Map) []fiber.Map {
	out := make([]fiber.Map, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

func checkoutJSON(r service.CheckoutResult) fiber.Map {
	out := fiber.Map{}
	if r.RedirectURL != "" {
		out["redirect_url"] = r.RedirectURL
	}
	if r.Payment != nil {
		out["payment"] = paymentJSON(*r.Payment)
	}
	if r.Invoice != nil && r.Invoice.ID != "" {
		out["invoice"] = invoiceJSON(*r.Invoice)
	}
	if r.Subscription != nil {
		out["subscription"] = subJSON(*r.Subscription)
	}
	return out
}

// ---- workspace ----

func (s *panel) workspaceBilling(c fiber.Ctx) error {
	b, err := s.billing.WorkspaceBillingFor(c.Context(), currentUser(c), strings.Clone(c.Params("wid")))
	if err != nil {
		return err
	}
	out := fiber.Map{"workspace": fiber.Map{"id": b.Workspace.ID, "name": b.Workspace.Name, "personal": b.Workspace.Personal},
		"role": b.Role, "can_manage": b.CanManage, "plans": mapList(b.Plans, planJSON), "providers": b.Providers,
		"methods": b.Methods, "invoices": mapList(b.Invoices, invoiceJSON), "payments": mapList(b.Payments, paymentJSON),
		"profile": fiber.Map{"name": b.Profile.Name, "email": b.Profile.Email, "tax_id": b.Profile.TaxID, "address": b.Profile.Address,
			"country": b.Profile.Country},
		"instructions": b.Instructions}
	if b.Subscription != nil {
		out["subscription"] = subJSON(*b.Subscription)
	}
	if b.Plan != nil {
		out["plan"] = planJSON(*b.Plan)
	}
	if b.PendingPlan != nil {
		out["pending_plan"] = planJSON(*b.PendingPlan)
	}
	if b.Methods == nil {
		out["methods"] = []any{}
	}
	if b.Providers == nil {
		out["providers"] = []any{}
	}
	return c.JSON(out)
}

func (s *panel) putBillingProfile(c fiber.Ctx) error {
	var in service.ProfileInput
	if err := decode(c, &in); err != nil {
		return err
	}
	p, err := s.billing.SetProfile(c.Context(), currentUser(c), strings.Clone(c.Params("wid")), in)
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"name": p.Name, "email": p.Email, "tax_id": p.TaxID, "address": p.Address, "country": p.Country})
}

type planChoice struct {
	PlanID     string `json:"plan_id"`
	ProviderID string `json:"provider_id"`
}

func (s *panel) billingSubscribe(c fiber.Ctx) error {
	var in planChoice
	if err := decode(c, &in); err != nil {
		return err
	}
	wid := strings.Clone(c.Params("wid"))
	r, err := s.billing.Subscribe(c.Context(), currentUser(c), wid, in.PlanID, in.ProviderID)
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, wid+" plan="+in.PlanID+" provider="+in.ProviderID)
	return c.JSON(checkoutJSON(r))
}

func (s *panel) billingChangePlan(c fiber.Ctx) error {
	var in planChoice
	if err := decode(c, &in); err != nil {
		return err
	}
	wid := strings.Clone(c.Params("wid"))
	sub, err := s.billing.ChangePlan(c.Context(), currentUser(c), wid, in.PlanID)
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, wid+" plan="+in.PlanID)
	return c.JSON(subJSON(sub))
}

func (s *panel) billingCancel(c fiber.Ctx) error {
	var in struct {
		Cancel bool `json:"cancel"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	wid := strings.Clone(c.Params("wid"))
	sub, err := s.billing.Cancel(c.Context(), currentUser(c), wid, in.Cancel)
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, fmt.Sprintf("%s cancel=%t", wid, in.Cancel))
	return c.JSON(subJSON(sub))
}

func (s *panel) billingPayInvoice(c fiber.Ctx) error {
	var in planChoice
	if err := decode(c, &in); err != nil {
		return err
	}
	r, err := s.billing.PayInvoice(c.Context(), currentUser(c), strings.Clone(c.Params("wid")), strings.Clone(c.Params("inv")), in.ProviderID)
	if err != nil {
		return err
	}
	return c.JSON(checkoutJSON(r))
}

func (s *panel) billingAddCard(c fiber.Ctx) error {
	var in planChoice
	if err := decode(c, &in); err != nil {
		return err
	}
	r, err := s.billing.AddCard(c.Context(), currentUser(c), strings.Clone(c.Params("wid")), in.ProviderID)
	if err != nil {
		return err
	}
	return c.JSON(checkoutJSON(r))
}

func (s *panel) billingRemoveCard(c fiber.Ctx) error {
	if err := s.billing.RemoveCard(c.Context(), currentUser(c), strings.Clone(c.Params("wid")), strings.Clone(c.Params("mid"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) billingRefreshPayment(c fiber.Ctx) error {
	p, err := s.billing.RefreshPayment(c.Context(), currentUser(c), strings.Clone(c.Params("wid")), strings.Clone(c.Params("pid")))
	if err != nil && p.ID == "" {
		return err
	}
	out := paymentJSON(p)
	if err != nil {
		out["check_error"] = err.Error()
	}
	return c.JSON(out)
}

func (s *panel) billingInvoice(c fiber.Ctx) error {
	d, err := s.billing.Invoice(c.Context(), currentUser(c), strings.Clone(c.Params("inv")))
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"invoice": invoiceJSON(d.Invoice), "payments": mapList(d.Payments, paymentJSON), "instructions": d.Instructions})
}

// ---- callbacks ----

func (s *panel) billingCallback(c fiber.Ctx) error {
	provider := strings.Clone(c.Params("provider"))
	body := append([]byte(nil), c.Body()...)
	hdr := map[string]string{}
	c.Request().Header.VisitAll(func(k, v []byte) { hdr[strings.ToLower(string(k))] = string(v) })
	err := s.billing.Callback(c.Context(), provider, billing.CallbackRequest{Body: body, RemoteIP: c.IP(),
		Header: func(k string) string { return hdr[strings.ToLower(k)] }})
	var ve *domain.ValidationError
	switch {
	case err == nil:
		return c.SendStatus(fiber.StatusOK)
	case errors.Is(err, billing.ErrBadCallback):
		s.log.Warn("billing: refused callback", "provider", provider, "ip", c.IP(), "err", err)
		return fiber.NewError(fiber.StatusUnauthorized, "the notification could not be verified")
	case errors.Is(err, billing.ErrNotSupported), errors.As(err, &ve):
		return fiber.ErrNotFound
	}
	// The bank retries when it does not get 200.
	s.log.Warn("billing: callback", "provider", provider, "err", err)
	return fiber.NewError(fiber.StatusServiceUnavailable, "try again later")
}

// The test provider's payment page (development only).
func (s *panel) testCheckoutPage(c fiber.Ctx) error {
	p, ok := billing.TestCheckout(strings.Clone(c.Params("ref")))
	if !ok {
		return fiber.ErrNotFound
	}
	c.Set(fiber.HeaderContentType, "text/html; charset=utf-8")
	c.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'")
	state := ""
	if p.Status != domain.PayPending {
		state = `<p class="done">This payment is ` + html.EscapeString(p.Status) + `.</p>`
	}
	save := ""
	if p.SaveCard {
		save = `<p>The card 4111 11•• •••• 1111 will be saved for automatic renewals.</p>`
	}
	return c.SendString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Test payment</title><style>body{font:16px system-ui,sans-serif;max-width:28rem;margin:4rem auto;padding:0 1rem;color:#1d1d1f}
.card{border:1px solid #ccc;border-radius:12px;padding:1.5rem}.amt{font-size:2rem;font-weight:600;margin:.5rem 0}
.warn{background:#fff4d6;border-radius:8px;padding:.5rem .75rem;font-size:.9rem}button{font:inherit;padding:.6rem 1rem;border-radius:8px;border:1px solid #888;margin-right:.5rem;cursor:pointer}
button.ok{background:#1d6b3a;color:#fff;border-color:#1d6b3a}.done{font-weight:600}</style></head><body><div class="card">
<p class="warn">Test payment provider — no money moves. Development mode only.</p>
<p>` + html.EscapeString(p.Description) + `</p><p class="amt">` + billing.FormatMinor(p.AmountMinor) + ` ` + html.EscapeString(p.Currency) + `</p>` + save + state +
		`<form method="post"><button class="ok" name="decision" value="approve">Approve</button><button name="decision" value="decline">Decline</button></form></div></body></html>`)
}

func (s *panel) testCheckoutDecide(c fiber.Ctx) error {
	ret, ok := billing.TestCheckoutDecide(strings.Clone(c.Params("ref")), c.FormValue("decision") == "approve")
	if !ok {
		return fiber.ErrNotFound
	}
	return c.Redirect().Status(fiber.StatusSeeOther).To(ret)
}

// ---- administration ----

func (s *panel) adminBillingOverview(c fiber.Ctx) error {
	o, err := s.billing.Overview(c.Context(), currentUser(c))
	if err != nil {
		return err
	}
	plans := fiber.Map{}
	for id, p := range o.Plans {
		plans[id] = planJSON(p)
	}
	return c.JSON(fiber.Map{"subscriptions": mapList(o.Subscriptions, subJSON), "plans": plans, "workspaces": o.Workspaces,
		"payments": mapList(o.Payments, paymentJSON), "invoices": mapList(o.Invoices, invoiceJSON),
		"attention": mapList(o.Attention, paymentJSON)})
}

func (s *panel) adminListPlans(c fiber.Ctx) error {
	ps, err := s.billing.ListPlans(c.Context(), currentUser(c))
	if err != nil {
		return err
	}
	return c.JSON(mapList(ps, func(p service.PlanView) fiber.Map {
		m := planJSON(p.Plan)
		m["subscribers"] = p.Subscribers
		return m
	}))
}

type planDTO struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	PriceMinor  int64    `json:"price_minor"`
	Currency    string   `json:"currency"`
	Interval    string   `json:"interval"`
	TrialDays   int64    `json:"trial_days"`
	Limits      quotaDTO `json:"limits"`
	Public      bool     `json:"public"`
	Archived    bool     `json:"archived"`
	SortOrder   int64    `json:"sort_order"`
}

func (d planDTO) input() service.PlanInput {
	l := d.Limits
	return service.PlanInput{Name: d.Name, Description: d.Description, PriceMinor: d.PriceMinor, Currency: d.Currency,
		Interval: d.Interval, TrialDays: d.TrialDays, Public: d.Public, Archived: d.Archived, SortOrder: d.SortOrder,
		Limits: service.QuotaInput{MaxApps: l.MaxApps, MaxBots: l.MaxBots, MaxGames: l.MaxGames, MaxWebApps: l.MaxWebApps,
			MaxSites: l.MaxSites, MemoryBytes: l.MemoryBytes, NanoCPUs: l.NanoCPUs}}
}

func (s *panel) adminCreatePlan(c fiber.Ctx) error {
	var in planDTO
	if err := decode(c, &in); err != nil {
		return err
	}
	p, err := s.billing.CreatePlan(c.Context(), currentUser(c), in.input())
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, p.Name)
	return c.Status(fiber.StatusCreated).JSON(planJSON(p))
}

func (s *panel) adminUpdatePlan(c fiber.Ctx) error {
	var in planDTO
	if err := decode(c, &in); err != nil {
		return err
	}
	p, err := s.billing.UpdatePlan(c.Context(), currentUser(c), strings.Clone(c.Params("id")), in.input())
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, p.Name)
	return c.JSON(planJSON(p))
}

func (s *panel) adminDeletePlan(c fiber.Ctx) error {
	if err := s.billing.DeletePlan(c.Context(), currentUser(c), strings.Clone(c.Params("id"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) adminListProviders(c fiber.Ctx) error {
	ps, err := s.billing.ProviderCatalog(c.Context(), currentUser(c))
	if err != nil {
		return err
	}
	if ps == nil {
		ps = []service.ProviderView{}
	}
	return c.JSON(ps)
}

func (s *panel) adminConfigureProvider(c fiber.Ctx) error {
	var in service.ProviderInput
	if err := decode(c, &in); err != nil {
		return err
	}
	v, err := s.billing.ConfigureProvider(c.Context(), currentUser(c), strings.Clone(c.Params("id")), in)
	if err != nil {
		return err
	}
	// The audit names the settings changed, never a value.
	var keys []string
	for k := range in.Settings {
		keys = append(keys, k)
	}
	for k := range in.Secrets {
		keys = append(keys, k)
	}
	c.Locals(keyAuditTarget, fmt.Sprintf("%s enabled=%t %s", v.ID, v.Enabled, strings.Join(keys, ",")))
	return c.JSON(v)
}

func (s *panel) adminCheckProvider(c fiber.Ctx) error {
	v, err := s.billing.CheckProvider(c.Context(), currentUser(c), strings.Clone(c.Params("id")))
	if err != nil {
		return err
	}
	return c.JSON(v)
}

func (s *panel) adminRemoveProvider(c fiber.Ctx) error {
	if err := s.billing.RemoveProvider(c.Context(), currentUser(c), strings.Clone(c.Params("id"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) adminBillingSettings(c fiber.Ctx) error {
	st, err := s.billing.Settings(c.Context())
	if err != nil {
		return err
	}
	return c.JSON(st)
}

func (s *panel) adminPutBillingSettings(c fiber.Ctx) error {
	var in service.BillingSettings
	if err := decode(c, &in); err != nil {
		return err
	}
	st, err := s.billing.UpdateSettings(c.Context(), currentUser(c), in)
	if err != nil {
		return err
	}
	return c.JSON(st)
}

func (s *panel) adminAssignPlan(c fiber.Ctx) error {
	var in service.AssignInput
	if err := decode(c, &in); err != nil {
		return err
	}
	wid := strings.Clone(c.Params("wid"))
	sub, err := s.billing.AssignPlan(c.Context(), currentUser(c), wid, in)
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, wid+" plan="+in.PlanID)
	return c.JSON(subJSON(sub))
}

func (s *panel) adminCancelSubscription(c fiber.Ctx) error {
	if err := s.billing.AdminCancel(c.Context(), currentUser(c), strings.Clone(c.Params("wid"))); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (s *panel) adminMarkPaid(c fiber.Ctx) error {
	var in struct {
		Reference string `json:"reference"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	inv, err := s.billing.MarkPaid(c.Context(), currentUser(c), strings.Clone(c.Params("inv")), in.Reference)
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, inv.Number)
	return c.JSON(invoiceJSON(inv))
}

func (s *panel) adminVoidInvoice(c fiber.Ctx) error {
	inv, err := s.billing.VoidInvoice(c.Context(), currentUser(c), strings.Clone(c.Params("inv")))
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, inv.Number)
	return c.JSON(invoiceJSON(inv))
}

func (s *panel) adminRefund(c fiber.Ctx) error {
	var in struct {
		AmountMinor int64 `json:"amount_minor"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	p, err := s.billing.Refund(c.Context(), currentUser(c), strings.Clone(c.Params("pid")), in.AmountMinor)
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, fmt.Sprintf("%s %s %s", p.ID, billing.FormatMinor(in.AmountMinor), p.Currency))
	return c.JSON(paymentJSON(p))
}

func (s *panel) adminResolvePayment(c fiber.Ctx) error {
	var in struct {
		Succeeded bool `json:"succeeded"`
	}
	if err := decode(c, &in); err != nil {
		return err
	}
	p, err := s.billing.ResolvePayment(c.Context(), currentUser(c), strings.Clone(c.Params("pid")), in.Succeeded)
	if err != nil {
		return err
	}
	c.Locals(keyAuditTarget, fmt.Sprintf("%s succeeded=%t", p.ID, in.Succeeded))
	return c.JSON(paymentJSON(p))
}
