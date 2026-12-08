-- Billing (1.24.0): plans, payment providers (TBC, Bank of Georgia, bank
-- transfer), subscriptions, saved payment methods, invoices and payments.
-- Additive: no existing table changes. Amounts are integers in the
-- currency's minor unit (tetri, cents); nothing stores a card number.

-- A plan is a price and a set of workspace limits. A NULL limit falls back
-- to the panel's default allowance, like workspace_quotas.
CREATE TABLE billing_plans (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 64),
    description   TEXT NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    price_minor   INTEGER NOT NULL CHECK (price_minor >= 0 AND price_minor <= 100000000000),
    currency      TEXT NOT NULL CHECK (currency IN ('GEL', 'USD', 'EUR')),
    interval      TEXT NOT NULL CHECK (interval IN ('month', 'year')),
    trial_days    INTEGER NOT NULL DEFAULT 0 CHECK (trial_days BETWEEN 0 AND 365),
    max_apps      INTEGER CHECK (max_apps >= 0),
    max_bots      INTEGER CHECK (max_bots >= 0),
    max_games     INTEGER CHECK (max_games >= 0),
    max_web_apps  INTEGER CHECK (max_web_apps >= 0),
    max_sites     INTEGER CHECK (max_sites >= 0),
    memory_bytes  INTEGER CHECK (memory_bytes >= 0),
    nano_cpus     INTEGER CHECK (nano_cpus >= 0),
    public        INTEGER NOT NULL DEFAULT 1 CHECK (public IN (0, 1)),
    archived      INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0, 1)),
    sort_order    INTEGER NOT NULL DEFAULT 0,
    created_at_ms INTEGER NOT NULL,
    updated_at_ms INTEGER NOT NULL
);

-- A configured payment provider. Non-secret settings are JSON; secrets
-- (client secrets, API keys) are one sealed JSON object.
CREATE TABLE billing_providers (
    id            TEXT PRIMARY KEY CHECK (length(id) BETWEEN 1 AND 32),
    enabled       INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
    settings_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(settings_json) AND length(settings_json) <= 65536),
    secret_cipher BLOB,
    secret_nonce  BLOB,
    secret_key_id TEXT,
    last_check_ms INTEGER NOT NULL DEFAULT 0,
    last_error    TEXT NOT NULL DEFAULT '',
    updated_by    TEXT,
    created_at_ms INTEGER NOT NULL,
    updated_at_ms INTEGER NOT NULL
);

-- Who a workspace's invoices are made out to.
CREATE TABLE billing_profiles (
    workspace_id  TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
    name          TEXT NOT NULL DEFAULT '' CHECK (length(name) <= 200),
    email         TEXT NOT NULL DEFAULT '' CHECK (length(email) <= 254),
    tax_id        TEXT NOT NULL DEFAULT '' CHECK (length(tax_id) <= 64),
    address       TEXT NOT NULL DEFAULT '' CHECK (length(address) <= 500),
    country       TEXT NOT NULL DEFAULT '' CHECK (length(country) <= 2),
    updated_at_ms INTEGER NOT NULL
);

-- A card saved at a provider. The provider's token (TBC recId, Bank of
-- Georgia parent order id) is sealed. bound_amount_minor is set when the
-- provider charges only the amount the card was saved with (Bank of
-- Georgia automatic payments).
CREATE TABLE billing_payment_methods (
    id                 TEXT PRIMARY KEY,
    workspace_id       TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    provider_id        TEXT NOT NULL,
    token_cipher       BLOB NOT NULL,
    token_nonce        BLOB NOT NULL,
    token_key_id       TEXT NOT NULL,
    card_mask          TEXT NOT NULL DEFAULT '' CHECK (length(card_mask) <= 64),
    card_expiry        TEXT NOT NULL DEFAULT '' CHECK (length(card_expiry) <= 16),
    bound_amount_minor INTEGER,
    bound_currency     TEXT NOT NULL DEFAULT '',
    created_by         TEXT,
    created_at_ms      INTEGER NOT NULL,
    deleted_at_ms      INTEGER
);
CREATE INDEX billing_payment_methods_ws ON billing_payment_methods(workspace_id) WHERE deleted_at_ms IS NULL;

