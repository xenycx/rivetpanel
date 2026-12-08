<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api/client';
	import {
		fmtDate, invoiceTone, money, payStatusText, payTone, priceText, purposeText, subStatusText, subTone,
		type CheckoutResult, type OfferedProvider, type Payment, type Plan, type WorkspaceBilling
	} from '$lib/api/billing';
	import { countFields, fmtAllowance } from '$lib/limits';
	import { confirmDialog } from '$lib/ui/dialogs.svelte';
	import { legalHref, loadLegal } from '$lib/legal.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Icon from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import SettingsSection from '$lib/components/ui/SettingsSection.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';

	const id = $derived(page.params.id ?? '');
	let b = $state<WorkspaceBilling | null>(null);
	let error = $state('');
	let busy = $state('');
	let providerId = $state('');
	let returned = $state<Payment | null>(null);
	const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'The request failed.');

	async function load() {
		try {
			b = await api<WorkspaceBilling>('GET', `/workspaces/${id}/billing`);
			if (!b.providers.some((p) => p.id === providerId)) providerId = b.providers[0]?.id ?? '';
			profile = { ...b.profile };
			error = '';
		} catch (e) {
			error = msg(e);
		}
	}
	// Back from the bank's page: ask the bank for the result before showing it.
	async function settleReturn(pid: string) {
		try {
			returned = await api<Payment>('POST', `/workspaces/${id}/billing/payments/${pid}/refresh`);
		} catch (e) {
			toast(msg(e), 'fail');
		}
		const u = new URL(page.url);
		u.searchParams.delete('payment');
		goto(u.pathname + u.search, { replaceState: true, keepFocus: true, noScroll: true });
		await load();
	}
	$effect(() => void loadLegal());
	$effect(() => {
		if (!id) return;
		const pid = page.url.searchParams.get('payment');
		if (pid) settleReturn(pid);
		else load();
	});

	const sub = $derived(b?.subscription);
	const live = $derived(!!sub && sub.status !== 'canceled');
	const manage = $derived(!!b?.can_manage);
	const provider = $derived<OfferedProvider | undefined>(b?.providers.find((p) => p.id === providerId));
	const openInvoices = $derived(b?.invoices.filter((i) => i.status === 'open') ?? []);
	const cardProviders = $derived(b?.providers.filter((p) => p.features.saved_cards && p.features.zero_amount_card) ?? []);

	// A fresh checkout when there is nothing paid to change; otherwise the
	// switch is scheduled for the next renewal (a trial switches at once).
	function direct(p: Plan): boolean {
		if (!live || sub!.status === 'suspended' || p.price_minor === 0) return true;
		return (b?.plan?.price_minor ?? 0) === 0;
	}
	function planAction(p: Plan): string {
		if (live && sub!.plan_id === p.id) return sub!.pending_plan_id ? 'Keep this plan' : '';
		if (live && sub!.pending_plan_id === p.id) return '';
		if (direct(p)) return p.price_minor === 0 ? 'Switch to this plan' : p.trial_days && !live ? `Start ${p.trial_days}-day trial` : 'Choose and pay';
		return sub!.status === 'trialing' ? 'Switch now' : 'Switch at renewal';
	}

	async function run(key: string, f: () => Promise<void>) {
		busy = key;
		try {
			await f();
		} catch (e) {
			toast(msg(e), 'fail');
		} finally {
			busy = '';
		}
	}
	async function follow(r: CheckoutResult, done: string) {
		if (r.redirect_url) {
			window.location.href = r.redirect_url;
			return;
		}
		toast(done, 'success');
		await load();
	}
	function needsProvider(p: Plan): boolean {
		return p.price_minor > 0 && direct(p);
	}
	async function choose(p: Plan) {
		if (needsProvider(p) && !provider) return toast('No payment method is available yet. Ask an administrator.', 'fail');
		if (direct(p)) {
			const first = p.price_minor > 0 && !(p.trial_days && !live);
			const ok = await confirmDialog({
				title: `Choose ${p.name}?`,
				body: p.price_minor === 0
					? 'The plan starts now.' + (live && (b?.plan?.price_minor ?? 0) > 0 ? ' Your current paid plan ends now and is not refunded.' : '')
					: first
						? `You pay ${money(p.price_minor, p.currency)} now with ${provider!.name}, then every ${p.interval}.${provider!.features.checkout ? ' You will be sent to the bank\'s page.' : ' You get an invoice to pay by bank transfer; the plan starts once it is marked paid.'}`
						: `The ${p.trial_days}-day trial starts now without payment. Afterwards ${money(p.price_minor, p.currency)} is due every ${p.interval}.`,
				confirmLabel: first && provider!.features.checkout ? 'Continue to payment' : 'Choose plan'
			});
			if (!ok) return;
			await run('plan:' + p.id, async () => follow(await api<CheckoutResult>('POST', `/workspaces/${id}/billing/subscribe`, { plan_id: p.id, provider_id: needsProvider(p) || p.trial_days ? providerId : '' }), `${p.name} started`));
		} else {
			await run('plan:' + p.id, async () => {
				await api('POST', `/workspaces/${id}/billing/change-plan`, { plan_id: p.id });
				toast(sub!.status === 'trialing' ? `Switched to ${p.name}` : sub!.plan_id === p.id ? 'The change is canceled' : `${p.name} starts at the next renewal`, 'success');
				await load();
			});
		}
	}
	async function cancel(stop: boolean) {
		if (stop) {
			const ok = await confirmDialog({
				title: 'Cancel the plan?',
				body: `Nothing more is charged. The plan stays until ${fmtDate(sub!.current_period_end_ms)}; after that the panel's default allowance applies. You can resume until then.`,
				confirmLabel: 'Cancel at period end',
				tone: 'danger'
			});
			if (!ok) return;
		}
		await run('cancel', async () => {
			await api('POST', `/workspaces/${id}/billing/cancel`, { cancel: stop });
			toast(stop ? 'The plan ends at the end of the period' : 'The plan continues', 'success');
			await load();
		});
	}
	const pay = (invId: string) => run('inv:' + invId, async () => follow(await api<CheckoutResult>('POST', `/workspaces/${id}/billing/invoices/${invId}/pay`, { provider_id: providerId }), 'Invoice sent'));
	const addCard = (pid: string) => run('card', async () => follow(await api<CheckoutResult>('POST', `/workspaces/${id}/billing/cards`, { provider_id: pid }), 'Card saved'));
	async function removeCard(mid: string, mask: string) {
		const ok = await confirmDialog({ title: `Remove card ${mask}?`, body: 'Renewals will no longer be charged automatically; each one becomes an invoice to pay here.', confirmLabel: 'Remove card', tone: 'danger' });
		if (!ok) return;
		await run('rm:' + mid, async () => {
			await api('DELETE', `/workspaces/${id}/billing/cards/${mid}`);
			toast('Card removed');
			await load();
		});
	}

	let profile = $state({ name: '', email: '', tax_id: '', address: '', country: '' });
	const saveProfile = (e: SubmitEvent) => {
		e.preventDefault();
		return run('profile', async () => {
			await api('PUT', `/workspaces/${id}/billing/profile`, profile);
			toast('Billing details saved', 'success');
			await load();
		});
	};

	function allowance(p: Plan): string[] {
		const out: string[] = [];
		for (const f of countFields) if (p.limits[f.quota] != null) out.push(`${fmtAllowance('count', p.limits[f.quota])} ${p.limits[f.quota] === 1 ? f.one : f.many}`);
		if (p.limits.memory_bytes != null) out.push(`${fmtAllowance('memory', p.limits.memory_bytes)} memory`);
		if (p.limits.nano_cpus != null) out.push(`${fmtAllowance('cpu', p.limits.nano_cpus)} CPU`);
		return out;
	}
	const providerName = (pid: string) => b?.providers.find((p) => p.id === pid)?.name ?? pid;
