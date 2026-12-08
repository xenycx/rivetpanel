package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/xenycx/rivetpanel/internal/domain"
)

// ---- plans ----

const planCols = `id, name, description, price_minor, currency, interval, trial_days, max_apps, max_bots, max_games,
	max_web_apps, max_sites, memory_bytes, nano_cpus, public, archived, sort_order, created_at_ms, updated_at_ms`

func scanPlan(r scanner) (domain.Plan, error) {
	var p domain.Plan
	l := &p.Limits
	err := r.Scan(&p.ID, &p.Name, &p.Description, &p.PriceMinor, &p.Currency, &p.Interval, &p.TrialDays, &l.MaxApps, &l.MaxBots,
		&l.MaxGames, &l.MaxWebApps, &l.MaxSites, &l.MemoryBytes, &l.NanoCPUs, &p.Public, &p.Archived, &p.SortOrder,
		&p.CreatedAtMS, &p.UpdatedAtMS)
	return p, err
}

// ListPlans returns every plan in display order.
func (db *DB) ListPlans(ctx context.Context) ([]domain.Plan, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+planCols+` FROM billing_plans ORDER BY archived, sort_order, price_minor, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetPlan returns one plan.
func (db *DB) GetPlan(ctx context.Context, id string) (domain.Plan, error) {
	p, err := scanPlan(db.QueryRowContext(ctx, `SELECT `+planCols+` FROM billing_plans WHERE id = ?`, id))
	return p, mapErr(err)
}

// PutPlan creates or replaces a plan.
func (db *DB) PutPlan(ctx context.Context, p domain.Plan) error {
	l := p.Limits
	_, err := db.ExecContext(ctx, `INSERT INTO billing_plans (`+planCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, description = excluded.description, price_minor = excluded.price_minor,
			currency = excluded.currency, interval = excluded.interval, trial_days = excluded.trial_days, max_apps = excluded.max_apps,
			max_bots = excluded.max_bots, max_games = excluded.max_games, max_web_apps = excluded.max_web_apps,
			max_sites = excluded.max_sites, memory_bytes = excluded.memory_bytes, nano_cpus = excluded.nano_cpus,
			public = excluded.public, archived = excluded.archived, sort_order = excluded.sort_order, updated_at_ms = excluded.updated_at_ms`,
		p.ID, p.Name, p.Description, p.PriceMinor, p.Currency, p.Interval, p.TrialDays, l.MaxApps, l.MaxBots, l.MaxGames,
		l.MaxWebApps, l.MaxSites, l.MemoryBytes, l.NanoCPUs, p.Public, p.Archived, p.SortOrder, p.CreatedAtMS, p.UpdatedAtMS)
	return mapErr(err)
}

// DeletePlan removes a plan no subscription has ever used.
func (db *DB) DeletePlan(ctx context.Context, id string) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM billing_subscriptions WHERE plan_id = ? OR pending_plan_id = ?`, id, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return domain.Invalid("subscriptions use this plan; archive it instead")
	}
	res, err := db.ExecContext(ctx, `DELETE FROM billing_plans WHERE id = ?`, id)
	if err != nil {
		return mapErr(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// PlanSubscriberCounts counts live subscriptions per plan.
func (db *DB) PlanSubscriberCounts(ctx context.Context) (map[string]int, error) {
	rows, err := db.QueryContext(ctx, `SELECT plan_id, count(*) FROM billing_subscriptions WHERE status <> 'canceled' GROUP BY plan_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// ---- providers ----

const providerCols = `id, enabled, settings_json, secret_cipher, secret_nonce, secret_key_id, last_check_ms, last_error, updated_by, created_at_ms, updated_at_ms`

func scanProvider(r scanner) (domain.BillingProviderConfig, error) {
	var p domain.BillingProviderConfig
	var kid, by sql.NullString
	err := r.Scan(&p.ID, &p.Enabled, &p.SettingsJSON, &p.SecretCipher, &p.SecretNonce, &kid, &p.LastCheckMS, &p.LastError, &by,
		&p.CreatedAtMS, &p.UpdatedAtMS)
	p.SecretKeyID, p.UpdatedBy = kid.String, by.String
	return p, err
}

