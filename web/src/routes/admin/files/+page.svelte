<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, fmtBytes, upload } from '$lib/api/client';
	import { chat } from '$lib/ai/chat.svelte';
	import { session } from '$lib/session.svelte';
	import { confirmDialog, promptDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Icon from '$lib/components/ui/Icon.svelte';

	type Entry = { name: string; path: string; type: 'dir' | 'file' | 'symlink' | 'other'; size: number; mod_time_ms: number; mode: string; target?: string; protected?: boolean; skipped?: boolean };

	const cwd = $derived(page.url.searchParams.get('path') || '/');
	let entries = $state<Entry[]>([]);
	let more = $state(false);
	let err = $state('');
	let loading = $state(false);
	let sized = $state(false);
	let total = $state(0);
	let partial = $state(false);
	let scanning = $state(false);
	// The file open in the viewer.
	let open = $state<{ path: string; content: string; truncated: boolean; dirty: boolean; protected: boolean } | null>(null);

	const crumbs = $derived(
		cwd === '/' ? [{ name: '/', path: '/' }] : [{ name: '/', path: '/' }, ...cwd.slice(1).split('/').map((n, i, a) => ({ name: n, path: '/' + a.slice(0, i + 1).join('/') }))]
	);
	const join = (dir: string, name: string) => (dir === '/' ? '/' + name : dir + '/' + name);
	const q = (p: string) => encodeURIComponent(p);
	const go = (p: string) => goto(`/admin/files?path=${q(p)}`, { keepFocus: true });

	async function load(p: string) {
		loading = true;
		err = '';
		sized = false;
		open = null;
		try {
			const r = await api<{ entries: Entry[]; more: boolean }>('GET', `/admin/host-files?path=${q(p)}`);
			entries = r.entries;
			more = r.more;
		} catch (e) {
			err = (e as Error).message;
			entries = [];
		} finally {
			loading = false;
		}
	}
	$effect(() => {
		void load(cwd);
	});

	async function sizes() {
		scanning = true;
		try {
			const r = await api<{ entries: Entry[]; total: number; partial: boolean }>('GET', `/admin/host-files/usage?path=${q(cwd)}`);
			entries = r.entries;
			total = r.total;
			partial = r.partial;
			sized = true;
		} catch (e) {
			toast((e as Error).message, 'fail');
		} finally {
			scanning = false;
		}
	}

	async function view(e: Entry) {
		try {
			const r = await api<{ content: string; truncated: boolean }>('GET', `/admin/host-files/content?path=${q(e.path)}`);
			open = { path: e.path, content: r.content, truncated: r.truncated, dirty: false, protected: !!e.protected };
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	async function save() {
		if (!open) return;
		try {
			await upload(`/admin/host-files/content?path=${q(open.path)}`, open.content, 'text/plain');
			open.dirty = false;
			toast('Saved');
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	async function remove(e: Entry) {
		const ok = await confirmDialog({
			title: `Delete ${e.name}?`,
			body: e.type === 'dir' ? 'The folder and everything in it are deleted from the host. This cannot be undone.' : 'The file is deleted from the host. This cannot be undone.',
			details: [['Path', e.path], ...(sized || e.type !== 'dir' ? ([['Size', fmtBytes(e.size)]] as [string, string][]) : [])],
			confirmLabel: 'Delete',
			tone: 'danger',
			typeToConfirm: e.type === 'dir' ? e.name : undefined
		});
		if (!ok) return;
		try {
			const r = await api<{ freed_bytes: number }>('DELETE', `/admin/host-files?path=${q(e.path)}`);
			toast(`Deleted ${e.name} (${fmtBytes(r.freed_bytes)} freed)`);
			await load(cwd);
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	async function rename(e: Entry) {
		const to = await promptDialog({ title: `Rename or move ${e.name}`, label: 'New path', value: e.path, confirmLabel: 'Move', mono: true });
		if (!to || to === e.path) return;
		try {
			await api('POST', '/admin/host-files/rename', { from: e.path, to });
			await load(cwd);
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	async function mkdir() {
		const name = await promptDialog({ title: 'New folder', label: 'Name', confirmLabel: 'Create', validate: (v) => (!v || v.includes('/') ? 'A name without /' : null) });
		if (!name) return;
		try {
			await api('POST', '/admin/host-files/mkdir', { path: join(cwd, name) });
			await load(cwd);
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	function askAgent() {
		void chat.ask(
			`Find what takes the most space on this server, starting at ${cwd}. Use host_disk_usage, host_largest_files and docker_disk_usage, then suggest what can safely be deleted (with sizes) and ask me before deleting anything.`,
			true
		);
	}

	const when = (ms: number) => new Date(ms).toLocaleString();
</script>

<svelte:head><title>Host files · RivetPanel</title></svelte:head>
<div class="flex flex-wrap items-start justify-between gap-3">
	<div>
		<h2 class="text-section">Host files</h2>
		<p class="mt-1 max-w-3xl text-muted">Every file on the machine that runs the panel. System folders, Docker's data and folders running containers use can be viewed but not changed. Deleting cannot be undone.</p>
	</div>
	{#if session.features.ai}
		<button class="btn" onclick={askAgent}><Icon name="sparkle" />Free up space with AI</button>
	{/if}
</div>

<nav class="mt-4 flex flex-wrap items-center gap-1 font-mono text-small" aria-label="Path">
	{#each crumbs as c, i (c.path)}
		{#if i > 1}<span class="text-muted">/</span>{/if}
		<a class="link" href={`/admin/files?path=${q(c.path)}`}>{c.name}</a>
	{/each}
</nav>

<div class="mt-3 flex flex-wrap gap-2">
	<button class="btn btn-sm" onclick={sizes} disabled={scanning || loading}>{scanning ? 'Measuring…' : 'Show folder sizes'}</button>
	<button class="btn btn-sm" onclick={mkdir}>New folder</button>
	<button class="btn btn-sm btn-quiet" onclick={() => load(cwd)}>Refresh</button>
	{#if sized}<span class="self-center text-small text-muted">{fmtBytes(total)} in this folder{partial ? ' (the scan ran out of time; sizes are lower bounds)' : ''}</span>{/if}
</div>

{#if open}
	<section class="card mt-4 p-4">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<code class="text-small">{open.path}</code>
			<div class="flex gap-2">
				<a class="btn btn-sm" href={`/api/v1/admin/host-files/content?path=${q(open.path)}&download=1`}>Download</a>
				{#if !open.protected && !open.truncated}<button class="btn btn-sm btn-primary" onclick={save} disabled={!open.dirty}>Save</button>{/if}
				<button class="btn btn-sm btn-quiet" onclick={() => (open = null)}>Close</button>
			</div>
		</div>
		{#if open.truncated}<p class="mt-2 text-small text-muted">Only the first 1 MiB is shown; download the file to see all of it.</p>{/if}
		<textarea class="field mt-3 min-h-96 w-full font-mono text-small" bind:value={open.content} oninput={() => open && (open.dirty = true)} readonly={open.protected || open.truncated} spellcheck="false"></textarea>
	</section>
{/if}

{#if err}
	<p class="mt-4 text-fail">{err}</p>
{:else}
	<div class="mt-4 overflow-x-auto">
		<table class="w-full min-w-[40rem] text-left text-small">
			<thead class="text-muted"><tr><th class="py-1.5 font-medium">Name</th><th class="font-medium">Size</th><th class="font-medium">Modified</th><th class="font-medium">Mode</th><th></th></tr></thead>
			<tbody>
				{#if cwd !== '/'}
					<tr class="border-t border-rule-soft"><td class="py-1.5" colspan="5"><a class="link" href={`/admin/files?path=${q(crumbs[crumbs.length - 2].path)}`}>..</a></td></tr>
				{/if}
				{#each entries as e (e.path)}
					<tr class="border-t border-rule-soft">
						<td class="py-1.5">
							<span class="flex items-center gap-2">
								<Icon name={e.type === 'dir' ? 'folder' : 'file'} />
								{#if e.type === 'dir'}<a class="link" href={`/admin/files?path=${q(e.path)}`}>{e.name}</a>
								{:else if e.type === 'file'}<button class="link text-left" onclick={() => view(e)}>{e.name}</button>
								{:else}<span>{e.name}</span>{/if}
								{#if e.target}<span class="text-muted">→ {e.target}</span>{/if}
								{#if e.protected}<span class="pill" title="Can be viewed but not changed">protected</span>{/if}
							</span>
						</td>
						<td class="font-mono">{e.skipped ? '—' : e.type === 'dir' && !sized ? '' : fmtBytes(e.size)}</td>
						<td class="text-muted">{when(e.mod_time_ms)}</td>
						<td class="font-mono text-muted">{e.mode}</td>
						<td class="text-right whitespace-nowrap">
							{#if e.type === 'file'}<a class="btn btn-sm btn-quiet" href={`/api/v1/admin/host-files/content?path=${q(e.path)}&download=1`} aria-label={`Download ${e.name}`}><Icon name="download" /></a>{/if}
							{#if !e.protected}
								<button class="btn btn-sm btn-quiet" onclick={() => rename(e)} aria-label={`Rename ${e.name}`}><Icon name="pencil" /></button>
								<button class="btn btn-sm btn-quiet" onclick={() => remove(e)} aria-label={`Delete ${e.name}`}><Icon name="trash" /></button>
							{/if}
						</td>
					</tr>
				{:else}
					<tr><td class="py-3 text-muted" colspan="5">{loading ? 'Loading…' : 'This folder is empty.'}</td></tr>
				{/each}
			</tbody>
		</table>
		{#if more}<p class="mt-2 text-small text-muted">Only the first 5000 entries are shown.</p>{/if}
	</div>
{/if}
