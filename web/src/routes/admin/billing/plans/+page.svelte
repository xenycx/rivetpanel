<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api/client';
	import { minorToInput, money, parseMoney, priceText, type Currency, type Interval, type Plan } from '$lib/api/billing';
	import { countFields, fmtAllowance } from '$lib/limits';
	import { confirmDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Icon from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';

	let plans = $state<Plan[] | null>(null);
	let error = $state('');
	const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'The request failed.');

	async function load() {
		try {
			plans = await api<Plan[]>('GET', '/admin/billing/plans');
			error = '';
		} catch (e) {
			error = msg(e);
		}
	}
	onMount(load);

	// The editor works in text so empty means "use the default allowance".
	type Draft = { id: string; name: string; description: string; price: string; currency: Currency; interval: Interval; trial_days: string; counts: Record<string, string>; memory_gib: string; cpus: string; public: boolean; archived: boolean; sort_order: string };
	let open = $state(false);
	let saving = $state(false);
	let d = $state<Draft>(blank());
	function blank(): Draft {
		return { id: '', name: '', description: '', price: '', currency: 'GEL', interval: 'month', trial_days: '0', counts: {}, memory_gib: '', cpus: '', public: true, archived: false, sort_order: '0' };
	}
	function edit(p?: Plan) {
		if (!p) d = blank();
		else
			d = {
				id: p.id, name: p.name, description: p.description, price: minorToInput(p.price_minor), currency: p.currency, interval: p.interval,
				trial_days: String(p.trial_days), public: p.public, archived: p.archived, sort_order: String(p.sort_order),
				counts: Object.fromEntries(countFields.map((f) => [f.quota, p.limits[f.quota] == null ? '' : String(p.limits[f.quota])])),
				memory_gib: p.limits.memory_bytes == null ? '' : String(+(p.limits.memory_bytes / 2 ** 30).toFixed(3)),
				cpus: p.limits.nano_cpus == null ? '' : String(p.limits.nano_cpus / 1e9)
			};
		open = true;
	}
	const num = (s: string) => (s.trim() === '' ? null : Number(s));
	async function save(e: SubmitEvent) {
		e.preventDefault();
		const price = parseMoney(d.price || '0');
		if (price === null) return toast('Enter a price such as 15 or 15.50', 'fail');
		const limits: Record<string, number | null> = {};
		for (const f of countFields) limits[f.quota] = num(d.counts[f.quota] ?? '');
		const mem = num(d.memory_gib);
		limits.memory_bytes = mem == null ? null : Math.round(mem * 2 ** 30);
		const cpu = num(d.cpus);
		limits.nano_cpus = cpu == null ? null : Math.round(cpu * 1e9);
		const body = { name: d.name, description: d.description, price_minor: price, currency: d.currency, interval: d.interval, trial_days: Number(d.trial_days || 0), limits, public: d.public, archived: d.archived, sort_order: Number(d.sort_order || 0) };
		saving = true;
		try {
			await api(d.id ? 'PUT' : 'POST', d.id ? `/admin/billing/plans/${d.id}` : '/admin/billing/plans', body);
			toast(d.id ? 'Plan saved' : 'Plan created', 'success');
			open = false;
			await load();
		} catch (err) {
			toast(msg(err), 'fail');
		} finally {
			saving = false;
		}
	}
	async function remove(p: Plan) {
		const ok = await confirmDialog({ title: `Delete ${p.name}?`, body: 'Only a plan nobody ever subscribed to can be deleted. Archive a plan in use instead: its subscribers keep it, nobody new can choose it.', confirmLabel: 'Delete plan', tone: 'danger' });
		if (!ok) return;
		try {
			await api('DELETE', `/admin/billing/plans/${p.id}`);
			toast('Plan deleted');
			await load();
		} catch (e) {
			toast(msg(e), 'fail');
		}
	}
	function limitsSummary(p: Plan): string {
		const parts: string[] = [];
		for (const f of countFields) if (p.limits[f.quota] != null) parts.push(`${fmtAllowance('count', p.limits[f.quota])} ${p.limits[f.quota] === 1 ? f.one : f.many}`);
		if (p.limits.memory_bytes != null) parts.push(`${fmtAllowance('memory', p.limits.memory_bytes)} memory`);
		if (p.limits.nano_cpus != null) parts.push(`${fmtAllowance('cpu', p.limits.nano_cpus)} CPU`);
		return parts.length ? parts.join(' · ') : 'Default allowance';
	}
</script>

<svelte:head><title>Plans · Billing</title></svelte:head>

<div class="mb-4 flex flex-wrap items-center justify-between gap-3">
	<p class="max-w-prose text-small text-muted">A plan is a price and a workspace allowance. Empty limits use the panel's default allowance; a workspace's own allowance (Administration → Workspaces) still wins over its plan.</p>
	<button class="btn btn-primary" onclick={() => edit()}><Icon name="plus" size={14} />New plan</button>