// ListBillingProviders returns every configured provider.
func (db *DB) ListBillingProviders(ctx context.Context) ([]domain.BillingProviderConfig, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+providerCols+` FROM billing_providers ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.BillingProviderConfig
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetBillingProvider returns one provider's configuration.
func (db *DB) GetBillingProvider(ctx context.Context, id string) (domain.BillingProviderConfig, error) {
	p, err := scanProvider(db.QueryRowContext(ctx, `SELECT `+providerCols+` FROM billing_providers WHERE id = ?`, id))
	return p, mapErr(err)
}

// PutBillingProvider stores a provider's configuration.
func (db *DB) PutBillingProvider(ctx context.Context, p domain.BillingProviderConfig) error {
	_, err := db.ExecContext(ctx, `INSERT INTO billing_providers (`+providerCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled, settings_json = excluded.settings_json,
			secret_cipher = excluded.secret_cipher, secret_nonce = excluded.secret_nonce, secret_key_id = excluded.secret_key_id,
			last_check_ms = excluded.last_check_ms, last_error = excluded.last_error, updated_by = excluded.updated_by,
			updated_at_ms = excluded.updated_at_ms`,
		p.ID, p.Enabled, p.SettingsJSON, p.SecretCipher, p.SecretNonce, nullStr(p.SecretKeyID), p.LastCheckMS, p.LastError,
		nullStr(p.UpdatedBy), p.CreatedAtMS, p.UpdatedAtMS)
	return mapErr(err)
}

// DeleteBillingProvider forgets a provider's configuration.
func (db *DB) DeleteBillingProvider(ctx context.Context, id string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM billing_providers WHERE id = ?`, id)
	return err
}

// ---- profiles ----

// GetBillingProfile returns a workspace's billing details (empty when unset).
func (db *DB) GetBillingProfile(ctx context.Context, workspaceID string) (domain.BillingProfile, error) {
	p := domain.BillingProfile{WorkspaceID: workspaceID}
	err := db.QueryRowContext(ctx, `SELECT name, email, tax_id, address, country, updated_at_ms FROM billing_profiles WHERE workspace_id = ?`,
		workspaceID).Scan(&p.Name, &p.Email, &p.TaxID, &p.Address, &p.Country, &p.UpdatedAtMS)
	if err == sql.ErrNoRows {
		return p, nil
	}
	return p, err
}

// PutBillingProfile stores a workspace's billing details.
func (db *DB) PutBillingProfile(ctx context.Context, p domain.BillingProfile) error {
	_, err := db.ExecContext(ctx, `INSERT INTO billing_profiles (workspace_id, name, email, tax_id, address, country, updated_at_ms)
		VALUES (?,?,?,?,?,?,?) ON CONFLICT(workspace_id) DO UPDATE SET name = excluded.name, email = excluded.email,
		tax_id = excluded.tax_id, address = excluded.address, country = excluded.country, updated_at_ms = excluded.updated_at_ms`,
		p.WorkspaceID, p.Name, p.Email, p.TaxID, p.Address, p.Country, p.UpdatedAtMS)
	return mapErr(err)
}

// ---- payment methods ----

const methodCols = `id, workspace_id, provider_id, token_cipher, token_nonce, token_key_id, card_mask, card_expiry,
	bound_amount_minor, bound_currency, created_by, created_at_ms, deleted_at_ms`

func scanMethod(r scanner) (domain.PaymentMethod, error) {
	var m domain.PaymentMethod
	var by sql.NullString
	var del sql.NullInt64
	err := r.Scan(&m.ID, &m.WorkspaceID, &m.ProviderID, &m.TokenCipher, &m.TokenNonce, &m.TokenKeyID, &m.CardMask, &m.CardExpiry,
		&m.BoundAmountMinor, &m.BoundCurrency, &by, &m.CreatedAtMS, &del)
	m.CreatedBy, m.DeletedAtMS = by.String, del.Int64
	return m, err
}

// ListPaymentMethods returns a workspace's saved cards, newest first.
func (db *DB) ListPaymentMethods(ctx context.Context, workspaceID string) ([]domain.PaymentMethod, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+methodCols+` FROM billing_payment_methods
		WHERE workspace_id = ? AND deleted_at_ms IS NULL ORDER BY created_at_ms DESC`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PaymentMethod
	for rows.Next() {
		m, err := scanMethod(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetPaymentMethod returns a saved card (deleted ones included).
func (db *DB) GetPaymentMethod(ctx context.Context, id string) (domain.PaymentMethod, error) {
	m, err := scanMethod(db.QueryRowContext(ctx, `SELECT `+methodCols+` FROM billing_payment_methods WHERE id = ?`, id))
	return m, mapErr(err)
}

// CreatePaymentMethod stores a saved card (its token already sealed).
func (db *DB) CreatePaymentMethod(ctx context.Context, m domain.PaymentMethod) error {
	_, err := db.ExecContext(ctx, `INSERT INTO billing_payment_methods (`+methodCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,NULL)`,
		m.ID, m.WorkspaceID, m.ProviderID, m.TokenCipher, m.TokenNonce, m.TokenKeyID, m.CardMask, m.CardExpiry, m.BoundAmountMinor,
		m.BoundCurrency, nullStr(m.CreatedBy), m.CreatedAtMS)
	return mapErr(err)
}

