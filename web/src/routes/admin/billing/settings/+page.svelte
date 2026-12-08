<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api/client';
	import type { BillingSettings } from '$lib/api/billing';
	import { toast } from '$lib/ui/toast.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import SettingsSection from '$lib/components/ui/SettingsSection.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';

	let s = $state<BillingSettings | null>(null);
	let retry = $state('');
	let error = $state('');
	let saving = $state(false);
	const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'The request failed.');

	function take(v: BillingSettings) {
		s = v;
		retry = v.retry_days.length ? v.retry_days.join(', ') : 'none';
	}
	onMount(async () => {
		try {
			take(await api<BillingSettings>('GET', '/admin/billing/settings'));
		} catch (e) {
			error = msg(e);
		}
	});

	// "1, 3, 7" → [1, 3, 7]; "none" → [] (suspend at once).
	function parseRetry(v: string): number[] | null {
		const t = v.trim().toLowerCase();
		if (t === 'none' || t === '0') return [];
		const parts = t.split(/[\s,]+/).filter(Boolean).map(Number);
		if (!parts.length || parts.some((n) => !Number.isInteger(n) || n < 1 || n > 60)) return null;
		for (let i = 1; i < parts.length; i++) if (parts[i] <= parts[i - 1]) return null;
		return parts;
	}
	const retryDays = $derived(parseRetry(retry));
	const retryPreview = $derived(
		retryDays === null
			? 'Write days in increasing order, such as 1, 3, 7, or none.'
			: retryDays.length === 0
				? 'A failed renewal suspends the workspace at once.'
				: `A failed renewal is tried again ${retryDays.map((d) => `${d} day${d === 1 ? '' : 's'}`).join(', ')} after the renewal date; after the last failure the workspace is suspended.`
	);

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!s || retryDays === null) return;
		saving = true;
		try {
			take(await api<BillingSettings>('PUT', '/admin/billing/settings', { ...s, invoice_prefix: s.invoice_prefix.trim().toUpperCase(), retry_days: retryDays }));
			toast('Billing settings saved', 'success');
		} catch (err) {
			toast(msg(err), 'fail');
		} finally {
			saving = false;
		}
	}
</script>

<svelte:head><title>Settings · Billing</title></svelte:head>

{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
{#if !s && !error}
	<Skeleton rows={6} />
{:else if s}
	<form class="grid gap-8" onsubmit={save}>
		<SettingsSection title="Seller" description="Printed on every invoice as the party being paid. Invoices keep the details they were issued with.">
			<div class="grid gap-3 sm:grid-cols-2">
				<label class="block"><span class="label">Business name</span><input class="field" maxlength="200" bind:value={s.seller_name} placeholder="Example LLC" /></label>
				<label class="block"><span class="label">Tax ID</span><input class="field" maxlength="64" bind:value={s.seller_tax_id} placeholder="Identification code" /></label>
				<label class="block sm:col-span-2"><span class="label">Address</span><textarea class="field" rows="2" maxlength="500" bind:value={s.seller_address}></textarea></label>
				<label class="block"><span class="label">Billing email</span><input class="field" type="email" maxlength="200" bind:value={s.seller_email} placeholder="billing@example.com" /></label>
			</div>
		</SettingsSection>
		<SettingsSection title="Invoices">
			<div class="grid gap-3 sm:grid-cols-2">
				<label class="block"><span class="label">Number prefix</span><input class="field font-mono uppercase" maxlength="12" bind:value={s.invoice_prefix} placeholder="INV" /><span class="mt-1 block text-small text-muted">Invoices are numbered {s.invoice_prefix || 'INV'}-{new Date().getFullYear()}-000001 and up. A new prefix applies to new invoices.</span></label>
				<label class="block sm:col-span-2"><span class="label">Note at the bottom</span><textarea class="field" rows="3" maxlength="1000" bind:value={s.invoice_note} placeholder="Thank you for your business."></textarea></label>
			</div>
		</SettingsSection>
		<SettingsSection title="Failed renewals" description="When a saved card is declined, the subscription shows Payment due and the owner is told. Growth (new apps, more resources) stops once it is suspended; running apps keep running.">
			<label class="block sm:w-1/2"><span class="label">Try again after (days)</span><input class="field" bind:value={retry} aria-describedby="retry-help" /></label>
			<p id="retry-help" class="mt-1 text-small {retryDays === null ? 'text-fail' : 'text-muted'}">{retryPreview}</p>
		</SettingsSection>
		<div><button class="btn btn-primary" disabled={saving || retryDays === null}>{saving ? 'Saving…' : 'Save settings'}</button></div>
	</form>
{/if}
