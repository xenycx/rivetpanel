<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api/client';
	import type { Workspace } from '$lib/api/types';
	import { fmtDate, invoiceTone, money, parseMoney, minorToInput, payStatusText, payTone, purposeText, subStatusText, subTone, type Invoice, type Payment, type Plan, type Subscription } from '$lib/api/billing';
	import { confirmDialog, promptDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Icon from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import SettingsSection from '$lib/components/ui/SettingsSection.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';

	type Overview = { subscriptions: Subscription[]; plans: Record<string, Plan>; workspaces: Record<string, string>; payments: Payment[]; invoices: Invoice[]; attention: Payment[] };
	let data = $state<Overview | null>(null);
	let error = $state('');
	let workspaces = $state<Workspace[]>([]);
	let assign = $state({ workspace: '', plan: '', days: '' });
	const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'The request failed.');

	async function load() {
		try {
			data = await api<Overview>('GET', '/admin/billing');
			error = '';
		} catch (e) {
			error = msg(e);
		}
	}
	onMount(() => {
		load();
		api<{ workspaces: Workspace[] }>('GET', '/admin/workspaces')
			.then((r) => (workspaces = r.workspaces))
			.catch(() => {});
	});

	const wsName = (id: string) => data?.workspaces[id] || id.slice(0, 8);
	const planName = (id: string) => data?.plans[id]?.name ?? '—';
	const live = $derived((data?.subscriptions ?? []).filter((s) => s.status !== 'canceled'));
	const counts = $derived({
		active: live.filter((s) => s.status === 'active' || s.status === 'trialing').length,
		due: live.filter((s) => s.status === 'past_due').length,
		suspended: live.filter((s) => s.status === 'suspended').length
	});
	// Money received in the last 30 days, per currency, refunds taken off.
	const received = $derived.by(() => {
		const since = Date.now() - 30 * 86400000;
		const out: Record<string, number> = {};
		for (const p of data?.payments ?? []) if (p.status === 'succeeded' && p.completed_at_ms >= since) out[p.currency] = (out[p.currency] ?? 0) + p.amount_minor - p.refunded_minor;
		return Object.entries(out);
	});

	async function act(fn: () => Promise<unknown>, done: string) {
		try {
			await fn();
			toast(done, 'success');
			await load();
		} catch (e) {
			toast(msg(e), 'fail');
		}
	}
	async function markPaid(v: Invoice) {
		const ref = await promptDialog({ title: `Mark ${v.number} paid?`, body: `Record ${money(v.amount_minor, v.currency)} received outside the panel (a bank transfer). The plan starts or renews as if paid by card.`, label: 'Bank reference (optional)', placeholder: 'Transfer reference or note', confirmLabel: 'Mark paid' });
		if (ref === null) return;
		act(() => api('POST', `/admin/billing/invoices/${v.id}/mark-paid`, { reference: ref }), `${v.number} marked paid`);
	}
	async function voidInvoice(v: Invoice) {
		const ok = await confirmDialog({ title: `Void ${v.number}?`, body: 'Nobody can pay it afterwards. Voiding a renewal invoice does not end the subscription: cancel or change the subscription too, or the next renewal issues a new invoice.', confirmLabel: 'Void invoice', tone: 'danger' });
		if (ok) act(() => api('POST', `/admin/billing/invoices/${v.id}/void`), `${v.number} voided`);
	}
	async function refund(p: Payment) {
		const left = p.amount_minor - p.refunded_minor;
		const v = await promptDialog({
			title: 'Refund payment',
			body: p.purpose === 'manual' ? 'This was a bank transfer: the panel only records the refund. Send the money back yourself.' : `The refund is sent to the card through ${p.provider_id.toUpperCase()}. It cannot be undone from the panel.`,
			label: `Amount (${p.currency}, at most ${minorToInput(left)})`,
			value: minorToInput(left),
			confirmLabel: 'Refund',
			validate: (s) => {
				const n = parseMoney(s);
				return n === null || n <= 0 ? 'Enter an amount such as 10.50' : n > left ? `At most ${minorToInput(left)}` : null;
			}
		});
		if (v === null) return;
		act(() => api('POST', `/admin/billing/payments/${p.id}/refund`, { amount_minor: parseMoney(v) }), 'Refund sent');
	}
	async function resolve(p: Payment, succeeded: boolean) {
		const ok = await confirmDialog({
			title: succeeded ? 'Record the payment as paid?' : 'Record the payment as failed?',
			body: succeeded ? 'Only after you saw the money arrive in the bank’s dashboard. Its invoice is marked paid and the plan renews.' : 'Only after the bank’s dashboard shows no charge. A renewal then counts as declined and the retry schedule continues.',
			confirmLabel: succeeded ? 'It was paid' : 'It failed',
			tone: succeeded ? 'primary' : 'danger'
		});
		if (ok) act(() => api('POST', `/admin/billing/payments/${p.id}/resolve`, { succeeded }), 'Payment settled');
	}
	async function cancelSub(s: Subscription) {
		const ok = await confirmDialog({ title: `End the plan of ${wsName(s.workspace_id)} now?`, body: 'The subscription ends at once and its open invoices are voided. The workspace falls back to the default allowance; its apps keep running.', confirmLabel: 'End now', tone: 'danger' });
		if (ok) act(() => api('POST', `/admin/billing/workspaces/${s.workspace_id}/cancel`), 'Subscription ended');
	}
	async function assignPlan(e: SubmitEvent) {
		e.preventDefault();
		const days = assign.days ? Number(assign.days) : 0;
		await act(() => api('POST', `/admin/billing/workspaces/${assign.workspace}/assign`, { plan_id: assign.plan, period_days: days }), 'Plan assigned');
		assign = { workspace: '', plan: '', days: '' };
	}