</script>

<svelte:head><title>Billing · {b?.workspace.name ?? 'Workspace'}</title></svelte:head>

<a class="link mb-3 inline-flex text-small" href="/settings/workspaces/{id}">← Workspace settings</a>
<div class="mb-6 flex flex-wrap items-baseline justify-between gap-2">
	<h2 class="text-section">Plan and billing{#if b} · {b.workspace.name}{/if}</h2>
	<a class="link text-small" href="/docs/billing/paying">How paying works</a>
</div>

{#if returned}
	{#if returned.status === 'succeeded'}
		<Notice tone="success" class="mb-4" live>Payment received: {money(returned.amount_minor, returned.currency)}. Thank you.</Notice>
	{:else if returned.status === 'pending' || returned.status === 'created'}
		<Notice tone="info" class="mb-4" live>The bank has not confirmed the payment yet. This page updates once it does; there is no need to pay again.</Notice>
	{:else if returned.status === 'unknown'}
		<Notice tone="warn" class="mb-4" live>The payment could not be confirmed automatically. An administrator will check it; do not pay again.</Notice>
	{:else}
		<Notice tone="fail" class="mb-4" live>The payment did not go through{returned.failure ? `: ${returned.failure}` : ''}. No money was taken. You can try again.</Notice>
	{/if}
{/if}
{#if error}<Notice tone="fail" live>{error}</Notice>{/if}

{#if !b && !error}
	<Skeleton rows={6} />
{:else if b}
	<div class="grid gap-8">
		<SettingsSection title="Current plan">
			<div class="card p-5">
				{#if live && b.plan}
					<div class="flex flex-wrap items-start gap-3">
						<div class="min-w-0 flex-1">
							<p class="flex flex-wrap items-center gap-2 text-title">{b.plan.name}<span class="pill" data-tone={subTone[sub!.status]}>{subStatusText[sub!.status]}</span></p>
							<p class="text-small text-muted">{priceText(b.plan)}{#if sub!.provider_id} · {providerName(sub!.provider_id)}{/if}</p>
						</div>
						{#if manage && b.plan.price_minor > 0 && sub!.status !== 'suspended'}
							{#if sub!.cancel_at_period_end}
								<button class="btn btn-sm" disabled={!!busy} onclick={() => cancel(false)}>Resume plan</button>
							{:else}
								<button class="btn btn-sm btn-quiet" disabled={!!busy} onclick={() => cancel(true)}>Cancel plan</button>
							{/if}
						{/if}
					</div>
					<p class="mt-3 text-small">
						{#if sub!.status === 'trialing'}The trial ends {fmtDate(sub!.current_period_end_ms)}; the first payment is due then.
						{:else if sub!.status === 'past_due'}The renewal payment failed.{#if sub!.next_retry_ms} It is tried again on {fmtDate(sub!.next_retry_ms)}.{/if} Pay the open invoice below to keep the plan.
						{:else if sub!.status === 'suspended'}Suspended for an unpaid invoice: nothing new can be added to this workspace. Running apps keep running. Pay the invoice below to restore it.
						{:else if sub!.cancel_at_period_end}Ends {fmtDate(sub!.current_period_end_ms)}. Nothing more is charged.
						{:else if b.plan.price_minor > 0}Renews {fmtDate(sub!.current_period_end_ms)}.
						{:else}Free plan.{/if}
					</p>
					{#if b.pending_plan}<p class="mt-1 text-small">Switches to <strong>{b.pending_plan.name}</strong> ({priceText(b.pending_plan)}) on {fmtDate(sub!.current_period_end_ms)}.</p>{/if}
				{:else}
					<p class="text-title">No plan</p>
					<p class="text-small text-muted">The panel's default allowance applies. Choose a plan below.</p>
				{/if}
			</div>
		</SettingsSection>

		{#if openInvoices.length}
			<SettingsSection title="To pay">
				<ul class="grid gap-2">
					{#each openInvoices as inv (inv.id)}
						<li class="card flex flex-wrap items-center gap-3 p-4">
							<div class="min-w-0 flex-1">
								<p class="font-medium">{inv.description}</p>
								<p class="text-small text-muted">{inv.number} · due {fmtDate(inv.due_at_ms)}</p>
							</div>
							<p class="font-semibold tabular-nums">{money(inv.amount_minor, inv.currency)}</p>
							<a class="btn btn-sm btn-quiet" href="/billing/invoices/{inv.id}">View</a>
							{#if manage && provider?.features.checkout}<button class="btn btn-sm btn-primary" disabled={!!busy} onclick={() => pay(inv.id)}>Pay with {provider.name}</button>{/if}
						</li>
					{/each}
				</ul>
				{#if b.instructions}<div class="mt-3 card p-4 text-small"><p class="font-medium">Paying by bank transfer</p><p class="mt-1 whitespace-pre-line">{b.instructions}</p><p class="mt-2 text-muted">Write the invoice number in the transfer's description. An administrator marks the invoice paid when the money arrives.</p></div>{/if}
			</SettingsSection>
		{/if}

		<SettingsSection title="Plans" description={manage ? 'A plan sets what this workspace may hold. Moving to a cheaper plan takes effect at the next renewal; there are no partial refunds.' : 'Only the workspace owner changes the plan.'}>
			{#if manage && b.providers.length > 1}
				<label class="mb-3 block sm:w-1/2"><span class="label">Pay with</span>
					<select class="field" bind:value={providerId}>{#each b.providers as p (p.id)}<option value={p.id}>{p.name}</option>{/each}</select>
				</label>
			{/if}
			{#if b.plans.length === 0}
				<p class="text-small text-muted">No plans are offered yet.</p>
			{:else}
				<ul class="grid gap-3 md:grid-cols-2 xl:grid-cols-3">
					{#each b.plans as p (p.id)}
						{@const current = live && sub!.plan_id === p.id}
						{@const action = planAction(p)}
						<li class="card flex flex-col gap-2 p-4 {current ? 'ring-2 ring-action' : ''}">
							<p class="flex items-center gap-2 font-medium">{p.name}{#if current}<span class="pill" data-tone="action">Current</span>{/if}{#if live && sub!.pending_plan_id === p.id}<span class="pill">From {fmtDate(sub!.current_period_end_ms)}</span>{/if}</p>
							<p class="text-title tabular-nums">{priceText(p)}</p>
							{#if p.trial_days && !live}<p class="text-small text-run">{p.trial_days}-day free trial</p>{/if}
							{#if p.description}<p class="text-small">{p.description}</p>{/if}
							{#if allowance(p).length}<ul class="text-small text-muted">{#each allowance(p) as a (a)}<li>{a}</li>{/each}</ul>{/if}
							{#if manage && action}<button class="btn btn-sm mt-auto {current ? '' : 'btn-primary'}" disabled={!!busy} onclick={() => choose(p)}>{busy === 'plan:' + p.id ? 'Working…' : action}</button>{/if}
						</li>
					{/each}
				</ul>
			{/if}
			{#if manage && b.providers.length === 0}<p class="mt-3 text-small text-muted">Paid plans become available once an administrator sets up a payment provider.</p>{/if}
			{#if legalHref('terms') || legalHref('refunds')}
				<p class="mt-3 text-small text-muted">Payments follow the {#if legalHref('terms')}<a class="link" href={legalHref('terms')}>Terms of Service</a>{/if}{#if legalHref('terms') && legalHref('refunds')} and the {/if}{#if legalHref('refunds')}<a class="link" href={legalHref('refunds')}>Refund Policy</a>{/if}.</p>
			{/if}
		</SettingsSection>

		{#if manage && (b.methods.length || cardProviders.length)}
			<SettingsSection title="Saved cards" description="Renewals are charged to the saved card. The card number stays with the bank; the panel keeps only a reference and the masked number.">
				{#if b.methods.length}
					<ul class="grid gap-2">
						{#each b.methods as m (m.id)}
							<li class="card flex flex-wrap items-center gap-3 p-4">
								<Icon name="card" />
								<div class="min-w-0 flex-1">
									<p class="font-mono">{m.card_mask || 'Card'}</p>
									<p class="text-small text-muted">{providerName(m.provider_id)}{#if m.card_expiry} · expires {m.card_expiry}{/if}{#if m.bound_amount_minor != null} · renews {money(m.bound_amount_minor, m.bound_currency || 'GEL')} only{/if}</p>
								</div>
								<button class="btn btn-sm btn-quiet" disabled={!!busy} onclick={() => removeCard(m.id, m.card_mask)}>Remove</button>
							</li>
						{/each}
					</ul>
				{:else}
					<p class="text-small text-muted">No saved card. The card you pay with is saved for renewals.</p>
				{/if}
				{#each cardProviders as p (p.id)}
					<button class="btn btn-sm mt-3" disabled={!!busy} onclick={() => addCard(p.id)}><Icon name="plus" size={14} />Add a card with {p.name}</button>
				{/each}
			</SettingsSection>
		{/if}

		{#if b.invoices.length}
			<SettingsSection title="Invoices">
				<div class="overflow-x-auto">
					<table class="w-full text-small">
						<thead class="text-left text-muted"><tr><th class="py-2 pr-3 font-medium">Number</th><th class="pr-3 font-medium">Date</th><th class="pr-3 font-medium">For</th><th class="pr-3 text-right font-medium">Amount</th><th class="font-medium">Status</th></tr></thead>
						<tbody>
							{#each b.invoices as inv (inv.id)}
								<tr class="border-t border-rule-soft">
									<td class="py-2 pr-3"><a class="link font-mono" href="/billing/invoices/{inv.id}">{inv.number}</a></td>
									<td class="pr-3">{fmtDate(inv.created_at_ms)}</td>
									<td class="pr-3">{inv.description}</td>
									<td class="pr-3 text-right tabular-nums">{money(inv.amount_minor, inv.currency)}</td>
									<td><span class="pill" data-tone={invoiceTone[inv.status]}>{inv.status === 'open' ? 'To pay' : inv.status === 'paid' ? (inv.refunded_minor ? 'Refunded' : 'Paid') : 'Void'}</span></td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			</SettingsSection>
		{/if}

		{#if b.payments.length}
			<SettingsSection title="Payments">
				<ul class="grid gap-1 text-small">
					{#each b.payments as p (p.id)}
						<li class="flex flex-wrap items-center gap-3 border-t border-rule-soft py-2">
							<span class="w-28 text-muted">{fmtDate(p.created_at_ms)}</span>
							<span class="min-w-0 flex-1">{purposeText[p.purpose]} · {providerName(p.provider_id)}{#if p.failure} · <span class="text-muted">{p.failure}</span>{/if}</span>
							<span class="tabular-nums">{p.amount_minor ? money(p.amount_minor, p.currency) : ''}</span>
							<span class="pill" data-tone={payTone[p.status]}>{payStatusText[p.status]}</span>
						</li>
					{/each}
				</ul>
			</SettingsSection>
		{/if}

		{#if manage}
			<SettingsSection title="Billing details" description="Who invoices are made out to. New invoices use these details; issued ones keep theirs.">
				<form class="card grid gap-3 p-5 sm:grid-cols-2" onsubmit={saveProfile}>
					<label class="block"><span class="label">Name or company</span><input class="field" maxlength="200" bind:value={profile.name} /></label>
					<label class="block"><span class="label">Email for invoices</span><input class="field" type="email" maxlength="200" bind:value={profile.email} /></label>
					<label class="block"><span class="label">Tax ID</span><input class="field" maxlength="64" bind:value={profile.tax_id} /></label>
					<label class="block"><span class="label">Country</span><input class="field uppercase" maxlength="2" bind:value={profile.country} placeholder="GE" /></label>
					<label class="block sm:col-span-2"><span class="label">Address</span><textarea class="field" rows="2" maxlength="500" bind:value={profile.address}></textarea></label>
					<div class="sm:col-span-2"><button class="btn" disabled={!!busy}>Save details</button></div>
				</form>
			</SettingsSection>
		{/if}
	</div>
{/if}
