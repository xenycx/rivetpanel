<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api/client';
	import { fmtDate, type ProviderView } from '$lib/api/billing';
	import Icon from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';

	let list = $state<ProviderView[] | null>(null);
	let error = $state('');
	onMount(async () => {
		try {
			list = await api<ProviderView[]>('GET', '/admin/billing/providers');
		} catch (e) {
			error = e instanceof ApiError ? e.message : 'The providers could not be loaded.';
		}
	});

	function stateOf(p: ProviderView): { text: string; tone?: string } {
		if (!p.installed) return { text: 'Not set up' };
		if (!p.enabled) return { text: 'Off' };
		if (p.last_error) return { text: 'Check failed', tone: 'fail' };
		return { text: 'On', tone: 'run' };
	}
	function abilities(p: ProviderView): string {
		const f = p.features;
		const out: string[] = [];
		if (f.checkout) out.push('Card checkout');
		if (f.saved_cards) out.push(f.fixed_amount ? 'automatic renewals (fixed amount)' : 'automatic renewals');
		if (f.refunds) out.push(f.partial_refunds ? 'partial refunds' : 'refunds');
		if (!f.checkout) out.push('Paid outside the panel; an administrator marks invoices paid');
		return out.join(', ');
	}
</script>

<svelte:head><title>Payment providers · Billing</title></svelte:head>

<p class="mb-4 max-w-prose text-small text-muted">Each provider is a built-in extension. Set it up with the details your bank gives you, test the connection, then turn it on; workspace owners choose among the providers that are on. Secrets are encrypted with the panel's key and never shown again.</p>
{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
{#if !list && !error}
	<Skeleton rows={3} />
{:else if list}
	<ul class="grid gap-3 md:grid-cols-2">
		{#each list as p (p.id)}
			{@const s = stateOf(p)}
			<li class="card flex flex-col gap-3 p-4">
				<div class="flex items-start justify-between gap-3">
					<div class="min-w-0">
						<h3 class="text-title">{p.name}</h3>
						<p class="text-small text-muted">{p.publisher} · version {p.version}{#if p.dev_only} · development only{/if}</p>
					</div>
					<span class="pill" data-tone={s.tone}>{s.text}</span>
				</div>
				<p class="text-small">{p.description}</p>
				<p class="text-small text-muted">{abilities(p)}.</p>
				{#if p.installed}
					<p class="text-small text-muted">
						{p.in_use} live subscription{p.in_use === 1 ? '' : 's'}{#if p.last_check_ms} · last checked {fmtDate(p.last_check_ms)}{/if}
					</p>
				{/if}
				{#if p.last_error}<p class="text-small text-fail">{p.last_error}</p>{/if}
				<div class="mt-auto flex flex-wrap gap-2 pt-1">
					<a class="btn btn-sm {p.installed ? '' : 'btn-primary'}" href="/admin/billing/providers/{p.id}"><Icon name={p.installed ? 'gear' : 'plus'} size={14} />{p.installed ? 'Configure' : 'Set up'}</a>
					{#if p.docs}<a class="btn btn-sm btn-quiet" href={p.docs}><Icon name="book" size={14} />Guide</a>{/if}
				</div>
			</li>
		{/each}
	</ul>
{/if}