CREATE TABLE billing_subscriptions (
    id                      TEXT PRIMARY KEY,
    workspace_id            TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    plan_id                 TEXT NOT NULL REFERENCES billing_plans(id),
    status                  TEXT NOT NULL CHECK (status IN ('trialing', 'active', 'past_due', 'suspended', 'canceled')),
    provider_id             TEXT NOT NULL DEFAULT '',
    payment_method_id       TEXT,
    current_period_start_ms INTEGER NOT NULL,
    current_period_end_ms   INTEGER NOT NULL,
    cancel_at_period_end    INTEGER NOT NULL DEFAULT 0 CHECK (cancel_at_period_end IN (0, 1)),
    pending_plan_id         TEXT REFERENCES billing_plans(id),
    retry_count             INTEGER NOT NULL DEFAULT 0,
    next_retry_ms           INTEGER,
    canceled_at_ms          INTEGER,
    created_by              TEXT,
    created_at_ms           INTEGER NOT NULL,
    updated_at_ms           INTEGER NOT NULL
);
-- At most one live subscription per workspace.
CREATE UNIQUE INDEX billing_subscriptions_live ON billing_subscriptions(workspace_id) WHERE status <> 'canceled';
CREATE INDEX billing_subscriptions_due ON billing_subscriptions(current_period_end_ms) WHERE status <> 'canceled';

-- Invoices keep a copy of the workspace, plan, buyer and seller as they
-- were, and are kept when the workspace is deleted.
CREATE TABLE billing_invoices (
    id              TEXT PRIMARY KEY,
    number          TEXT NOT NULL UNIQUE,
    workspace_id    TEXT NOT NULL,
    workspace_name  TEXT NOT NULL DEFAULT '',
    subscription_id TEXT,
    plan_id         TEXT,
    description     TEXT NOT NULL DEFAULT '',
    amount_minor    INTEGER NOT NULL CHECK (amount_minor >= 0),
    currency        TEXT NOT NULL,
    period_start_ms INTEGER NOT NULL DEFAULT 0,
    period_end_ms   INTEGER NOT NULL DEFAULT 0,
    status          TEXT NOT NULL CHECK (status IN ('open', 'paid', 'void')),
    refunded_minor  INTEGER NOT NULL DEFAULT 0 CHECK (refunded_minor >= 0),
    buyer_json      TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(buyer_json)),
    seller_json     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(seller_json)),
    due_at_ms       INTEGER NOT NULL DEFAULT 0,
    paid_at_ms      INTEGER,
    created_at_ms   INTEGER NOT NULL,
    updated_at_ms   INTEGER NOT NULL
);
CREATE INDEX billing_invoices_ws ON billing_invoices(workspace_id, created_at_ms);
-- One invoice per subscription period: a renewal that runs twice reuses it.
CREATE UNIQUE INDEX billing_invoices_period ON billing_invoices(subscription_id, period_start_ms)
    WHERE subscription_id IS NOT NULL AND status <> 'void';

-- One attempt to take money. provider_ref is the provider's id (TBC payId,
-- Bank of Georgia order id).
CREATE TABLE billing_payments (
    id             TEXT PRIMARY KEY,
    invoice_id     TEXT,
    workspace_id   TEXT NOT NULL,
    provider_id    TEXT NOT NULL,
    provider_ref   TEXT,
    purpose        TEXT NOT NULL CHECK (purpose IN ('subscribe', 'renew', 'invoice', 'card', 'manual')),
    plan_id        TEXT,
    amount_minor   INTEGER NOT NULL CHECK (amount_minor >= 0),
    currency       TEXT NOT NULL,
    status         TEXT NOT NULL CHECK (status IN ('created', 'pending', 'succeeded', 'failed', 'expired', 'canceled', 'unknown')),
    refunded_minor INTEGER NOT NULL DEFAULT 0 CHECK (refunded_minor >= 0),
    save_method    INTEGER NOT NULL DEFAULT 0 CHECK (save_method IN (0, 1)),
    method_id      TEXT,
    failure        TEXT NOT NULL DEFAULT '' CHECK (length(failure) <= 500),
    checkout_url   TEXT NOT NULL DEFAULT '',
    created_by     TEXT,
    created_at_ms  INTEGER NOT NULL,
    updated_at_ms  INTEGER NOT NULL,
    completed_at_ms INTEGER
);
CREATE UNIQUE INDEX billing_payments_ref ON billing_payments(provider_id, provider_ref) WHERE provider_ref IS NOT NULL;
CREATE INDEX billing_payments_ws ON billing_payments(workspace_id, created_at_ms);
CREATE INDEX billing_payments_open ON billing_payments(status) WHERE status IN ('created', 'pending');

-- Sequences (invoice numbers per year).
CREATE TABLE billing_counters (
    name  TEXT PRIMARY KEY,
    value INTEGER NOT NULL
);
