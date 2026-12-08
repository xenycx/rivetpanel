<script lang="ts">
	import { onMount } from 'svelte';
	import { legal, loadLegal } from '$lib/legal.svelte';
	// The terms, privacy and refund links, once an administrator publishes them.
	let { class: cls = '', linkClass = 'hover:text-ink' }: { class?: string; linkClass?: string } = $props();
	onMount(() => void loadLegal());
</script>

{#if legal.pages.length}
	<nav class="flex flex-wrap gap-x-4 gap-y-1 {cls}" aria-label="Legal">
		{#each legal.pages as p (p.id)}<a class={linkClass} href={p.path}>{p.title}</a>{/each}
	</nav>
{/if}
