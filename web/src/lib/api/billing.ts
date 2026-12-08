// Billing: plans, subscriptions, invoices and payments (module "billing").
// Amounts are integers in the currency's minor unit (tetri, cents).
import type { WorkspaceQuota } from './types';

export type Currency = 'GEL' | 'USD' | 'EUR';
export type Interval = 'month' | 'year';

export type Plan = {
	id: string;
	name: string;
	description: string;
	price_minor: number;
	currency: Currency;
	interval: Interval;
	trial_days: number;
	limits: WorkspaceQuota;
	public: boolean;
	archived: boolean;
	sort_order: number;
	subscribers?: number;
};

export type SubStatus = 'trialing' | 'active' | 'past_due' | 'suspended' | 'canceled';

export type Subscription = {
	id: string;
	workspace_id: string;
	plan_id: string;
	status: SubStatus;
	provider_id: string;
	payment_method_id: string;
	current_period_start_ms: number;
	current_period_end_ms: number;
	cancel_at_period_end: boolean;
	pending_plan_id: string;
	retry_count: number;
	next_retry_ms: number;
	canceled_at_ms: number;
	created_at_ms: number;
};

export type Party = { workspace?: string; name?: string; email?: string; tax_id?: string; address?: string; country?: string; note?: string };

export type Invoice = {
	id: string;
	number: string;
	workspace_id: string;
	workspace_name: string;
	subscription_id: string;
	plan_id: string;
	description: string;
	amount_minor: number;
	currency: Currency;
	period_start_ms: number;
	period_end_ms: number;
	status: 'open' | 'paid' | 'void';
	refunded_minor: number;
	buyer: Party | null;
	seller: Party | null;
	due_at_ms: number;
	paid_at_ms: number;
	created_at_ms: number;
};

export type PaymentStatus = 'created' | 'pending' | 'succeeded' | 'failed' | 'expired' | 'canceled' | 'unknown';

export type Payment = {
	id: string;
	invoice_id: string;
	workspace_id: string;
	provider_id: string;
	provider_ref: string;
	purpose: 'subscribe' | 'renew' | 'invoice' | 'card' | 'manual';
	plan_id: string;
	amount_minor: number;
	currency: Currency;
	status: PaymentStatus;
	refunded_minor: number;
	method_id: string;
	failure: string;
	created_at_ms: number;
	completed_at_ms: number;
	check_error?: string;
};

export type Features = { checkout: boolean; saved_cards: boolean; fixed_amount: boolean; zero_amount_card: boolean; refunds: boolean; partial_refunds: boolean; callbacks: boolean };

export type OfferedProvider = { id: string; name: string; features: Features };

export type Method = { id: string; provider_id: string; card_mask: string; card_expiry: string; bound_amount_minor: number | null; bound_currency?: string; created_at_ms: number };

export type WorkspaceBilling = {
	workspace: { id: string; name: string; personal: boolean };
	role: string;
	can_manage: boolean;
	subscription?: Subscription;
	plan?: Plan;
	pending_plan?: Plan;
	plans: Plan[];
	providers: OfferedProvider[];
	methods: Method[];
	invoices: Invoice[];
	payments: Payment[];
	profile: { name: string; email: string; tax_id: string; address: string; country: string };
	instructions: string;
};

export type Field = { key: string; label: string; type: 'string' | 'secret' | 'boolean' | 'enum' | 'text' | 'number'; description?: string; placeholder?: string; required?: boolean; options?: string[]; default?: string };

export type ProviderView = {
	id: string;
	name: string;
	publisher: string;
	version: string;
	description: string;
	docs: string;
	hosts: string[] | null;
	fields: Field[];
	features: Features;
	dev_only?: boolean;
	installed: boolean;
	enabled: boolean;
	settings: Record<string, string>;
	secrets_set: Record<string, boolean>;
	callback_url?: string;
	last_check_ms?: number;
	last_error?: string;
	updated_at_ms?: number;
	in_use: number;
};

export type BillingSettings = { invoice_prefix: string; seller_name: string; seller_tax_id: string; seller_address: string; seller_email: string; invoice_note: string; retry_days: number[] };

export type CheckoutResult = { redirect_url?: string; payment?: Payment; invoice?: Invoice; subscription?: Subscription };

/** "15.00 GEL" */
export function money(minor: number, currency: string): string {
	const sign = minor < 0 ? '-' : '';
	const v = Math.abs(minor);
	return `${sign}${Math.floor(v / 100).toLocaleString('en-US')}.${String(v % 100).padStart(2, '0')} ${currency}`;
}

/** Reads "15", "15.5" or "15.50" as minor units; null when it is not an amount. */
export function parseMoney(s: string): number | null {
	const m = s.trim().replace(',', '.').match(/^(\d{1,12})(?:\.(\d{1,2}))?$/);
	if (!m) return null;
	return Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'));
}

export function minorToInput(minor: number): string {
	return (minor / 100).toFixed(2);
}

export const intervalText: Record<Interval, string> = { month: 'month', year: 'year' };

export const subStatusText: Record<SubStatus, string> = {
	trialing: 'Trial',
	active: 'Active',
	past_due: 'Payment due',
	suspended: 'Suspended',
	canceled: 'Ended'
};

export const subTone: Record<SubStatus, string | undefined> = { trialing: 'action', active: 'run', past_due: 'warn', suspended: 'fail', canceled: undefined };

export const payStatusText: Record<PaymentStatus, string> = {
	created: 'Starting',
	pending: 'Waiting',
	succeeded: 'Paid',
	failed: 'Failed',
	expired: 'Expired',
	canceled: 'Canceled',
	unknown: 'Needs checking'
};

export const payTone: Record<PaymentStatus, string | undefined> = { created: undefined, pending: 'warn', succeeded: 'run', failed: 'fail', expired: undefined, canceled: undefined, unknown: 'warn' };

export const purposeText: Record<Payment['purpose'], string> = { subscribe: 'First payment', renew: 'Renewal', invoice: 'Invoice', card: 'Card saved', manual: 'Bank transfer' };

export const invoiceTone: Record<Invoice['status'], string | undefined> = { open: 'warn', paid: 'run', void: undefined };

export function fmtDate(ms: number): string {
	return ms ? new Date(ms).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' }) : '—';
}

/** "1,500.00 GEL / month" */
export function priceText(p: Pick<Plan, 'price_minor' | 'currency' | 'interval'>): string {
	return p.price_minor === 0 ? 'Free' : `${money(p.price_minor, p.currency)} / ${intervalText[p.interval]}`;
}