</script>

<svelte:head><title>Billing · Administration</title></svelte:head>

{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
{#if !data && !error}
	<Skeleton rows={6} />
{:else if data}
	{#if data.attention.length}
		<Notice tone="warn" title="Payments that need checking" class="mb-6">
			The panel could not tell whether these reached the bank. Check each in the provider's dashboard, then record what happened; nothing is charged again until you do.
			<ul class="mt-3 divide-y divide-rule-soft">
				{#each data.attention as p (p.id)}
					<li class="flex flex-wrap items-center gap-3 py-2">
						<span class="min-w-0 flex-1">{wsName(p.workspace_id)} · {money(p.amount_minor, p.currency)} · {p.provider_id.toUpperCase()} {p.provider_ref ? `· ${p.provider_ref}` : ''}<span class="block text-small text-muted">{p.failure}</span></span>
						<button class="btn btn-sm" onclick={() => resolve(p, true)}>It was paid</button>
						<button class="btn btn-sm btn-quiet" onclick={() => resolve(p, false)}>It failed</button>
					</li>
				{/each}
			</ul>
		</Notice>
	{/if}

	<div class="mb-8 grid gap-3 sm:grid-cols-4">
		<div class="card p-4"><p class="text-small text-muted">Active and trials</p><p class="text-section">{counts.active}</p></div>
		<div class="card p-4"><p class="text-small text-muted">Payment due</p><p class="text-section">{counts.due}</p></div>
		<div class="card p-4"><p class="text-small text-muted">Suspended</p><p class="text-section">{counts.suspended}</p></div>
		<div class="card p-4">
			<p class="text-small text-muted">Received, 30 days</p>
			{#if received.length}{#each received as [cur, v] (cur)}<p class="font-semibold tabular-nums">{money(v, cur)}</p>{/each}{:else}<p class="text-section">—</p>{/if}
		</div>
	</div>

	<SettingsSection title="Subscriptions" description="Every workspace on a plan, and those that ended in the last 90 days.">
		{#if data.subscriptions.length === 0}
			<EmptyState compact level={3} title="No subscriptions yet">Workspace owners subscribe on their workspace's Billing page, or assign a plan below.</EmptyState>
		{:else}
			<div class="card overflow-x-auto">
				<table class="w-full text-left text-small">
					<thead class="text-muted"><tr><th class="px-4 py-2 font-medium">Workspace</th><th class="px-4 py-2 font-medium">Plan</th><th class="px-4 py-2 font-medium">Status</th><th class="px-4 py-2 font-medium">Period ends</th><th class="px-4 py-2 font-medium">Paid with</th><th></th></tr></thead>
					<tbody class="divide-y divide-rule-soft">
						{#each data.subscriptions as s (s.id)}
							<tr>
								<td class="px-4 py-2"><a class="link" href="/settings/workspaces/{s.workspace_id}/billing">{wsName(s.workspace_id)}</a></td>
								<td class="px-4 py-2">{planName(s.plan_id)}{#if s.pending_plan_id}<span class="block text-muted">then {planName(s.pending_plan_id)}</span>{/if}</td>
								<td class="px-4 py-2"><span class="pill" data-tone={subTone[s.status]}>{subStatusText[s.status]}</span>{#if s.cancel_at_period_end}<span class="block text-muted">ends at period end</span>{/if}</td>
								<td class="px-4 py-2 tabular-nums">{s.status === 'canceled' ? `ended ${fmtDate(s.canceled_at_ms)}` : fmtDate(s.current_period_end_ms)}{#if s.status === 'past_due' && s.next_retry_ms}<span class="block text-muted">retry {fmtDate(s.next_retry_ms)}</span>{/if}</td>
								<td class="px-4 py-2">{s.provider_id ? s.provider_id.toUpperCase() : '—'}{#if s.payment_method_id}<span class="block text-muted">card saved</span>{/if}</td>
								<td class="px-4 py-2 text-right">{#if s.status !== 'canceled'}<button class="btn btn-sm btn-quiet" onclick={() => cancelSub(s)}>End now</button>{/if}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
		<form class="card mt-4 grid gap-3 p-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_8rem_auto] sm:items-end" onsubmit={assignPlan}>
			<label class="block"><span class="label">Workspace</span>
				<select class="field" required bind:value={assign.workspace}><option value="" disabled>Choose…</option>{#each workspaces as w (w.id)}<option value={w.id}>{w.name}{w.owner_email ? ` · ${w.owner_email}` : ''}</option>{/each}</select>
			</label>
			<label class="block"><span class="label">Plan</span>
				<select class="field" required bind:value={assign.plan}><option value="" disabled>Choose…</option>{#each Object.values(data.plans).filter((p) => !p.archived) as p (p.id)}<option value={p.id}>{p.name}{p.public ? '' : ' (hidden)'}</option>{/each}</select>
			</label>
			<label class="block"><span class="label">First period (days)</span><input class="field" type="number" min="1" max="3660" placeholder="Plan's" bind:value={assign.days} /></label>
			<button class="btn" disabled={!assign.workspace || !assign.plan}><Icon name="check" size={14} />Assign plan</button>
			<p class="text-small text-muted sm:col-span-4">Puts the workspace on the plan now without a payment, replacing its current plan. Renewals invoice as usual; for a plan that is never charged, assign a free (hidden) plan.</p>
		</form>
	</SettingsSection>

	<SettingsSection title="Invoices" description="The latest 200. Open an invoice for its printable copy.">
		{#if data.invoices.length === 0}
			<p class="text-small text-muted">No invoices yet.</p>
		{:else}
			<div class="card overflow-x-auto">
				<table class="w-full text-left text-small">
					<thead class="text-muted"><tr><th class="px-4 py-2 font-medium">Number</th><th class="px-4 py-2 font-medium">Workspace</th><th class="px-4 py-2 font-medium">Amount</th><th class="px-4 py-2 font-medium">Status</th><th class="px-4 py-2 font-medium">Issued</th><th></th></tr></thead>
					<tbody class="divide-y divide-rule-soft">
						{#each data.invoices as v (v.id)}
							<tr>
								<td class="px-4 py-2"><a class="link font-mono" href="/billing/invoices/{v.id}">{v.number}</a></td>
								<td class="px-4 py-2">{v.workspace_name}</td>
								<td class="px-4 py-2 tabular-nums">{money(v.amount_minor, v.currency)}{#if v.refunded_minor}<span class="block text-muted">{money(v.refunded_minor, v.currency)} refunded</span>{/if}</td>
								<td class="px-4 py-2"><span class="pill" data-tone={invoiceTone[v.status]}>{v.status}</span></td>
								<td class="px-4 py-2 tabular-nums">{fmtDate(v.created_at_ms)}</td>
								<td class="px-4 py-2 text-right whitespace-nowrap">
									{#if v.status === 'open'}
										<button class="btn btn-sm" onclick={() => markPaid(v)}>Mark paid</button>
										<button class="btn btn-sm btn-quiet" onclick={() => voidInvoice(v)}>Void</button>
									{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</SettingsSection>

	<SettingsSection title="Payments" description="Every attempt to take money, newest first. A failed attempt leaves its invoice open.">
		{#if data.payments.length === 0}
			<p class="text-small text-muted">No payments yet.</p>
		{:else}
			<div class="card overflow-x-auto">
				<table class="w-full text-left text-small">
					<thead class="text-muted"><tr><th class="px-4 py-2 font-medium">When</th><th class="px-4 py-2 font-medium">Workspace</th><th class="px-4 py-2 font-medium">Kind</th><th class="px-4 py-2 font-medium">Amount</th><th class="px-4 py-2 font-medium">Status</th><th></th></tr></thead>
					<tbody class="divide-y divide-rule-soft">
						{#each data.payments as p (p.id)}
							<tr>
								<td class="px-4 py-2 tabular-nums">{fmtDate(p.created_at_ms)}</td>
								<td class="px-4 py-2">{wsName(p.workspace_id)}</td>
								<td class="px-4 py-2">{purposeText[p.purpose]}<span class="block text-muted">{p.provider_id.toUpperCase()}{p.provider_ref ? ` · ${p.provider_ref}` : ''}</span></td>
								<td class="px-4 py-2 tabular-nums">{money(p.amount_minor, p.currency)}{#if p.refunded_minor}<span class="block text-muted">{money(p.refunded_minor, p.currency)} refunded</span>{/if}</td>
								<td class="px-4 py-2"><span class="pill" data-tone={payTone[p.status]}>{payStatusText[p.status]}</span>{#if p.failure && p.status !== 'succeeded'}<span class="block max-w-64 text-muted">{p.failure}</span>{/if}</td>
								<td class="px-4 py-2 text-right">{#if p.status === 'succeeded' && p.amount_minor > p.refunded_minor}<button class="btn btn-sm btn-quiet" onclick={() => refund(p)}>Refund…</button>{/if}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</SettingsSection>
{/if}
