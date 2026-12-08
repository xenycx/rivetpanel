<script lang="ts">
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api/client';
	import { fmtDate, money, payStatusText, purposeText, type Invoice, type Party, type Payment } from '$lib/api/billing';
	import Icon from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';

	const id = $derived(page.params.id ?? '');
	let d = $state<{ invoice: Invoice; payments: Payment[]; instructions: string } | null>(null);
	let error = $state('');
	$effect(() => {
		if (!id) return;
		api<{ invoice: Invoice; payments: Payment[]; instructions: string }>('GET', `/billing/invoices/${id}`)
			.then((r) => (d = r))
			.catch((e) => (error = e instanceof ApiError ? e.message : 'The invoice could not be loaded.'));
	});
	const inv = $derived(d?.invoice);
	const statusText = $derived(!inv ? '' : inv.status === 'open' ? 'To pay' : inv.status === 'void' ? 'Void' : inv.refunded_minor >= inv.amount_minor ? 'Refunded' : inv.refunded_minor ? 'Partly refunded' : 'Paid');
	const lines = (p: Party | null) => [p?.name, p?.address, p?.tax_id ? `Tax ID ${p.tax_id}` : '', p?.country, p?.email].filter(Boolean) as string[];
</script>

<svelte:head><title>{inv ? `Invoice ${inv.number}` : 'Invoice'}</title></svelte:head>

{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
{#if !d && !error}
	<Skeleton rows={8} />
{:else if inv && d}
	<div class="no-print mb-4 flex flex-wrap items-center gap-2">
		<a class="link text-small" href="/settings/workspaces/{inv.workspace_id}/billing">← Billing</a>
		<button class="btn btn-sm ml-auto" onclick={() => window.print()}><Icon name="download" size={14} />Print or save as PDF</button>
	</div>
	<article class="invoice card mx-auto max-w-3xl p-8">
		<header class="flex flex-wrap items-start justify-between gap-4">
			<div>
				<h1 class="text-section">Invoice</h1>
				<p class="font-mono text-muted">{inv.number}</p>
			</div>
			<p class="pill" data-tone={inv.status === 'open' ? 'warn' : inv.status === 'paid' ? 'run' : undefined}>{statusText}</p>
		</header>
		<div class="mt-6 grid gap-6 sm:grid-cols-2">
			<div><p class="label">From</p>{#each lines(inv.seller) as l (l)}<p class="whitespace-pre-line">{l}</p>{:else}<p class="text-muted">—</p>{/each}</div>
			<div><p class="label">Billed to</p>{#each lines(inv.buyer) as l (l)}<p class="whitespace-pre-line">{l}</p>{:else}<p>{inv.workspace_name}</p>{/each}<p class="text-small text-muted">Workspace {inv.workspace_name}</p></div>
		</div>
		<dl class="mt-6 grid grid-cols-2 gap-x-6 gap-y-1 text-small sm:grid-cols-4">
			<div><dt class="text-muted">Issued</dt><dd>{fmtDate(inv.created_at_ms)}</dd></div>
			<div><dt class="text-muted">Due</dt><dd>{fmtDate(inv.due_at_ms)}</dd></div>
			{#if inv.paid_at_ms}<div><dt class="text-muted">Paid</dt><dd>{fmtDate(inv.paid_at_ms)}</dd></div>{/if}
			{#if inv.period_start_ms}<div><dt class="text-muted">Period</dt><dd>{fmtDate(inv.period_start_ms)} – {fmtDate(inv.period_end_ms)}</dd></div>{/if}
		</dl>
		<table class="mt-6 w-full">
			<thead class="text-left text-small text-muted"><tr><th class="py-2 font-medium">Description</th><th class="py-2 text-right font-medium">Amount</th></tr></thead>
			<tbody>
				<tr class="border-t border-rule"><td class="py-3">{inv.description}</td><td class="py-3 text-right tabular-nums">{money(inv.amount_minor, inv.currency)}</td></tr>
				{#if inv.refunded_minor}<tr class="border-t border-rule-soft text-muted"><td class="py-2">Refunded</td><td class="py-2 text-right tabular-nums">{money(-inv.refunded_minor, inv.currency)}</td></tr>{/if}
			</tbody>
			<tfoot><tr class="border-t-2 border-ink font-semibold"><td class="py-3">Total</td><td class="py-3 text-right tabular-nums">{money(inv.amount_minor - inv.refunded_minor, inv.currency)}</td></tr></tfoot>
		</table>
		{#if inv.status === 'open' && d.instructions}
			<div class="mt-6 text-small"><p class="font-medium">How to pay</p><p class="whitespace-pre-line">{d.instructions}</p><p class="mt-1 text-muted">Write {inv.number} in the transfer's description.</p></div>
		{/if}
		{#if d.payments.length}
			<div class="mt-6 text-small">
				<p class="font-medium">Payments</p>
				{#each d.payments as p (p.id)}
					<p class="flex gap-3 border-t border-rule-soft py-1"><span class="w-28 text-muted">{fmtDate(p.completed_at_ms || p.created_at_ms)}</span><span class="flex-1">{purposeText[p.purpose]} · {p.provider_id}{#if p.provider_ref} · <span class="font-mono">{p.provider_ref}</span>{/if}</span><span>{payStatusText[p.status]}</span></p>
				{/each}
			</div>
		{/if}
		{#if inv.seller?.note}<p class="mt-8 whitespace-pre-line text-small text-muted">{inv.seller.note}</p>{/if}
	</article>
{/if}

<style>
	@media print {
		:global(.sidebar),
		:global(.topbar),
		.no-print {
			display: none !important;
		}
		.invoice {
			border: 0;
			box-shadow: none;
			max-width: none;
			padding: 0;
		}
	}
</style>
