<script lang="ts">
	import { onMount } from 'svelte';
	import { api, fmtBytes } from '$lib/api/client';
	import { can } from '$lib/session.svelte';
	import { confirmDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';

	type Item = { count: number; active: number; size_bytes: number; reclaimable_bytes: number };
	type Usage = { images: Item; containers: Item; volumes: Item; build_cache: Item; total_bytes: number; reclaimable_bytes: number; untagged_images: number; unused_images: number };

	let du = $state<Usage | null>(null);
	let err = $state('');
	let loading = $state(false);
	let cleaning = $state(false);

	async function load() {
		loading = true;
		err = '';
		try {
			du = await api<Usage>('GET', '/admin/docker/disk-usage');
		} catch (e) {
			err = (e as Error).message;
		} finally {
			loading = false;
		}
	}
	onMount(load);

	async function cleanup() {
		const ok = await confirmDialog({
			title: 'Remove unused Docker images?',
			body: 'Removes untagged images, runtime, build and add-on images no app uses, images of deleted apps, and panel versions older than the previous one. Images any container uses stay. Removed images are pulled again when something needs them.',
			confirmLabel: 'Remove unused images',
			tone: 'danger'
		});
		if (!ok) return;
		cleaning = true;
		try {
			const r = await api<{ removed: string[]; freed_bytes: number }>('POST', '/admin/docker/cleanup');
			toast(r.removed.length ? `Removed ${r.removed.length} image${r.removed.length === 1 ? '' : 's'}` : 'Nothing to remove');
			await load();
		} catch (e) {
			toast((e as Error).message, 'fail');
		} finally {
			cleaning = false;
		}
	}

	const rows = $derived(
		du
			? ([
					['Images', du.images, `${du.images.active} in use, ${du.unused_images} unused (${du.untagged_images} untagged)`],
					['Containers', du.containers, `${du.containers.active} running`],
					['Volumes', du.volumes, `${du.volumes.active} in use`],
					['Build cache', du.build_cache, `${du.build_cache.count} entries`]
				] as [string, Item, string][])
			: []
	);
</script>

<section class="card p-4 sm:p-5">
	<div class="flex flex-wrap items-center justify-between gap-3">
		<div>
			<h3 class="font-semibold">Docker disk usage</h3>
			<p class="mt-0.5 text-small text-muted">What Docker keeps on this host and what removing unused objects would free (an estimate, as <code>docker system df</code> reports it).</p>
		</div>
		<div class="flex gap-2">
			<button class="btn btn-sm" onclick={load} disabled={loading}>{loading ? 'Measuring…' : 'Refresh'}</button>
			{#if can('host.files')}<button class="btn btn-sm btn-danger" onclick={cleanup} disabled={cleaning}>{cleaning ? 'Removing…' : 'Remove unused images'}</button>{/if}
		</div>
	</div>
	{#if err}
		<p class="mt-3 text-small text-fail">{err}</p>
	{:else if du}
		<div class="mt-4 grid gap-3 sm:grid-cols-2">
			<div class="stat"><div class="eyebrow">Total</div><div class="mt-1 font-mono text-section font-semibold">{fmtBytes(du.total_bytes)}</div></div>
			<div class="stat"><div class="eyebrow">Reclaimable</div><div class="mt-1 font-mono text-section font-semibold">{fmtBytes(du.reclaimable_bytes)}</div></div>
		</div>
		<table class="mt-4 w-full text-left text-small">
			<thead class="text-muted"><tr><th class="py-1.5 font-medium">Kind</th><th class="font-medium">Count</th><th class="font-medium">Size</th><th class="font-medium">Reclaimable</th><th class="font-medium">Detail</th></tr></thead>
			<tbody>
				{#each rows as [label, it, detail] (label)}
					<tr class="border-t border-rule-soft"><td class="py-1.5">{label}</td><td class="font-mono">{it.count}</td><td class="font-mono">{fmtBytes(it.size_bytes)}</td><td class="font-mono">{fmtBytes(it.reclaimable_bytes)}</td><td class="text-muted">{detail}</td></tr>
				{/each}
			</tbody>
		</table>
		<p class="mt-3 text-small text-muted">The panel also cleans up on its own: when an app is deleted or pulls a new image, and every six hours (<code>RIVET_IMAGE_CLEANUP</code>).</p>
	{:else}
		<p class="mt-3 text-small text-muted">Measuring…</p>
	{/if}
</section>