</div>
{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
{#if !plans && !error}
	<Skeleton rows={3} />
{:else if plans && plans.length === 0}
	<EmptyState title="No plans yet">
		Create the plans workspace owners choose from, for example Free, Pro and Team. Then set up a payment provider.
		{#snippet actions()}<button class="btn btn-primary" onclick={() => edit()}>Create the first plan</button>{/snippet}
	</EmptyState>
{:else if plans}
	<ul class="grid gap-3">
		{#each plans as p (p.id)}
			<li class="card flex flex-wrap items-start gap-4 p-4 {p.archived ? 'opacity-70' : ''}">
				<div class="min-w-0 flex-1 basis-64">
					<p class="flex flex-wrap items-center gap-2 font-medium">
						{p.name}
						{#if !p.public}<span class="pill">Hidden</span>{/if}
						{#if p.archived}<span class="pill">Archived</span>{/if}
						{#if p.trial_days}<span class="pill" data-tone="action">{p.trial_days}-day trial</span>{/if}
					</p>
					<p class="text-small text-muted">{limitsSummary(p)}</p>
					{#if p.description}<p class="mt-1 text-small">{p.description}</p>{/if}
				</div>
				<div class="text-right">
					<p class="font-semibold tabular-nums">{priceText(p)}</p>
					<p class="text-small text-muted">{p.subscribers ?? 0} subscribed</p>
				</div>
				<div class="flex gap-2">
					<button class="btn btn-sm" onclick={() => edit(p)}><Icon name="pencil" size={14} />Edit</button>
					{#if !p.subscribers}<button class="btn btn-sm btn-quiet" onclick={() => remove(p)} aria-label="Delete {p.name}"><Icon name="trash" size={14} /></button>{/if}
				</div>
			</li>
		{/each}
	</ul>
{/if}

<Dialog bind:open title={d.id ? `Edit ${d.name || 'plan'}` : 'New plan'} description="A new price applies from each subscription's next renewal; new limits apply at once." size="lg">
	<form id="plan-form" class="grid gap-4" onsubmit={save}>
		<div class="grid gap-3 sm:grid-cols-2">
			<label class="block"><span class="label">Name</span><input class="field" required maxlength="64" bind:value={d.name} placeholder="Pro" /></label>
			<label class="block"><span class="label">Order</span><input class="field" type="number" bind:value={d.sort_order} /></label>
		</div>
		<label class="block"><span class="label">Description</span><textarea class="field" rows="2" maxlength="500" bind:value={d.description} placeholder="For teams running a few bots around the clock."></textarea></label>
		<div class="grid gap-3 sm:grid-cols-4">
			<label class="block sm:col-span-2"><span class="label">Price</span><input class="field tabular-nums" inputmode="decimal" bind:value={d.price} placeholder="0.00 is free" /></label>
			<label class="block"><span class="label">Currency</span><select class="field" bind:value={d.currency}>{#each ['GEL', 'USD', 'EUR'] as c (c)}<option>{c}</option>{/each}</select></label>
			<label class="block"><span class="label">Every</span><select class="field" bind:value={d.interval}><option value="month">Month</option><option value="year">Year</option></select></label>
		</div>
		<label class="block sm:w-1/2"><span class="label">Free trial (days)</span><input class="field" type="number" min="0" max="365" bind:value={d.trial_days} /><span class="mt-1 block text-small text-muted">A trial starts without payment; at its end the first invoice is charged or must be paid.</span></label>
		<fieldset class="grid gap-3 sm:grid-cols-3">
			<legend class="label mb-1">Allowance (empty = the panel default)</legend>
			{#each countFields as f (f.quota)}
				<label class="block"><span class="text-small text-muted">{f.label}</span><input class="field" type="number" min="0" bind:value={d.counts[f.quota]} placeholder="Default" /></label>
			{/each}
			<label class="block"><span class="text-small text-muted">Memory (GiB)</span><input class="field" type="number" min="0" step="0.25" bind:value={d.memory_gib} placeholder="Default" /></label>
			<label class="block"><span class="text-small text-muted">CPU cores</span><input class="field" type="number" min="0" step="0.25" bind:value={d.cpus} placeholder="Default" /></label>
		</fieldset>
		<div class="grid gap-3">
			<Switch label="Offered to workspace owners" bind:checked={d.public}>Off: a hidden plan only administrators can assign.</Switch>
			<Switch label="Archived" bind:checked={d.archived}>Subscribers keep it; nobody new can choose it.</Switch>
		</div>
		{#if d.price && parseMoney(d.price) !== null}<p class="text-small text-muted">Customers pay {money(parseMoney(d.price) ?? 0, d.currency)} every {d.interval}.</p>{/if}
	</form>
	{#snippet footer()}
		<button class="btn" type="button" onclick={() => (open = false)}>Cancel</button>
		<button class="btn btn-primary" form="plan-form" disabled={saving}>{d.id ? 'Save plan' : 'Create plan'}</button>
	{/snippet}
</Dialog>
