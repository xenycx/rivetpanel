<script lang="ts">
	import { page } from '$app/state';
	import TabBar from '$lib/components/ui/TabBar.svelte';
	let { children } = $props();

	const tabs = [
		{ id: 'overview', label: 'Subscriptions and payments', icon: 'card' as const, href: '/admin/billing' },
		{ id: 'plans', label: 'Plans', icon: 'layers' as const, href: '/admin/billing/plans' },
		{ id: 'providers', label: 'Payment providers', icon: 'package' as const, href: '/admin/billing/providers' },
		{ id: 'settings', label: 'Settings', icon: 'gear' as const, href: '/admin/billing/settings' }
	];
	const current = $derived(tabs.slice(1).find((t) => page.url.pathname.startsWith(t.href))?.id ?? 'overview');
</script>

<div class="mb-1 flex flex-wrap items-baseline justify-between gap-2">
	<h2 class="text-section">Billing</h2>
	<a class="link text-small" href="/docs/billing/overview">How billing works</a>
</div>
<p class="mb-4 text-small text-muted">Plans set each workspace's allowance; payment providers take the money. Customers pay on the bank's own page and the panel never sees a card number.</p>
<TabBar {tabs} {current} label="Billing sections" />
<div class="mt-6">{@render children()}</div>
