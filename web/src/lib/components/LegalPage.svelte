<script lang="ts">
	import { api, ApiError } from '$lib/api/client';
	import PublicShell from '$lib/components/PublicShell.svelte';
	import SafeMarkdown from '$lib/components/SafeMarkdown.svelte';
	import EmptyState from '$lib/components/ui/EmptyState.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import LegalLinks from '$lib/components/LegalLinks.svelte';

	let { id }: { id: 'terms' | 'privacy' | 'refunds' } = $props();
	type Page = { id: string; title: string; path: string; body: string; updated_at_ms: number };
	let p = $state<Page | null>(null);
	let problem = $state<'' | 'missing' | 'error'>('');
	let message = $state('');

	$effect(() => {
		p = null;
		problem = '';
		api<Page>('GET', `/legal/${id}`)
			.then((r) => (p = r))
			.catch((e) => {
				if (e instanceof ApiError && e.status === 404) problem = 'missing';
				else {
					problem = 'error';
					message = e instanceof ApiError ? e.message : 'The page could not be loaded.';
				}
			});
	});
	const updated = $derived(p?.updated_at_ms ? new Date(p.updated_at_ms).toLocaleDateString(undefined, { year: 'numeric', month: 'long', day: 'numeric' }) : '');
</script>

<svelte:head><title>{p?.title ?? 'Legal'}</title></svelte:head>

<PublicShell>
	{#if problem === 'missing'}
		<EmptyState title="This page is not published">The operator of this panel has not published it.</EmptyState>
	{:else if problem === 'error'}
		<Notice tone="fail" live>{message}</Notice>
	{:else if !p}
		<Skeleton rows={8} />
	{:else}
		<article class="legal max-w-3xl">
			<h1 class="text-page font-semibold">{p.title}</h1>
			{#if updated}<p class="mt-1 text-small text-muted">Last updated {updated}</p>{/if}
			<div class="kb-body mt-6"><SafeMarkdown source={p.body} relativeLinks /></div>
		</article>
		<LegalLinks class="mt-10 border-t border-rule-soft pt-5 text-small text-muted" />
	{/if}
</PublicShell>