// DeletePaymentMethod marks a saved card removed and detaches it from the
// workspace's subscription.
func (db *DB) DeletePaymentMethod(ctx context.Context, id string, nowMS int64) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE billing_payment_methods SET deleted_at_ms = ? WHERE id = ? AND deleted_at_ms IS NULL`, nowMS, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE billing_subscriptions SET payment_method_id = NULL, updated_at_ms = ? WHERE payment_method_id = ?`, nowMS, id)
		return err
	})
}

// ---- subscriptions ----

const subCols = `id, workspace_id, plan_id, status, provider_id, payment_method_id, current_period_start_ms, current_period_end_ms,
	cancel_at_period_end, pending_plan_id, retry_count, next_retry_ms, canceled_at_ms, created_by, created_at_ms, updated_at_ms`

func scanSub(r scanner) (domain.Subscription, error) {
	var s domain.Subscription
	var pm, pending, by sql.NullString
	var retry, canceled sql.NullInt64
	err := r.Scan(&s.ID, &s.WorkspaceID, &s.PlanID, &s.Status, &s.ProviderID, &pm, &s.CurrentPeriodStartMS, &s.CurrentPeriodEndMS,
		&s.CancelAtPeriodEnd, &pending, &s.RetryCount, &retry, &canceled, &by, &s.CreatedAtMS, &s.UpdatedAtMS)
	s.PaymentMethodID, s.PendingPlanID, s.CreatedBy = pm.String, pending.String, by.String
	s.NextRetryMS, s.CanceledAtMS = retry.Int64, canceled.Int64
	return s, err
}

func (db *DB) subs(ctx context.Context, where string, args ...any) ([]domain.Subscription, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+subCols+` FROM billing_subscriptions `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Subscription
	for rows.Next() {
		s, err := scanSub(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// LiveSubscription returns a workspace's subscription that is not canceled.
func (db *DB) LiveSubscription(ctx context.Context, workspaceID string) (domain.Subscription, error) {
	s, err := scanSub(db.QueryRowContext(ctx, `SELECT `+subCols+` FROM billing_subscriptions WHERE workspace_id = ? AND status <> 'canceled'`, workspaceID))
	return s, mapErr(err)
}

// GetSubscription returns one subscription.
func (db *DB) GetSubscription(ctx context.Context, id string) (domain.Subscription, error) {
	s, err := scanSub(db.QueryRowContext(ctx, `SELECT `+subCols+` FROM billing_subscriptions WHERE id = ?`, id))
	return s, mapErr(err)
}

// ListSubscriptions returns live subscriptions and those canceled in the
// last 90 days, newest first.
func (db *DB) ListSubscriptions(ctx context.Context, sinceMS int64) ([]domain.Subscription, error) {
	return db.subs(ctx, `WHERE status <> 'canceled' OR canceled_at_ms >= ? ORDER BY created_at_ms DESC LIMIT 2000`, sinceMS)
}

// DueSubscriptions returns subscriptions whose period ended (trialing or
// active) or whose retry is due (past due). Suspended ones wait for payment.
func (db *DB) DueSubscriptions(ctx context.Context, nowMS int64) ([]domain.Subscription, error) {
	return db.subs(ctx, `WHERE (status IN ('trialing', 'active') AND current_period_end_ms <= ?)
		OR (status = 'past_due' AND next_retry_ms IS NOT NULL AND next_retry_ms <= ?)
		ORDER BY current_period_end_ms LIMIT 500`, nowMS, nowMS)
}

// PutSubscription creates or replaces a subscription.
func (db *DB) PutSubscription(ctx context.Context, s domain.Subscription) error {
	_, err := db.ExecContext(ctx, `INSERT INTO billing_subscriptions (`+subCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET plan_id = excluded.plan_id, status = excluded.status, provider_id = excluded.provider_id,
			payment_method_id = excluded.payment_method_id, current_period_start_ms = excluded.current_period_start_ms,
			current_period_end_ms = excluded.current_period_end_ms, cancel_at_period_end = excluded.cancel_at_period_end,
			pending_plan_id = excluded.pending_plan_id, retry_count = excluded.retry_count, next_retry_ms = excluded.next_retry_ms,
			canceled_at_ms = excluded.canceled_at_ms, updated_at_ms = excluded.updated_at_ms`,
		s.ID, s.WorkspaceID, s.PlanID, s.Status, s.ProviderID, nullStr(s.PaymentMethodID), s.CurrentPeriodStartMS, s.CurrentPeriodEndMS,
		s.CancelAtPeriodEnd, nullStr(s.PendingPlanID), s.RetryCount, nullInt(s.NextRetryMS), nullInt(s.CanceledAtMS), nullStr(s.CreatedBy),
		s.CreatedAtMS, s.UpdatedAtMS)
	return mapErr(err)
}

// WorkspacePlan returns the plan whose limits apply to a workspace and its
// subscription's state, or ErrNotFound when it has no live subscription.
func (db *DB) WorkspacePlan(ctx context.Context, workspaceID string) (domain.Plan, string, error) {
	var status string
	row := db.QueryRowContext(ctx, `SELECT s.status, `+prefixCols("p.", planCols)+` FROM billing_subscriptions s
		JOIN billing_plans p ON p.id = s.plan_id WHERE s.workspace_id = ? AND s.status <> 'canceled'`, workspaceID)
	var p domain.Plan
	l := &p.Limits
	err := row.Scan(&status, &p.ID, &p.Name, &p.Description, &p.PriceMinor, &p.Currency, &p.Interval, &p.TrialDays, &l.MaxApps, &l.MaxBots,
		&l.MaxGames, &l.MaxWebApps, &l.MaxSites, &l.MemoryBytes, &l.NanoCPUs, &p.Public, &p.Archived, &p.SortOrder,
		&p.CreatedAtMS, &p.UpdatedAtMS)
	return p, status, mapErr(err)
}

func prefixCols(prefix, cols string) string {
	parts := strings.Split(cols, ",")
	for i, c := range parts {
		parts[i] = prefix + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}

// ---- invoices ----

const invoiceCols = `id, number, workspace_id, workspace_name, subscription_id, plan_id, description, amount_minor, currency,
	period_start_ms, period_end_ms, status, refunded_minor, buyer_json, seller_json, due_at_ms, paid_at_ms, created_at_ms, updated_at_ms`

func scanInvoice(r scanner) (domain.Invoice, error) {
	var v domain.Invoice
	var sub, plan sql.NullString
	var paid sql.NullInt64
	err := r.Scan(&v.ID, &v.Number, &v.WorkspaceID, &v.WorkspaceName, &sub, &plan, &v.Description, &v.AmountMinor, &v.Currency,
		&v.PeriodStartMS, &v.PeriodEndMS, &v.Status, &v.RefundedMinor, &v.BuyerJSON, &v.SellerJSON, &v.DueAtMS, &paid,
		&v.CreatedAtMS, &v.UpdatedAtMS)
	v.SubscriptionID, v.PlanID, v.PaidAtMS = sub.String, plan.String, paid.Int64
	return v, err
}

// CreateInvoice numbers and stores an invoice: prefix-YEAR-000001, counted
// per prefix and year. An invoice for a subscription period that already
// has one returns ErrConflict.
func (db *DB) CreateInvoice(ctx context.Context, v *domain.Invoice, prefix string, year int) error {
	return db.tx(ctx, func(tx *sql.Tx) error {
		name := fmt.Sprintf("invoice:%s:%d", prefix, year)
		var n int64
		if err := tx.QueryRowContext(ctx, `INSERT INTO billing_counters (name, value) VALUES (?, 1)
			ON CONFLICT(name) DO UPDATE SET value = value + 1 RETURNING value`, name).Scan(&n); err != nil {
			return err
		}
		v.Number = fmt.Sprintf("%s-%d-%06d", prefix, year, n)
		_, err := tx.ExecContext(ctx, `INSERT INTO billing_invoices (`+invoiceCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			v.ID, v.Number, v.WorkspaceID, v.WorkspaceName, nullStr(v.SubscriptionID), nullStr(v.PlanID), v.Description, v.AmountMinor,
			v.Currency, v.PeriodStartMS, v.PeriodEndMS, v.Status, v.RefundedMinor, v.BuyerJSON, v.SellerJSON, v.DueAtMS,
			nullInt(v.PaidAtMS), v.CreatedAtMS, v.UpdatedAtMS)
		return err
	})
}

// GetInvoice returns one invoice.
func (db *DB) GetInvoice(ctx context.Context, id string) (domain.Invoice, error) {
	v, err := scanInvoice(db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM billing_invoices WHERE id = ?`, id))
	return v, mapErr(err)
}

// PeriodInvoice returns the invoice of one subscription period that is not void.
func (db *DB) PeriodInvoice(ctx context.Context, subscriptionID string, periodStartMS int64) (domain.Invoice, error) {
	v, err := scanInvoice(db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM billing_invoices
		WHERE subscription_id = ? AND period_start_ms = ? AND status <> 'void'`, subscriptionID, periodStartMS))
	return v, mapErr(err)
}

// ListInvoices returns a workspace's invoices ("" = every workspace), newest first.
func (db *DB) ListInvoices(ctx context.Context, workspaceID, status string, limit int) ([]domain.Invoice, error) {
	q := `SELECT ` + invoiceCols + ` FROM billing_invoices WHERE 1=1`
	var args []any
	if workspaceID != "" {
		q += ` AND workspace_id = ?`
		args = append(args, workspaceID)
	}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY created_at_ms DESC LIMIT ?`
	args = append(args, limit)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Invoice
	for rows.Next() {
		v, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// UpdateInvoice stores an invoice's state.
func (db *DB) UpdateInvoice(ctx context.Context, v domain.Invoice) error {
	_, err := db.ExecContext(ctx, `UPDATE billing_invoices SET status = ?, refunded_minor = ?, paid_at_ms = ?, updated_at_ms = ? WHERE id = ?`,
		v.Status, v.RefundedMinor, nullInt(v.PaidAtMS), v.UpdatedAtMS, v.ID)
	return mapErr(err)
}

// SetInvoicePeriod links a first invoice to the subscription it started.
func (db *DB) SetInvoicePeriod(ctx context.Context, id, subscriptionID string, start, end int64) error {
	_, err := db.ExecContext(ctx, `UPDATE billing_invoices SET subscription_id = ?, period_start_ms = ?, period_end_ms = ? WHERE id = ?`,
		nullStr(subscriptionID), start, end, id)
	return mapErr(err)
}

// ---- payments ----

const paymentCols = `id, invoice_id, workspace_id, provider_id, provider_ref, purpose, plan_id, amount_minor, currency, status,
	refunded_minor, save_method, method_id, failure, checkout_url, created_by, created_at_ms, updated_at_ms, completed_at_ms`

func scanPayment(r scanner) (domain.Payment, error) {
	var p domain.Payment
	var inv, ref, plan, method, by sql.NullString
	var done sql.NullInt64
	err := r.Scan(&p.ID, &inv, &p.WorkspaceID, &p.ProviderID, &ref, &p.Purpose, &plan, &p.AmountMinor, &p.Currency, &p.Status,
		&p.RefundedMinor, &p.SaveMethod, &method, &p.Failure, &p.CheckoutURL, &by, &p.CreatedAtMS, &p.UpdatedAtMS, &done)
	p.InvoiceID, p.ProviderRef, p.PlanID, p.MethodID, p.CreatedBy = inv.String, ref.String, plan.String, method.String, by.String
	p.CompletedAtMS = done.Int64
	return p, err
}

func (db *DB) payments(ctx context.Context, where string, args ...any) ([]domain.Payment, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+paymentCols+` FROM billing_payments `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Payment
	for rows.Next() {
		p, err := scanPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// PutPayment creates or replaces a payment.
func (db *DB) PutPayment(ctx context.Context, p domain.Payment) error {
	_, err := db.ExecContext(ctx, `INSERT INTO billing_payments (`+paymentCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET invoice_id = excluded.invoice_id, provider_ref = excluded.provider_ref, status = excluded.status,
			refunded_minor = excluded.refunded_minor, method_id = excluded.method_id, failure = excluded.failure,
			checkout_url = excluded.checkout_url, updated_at_ms = excluded.updated_at_ms, completed_at_ms = excluded.completed_at_ms`,
		p.ID, nullStr(p.InvoiceID), p.WorkspaceID, p.ProviderID, nullStr(p.ProviderRef), p.Purpose, nullStr(p.PlanID), p.AmountMinor,
		p.Currency, p.Status, p.RefundedMinor, p.SaveMethod, nullStr(p.MethodID), p.Failure, p.CheckoutURL, nullStr(p.CreatedBy),
		p.CreatedAtMS, p.UpdatedAtMS, nullInt(p.CompletedAtMS))
	return mapErr(err)
}

// GetPayment returns one payment.
func (db *DB) GetPayment(ctx context.Context, id string) (domain.Payment, error) {
	p, err := scanPayment(db.QueryRowContext(ctx, `SELECT `+paymentCols+` FROM billing_payments WHERE id = ?`, id))
	return p, mapErr(err)
}

// PaymentByRef finds a payment by its provider reference.
func (db *DB) PaymentByRef(ctx context.Context, providerID, ref string) (domain.Payment, error) {
	p, err := scanPayment(db.QueryRowContext(ctx, `SELECT `+paymentCols+` FROM billing_payments WHERE provider_id = ? AND provider_ref = ?`, providerID, ref))
	return p, mapErr(err)
}

// ListPayments returns a workspace's payments ("" = every workspace), newest first.
func (db *DB) ListPayments(ctx context.Context, workspaceID string, limit int) ([]domain.Payment, error) {
	if workspaceID == "" {
		return db.payments(ctx, `ORDER BY created_at_ms DESC LIMIT ?`, limit)
	}
	return db.payments(ctx, `WHERE workspace_id = ? ORDER BY created_at_ms DESC LIMIT ?`, workspaceID, limit)
}

// InvoicePayments returns an invoice's payments, newest first.
func (db *DB) InvoicePayments(ctx context.Context, invoiceID string) ([]domain.Payment, error) {
	return db.payments(ctx, `WHERE invoice_id = ? ORDER BY created_at_ms DESC`, invoiceID)
}

// OpenPayments returns payments still waiting on a provider that were last
// updated before beforeMS.
func (db *DB) OpenPayments(ctx context.Context, beforeMS int64) ([]domain.Payment, error) {
	return db.payments(ctx, `WHERE status IN ('created', 'pending') AND updated_at_ms <= ? ORDER BY created_at_ms LIMIT 200`, beforeMS)
}
