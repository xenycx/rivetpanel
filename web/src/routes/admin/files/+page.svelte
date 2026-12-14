<script lang="ts">
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, fmtBytes, upload } from '$lib/api/client';
	import { chat } from '$lib/ai/chat.svelte';
	import { session } from '$lib/session.svelte';
	import { confirmDialog, promptDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Icon from '$lib/components/ui/Icon.svelte';

	type Entry = { name: string; path: string; type: 'dir' | 'file' | 'symlink' | 'other'; size: number; mod_time_ms: number; mode: string; target?: string; protected?: boolean; skipped?: boolean; items: number; link_dir?: boolean };
	type View = 'grid' | 'list';
	type Sort = 'name' | 'size' | 'modified';

	const VIEW_KEY = 'rivet.hostfiles.view';
	const cwd = $derived(page.url.searchParams.get('path') || '/');
	let entries = $state<Entry[]>([]);
	let more = $state(false);
	let err = $state('');
	let loading = $state(false);
	let sized = $state(false);
	let total = $state(0);
	let partial = $state(false);
	let scanning = $state(false);
	let selected = $state<string | null>(null);
	let view = $state<View>(typeof localStorage !== 'undefined' && localStorage.getItem(VIEW_KEY) === 'list' ? 'list' : 'grid');
	let sort = $state<Sort>('name');
	// The file open in the viewer.
	let open = $state<{ path: string; content: string; truncated: boolean; dirty: boolean; protected: boolean } | null>(null);

	const crumbs = $derived(cwd === '/' ? [] : cwd.slice(1).split('/').map((n, i, a) => ({ name: n, path: '/' + a.slice(0, i + 1).join('/') })));
	const parent = $derived(cwd === '/' ? null : cwd.slice(0, cwd.lastIndexOf('/')) || '/');
	const join = (dir: string, name: string) => (dir === '/' ? '/' + name : dir + '/' + name);
	const q = (p: string) => encodeURIComponent(p);
	const isDir = (e: Entry) => e.type === 'dir' || !!e.link_dir;
	const current = $derived(entries.find((e) => e.path === selected) ?? null);
	const shown = $derived.by(() => {
		const list = [...entries];
		const by: Record<Sort, (a: Entry, b: Entry) => number> = {
			name: (a, b) => a.name.localeCompare(b.name),
			size: (a, b) => b.size - a.size || a.name.localeCompare(b.name),
			modified: (a, b) => b.mod_time_ms - a.mod_time_ms
		};
		return list.sort((a, b) => (isDir(a) !== isDir(b) ? (isDir(a) ? -1 : 1) : by[sort](a, b)));
	});

	function setView(v: View) {
		view = v;
		try {
			localStorage.setItem(VIEW_KEY, v);
		} catch {
			/* not remembered */
		}
	}

	const go = (p: string) => goto(`/admin/files?path=${q(p)}`, { keepFocus: true });

	async function load(p: string) {
		loading = true;
		err = '';
		sized = false;
		open = null;
		selected = null;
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
		const p = cwd;
		untrack(() => void load(p));
	});

	// Live: the folder is re-read quietly every few seconds (and when the tab
	// comes back), keeping the selection, measured sizes and the open file.
	const LIVE_MS = 3000;
	let syncing = false;
	async function sync() {
		const p = cwd;
		if (syncing || loading || err || document.hidden) return;
		syncing = true;
		try {
			const r = await api<{ entries: Entry[]; more: boolean }>('GET', `/admin/host-files?path=${q(p)}`);
			if (p !== cwd || loading) return;
			const old = new Map(entries.map((e) => [e.path, e]));
			entries = r.entries.map((e) => {
				const o = old.get(e.path);
				return sized && o && e.type === 'dir' ? { ...e, size: o.size, skipped: o.skipped } : e;
			});
			more = r.more;
			if (selected && !entries.some((e) => e.path === selected)) selected = null;
		} catch {
			/* the next tick tries again */
		} finally {
			syncing = false;
		}
	}
	$effect(() => {
		const t = setInterval(sync, LIVE_MS);
		const now = () => void sync();
		document.addEventListener('visibilitychange', now);
		window.addEventListener('focus', now);
		return () => {
			clearInterval(t);
			document.removeEventListener('visibilitychange', now);
			window.removeEventListener('focus', now);
		};
	});

	async function sizes() {
		scanning = true;
		try {
			const r = await api<{ entries: Entry[]; total: number; partial: boolean }>('GET', `/admin/host-files/usage?path=${q(cwd)}`);
			const byPath = new Map(r.entries.map((e) => [e.path, e]));
			entries = entries.map((e) => ({ ...e, size: byPath.get(e.path)?.size ?? e.size, skipped: byPath.get(e.path)?.skipped }));
			total = r.total;
			partial = r.partial;
			sized = true;
			sort = 'size';
		} catch (e) {
			toast((e as Error).message, 'fail');
		} finally {
			scanning = false;
		}
	}

	function activate(e: Entry) {
		if (isDir(e)) void go(e.path);
		else if (e.type === 'file') void view_(e);
	}

	async function view_(e: Entry) {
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
			body: e.type === 'dir' ? 'The folder and everything in it are deleted from the host. This cannot be undone.' : 'This is deleted from the host. This cannot be undone.',
			details: [['Path', e.path], ...(e.type === 'dir' ? ([['Contains', itemsText(e.items)]] as [string, string][]) : []), ...(sized || e.type !== 'dir' ? ([['Size', fmtBytes(e.size)]] as [string, string][]) : [])],
			confirmLabel: 'Delete',
			tone: 'danger',
			typeToConfirm: e.type === 'dir' ? e.name : undefined
		});
		if (!ok) return;
		try {
			const r = await api<{ freed_bytes: number }>('DELETE', `/admin/host-files?path=${q(e.path)}`);
			toast(`Deleted ${e.name} (${fmtBytes(r.freed_bytes)} freed)`);
			entries = entries.filter((x) => x.path !== e.path);
			if (selected === e.path) selected = null;
			if (open?.path === e.path) open = null;
			void sync();
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	async function rename(e: Entry) {
		const to = await promptDialog({ title: `Rename or move ${e.name}`, label: 'New path', value: e.path, confirmLabel: 'Move', mono: true, selectTo: e.path.length });
		if (!to || to === e.path) return;
		try {
			await api('POST', '/admin/host-files/rename', { from: e.path, to });
			if (selected === e.path) selected = to;
			await sync();
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	async function mkdir() {
		const name = await promptDialog({ title: 'New folder', label: 'Name', confirmLabel: 'Create', validate: (v) => (!v || v.includes('/') ? 'A name without /' : null) });
		if (!name) return;
		try {
			await api('POST', '/admin/host-files/mkdir', { path: join(cwd, name) });
			selected = join(cwd, name);
			await sync();
		} catch (x) {
			toast((x as Error).message, 'fail');
		}
	}

	function askAgent() {
		void chat.ask(
			`Free up disk space on this server, starting at ${cwd}. Measure what takes the space, then show me what can safely go so I can pick what to delete.`,
			true
		);
	}

	function onKey(ev: KeyboardEvent) {
		const t = ev.target as HTMLElement;
		if (t.closest('textarea, input, [role="dialog"]')) return;
		if (ev.key === 'Backspace' && parent) {
			ev.preventDefault();
			void go(parent);
		} else if (ev.key === 'Enter' && current) {
			ev.preventDefault();
			activate(current);
		} else if (ev.key === 'Delete' && current && !current.protected) {
			ev.preventDefault();
			void remove(current);
		} else if (ev.key === 'F2' && current && !current.protected) {
			ev.preventDefault();
			void rename(current);
		} else if (ev.key === 'Escape') {
			selected = null;
		}
	}

	const itemsText = (n: number) => (n < 0 ? 'unreadable' : n >= 10000 ? '10,000+ items' : `${n.toLocaleString()} item${n === 1 ? '' : 's'}`);
	const meta = (e: Entry) => {
		if (e.skipped) return 'not measured';
		if (isDir(e)) return sized && e.type === 'dir' ? fmtBytes(e.size) : itemsText(e.items);
		return fmtBytes(e.size);
	};
	const ext = (name: string) => {
		const i = name.lastIndexOf('.');
		return i > 0 && name.length - i <= 6 ? name.slice(i + 1).toUpperCase() : '';
	};
	const when = (ms: number) => new Date(ms).toLocaleString();
</script>

<svelte:head><title>Host files · RivetPanel</title></svelte:head>
<svelte:window onkeydown={onKey} />

<div class="flex flex-wrap items-start justify-between gap-3">
	<div>
		<h2 class="text-section">Host files</h2>
		<p class="mt-1 max-w-3xl text-muted">Every file on the machine that runs the panel. Locked items can be viewed but not changed. Deleting cannot be undone.</p>
	</div>
	{#if session.features.ai}
		<button class="btn" onclick={askAgent}><Icon name="sparkle" />Free up space with AI</button>
	{/if}
</div>

<div class="fm card mt-4">
	<!-- Path bar -->
	<div class="flex flex-wrap items-center gap-2 border-b border-rule-soft px-3 py-2">
		<button class="btn btn-sm btn-quiet" onclick={() => parent && go(parent)} disabled={!parent} aria-label="Up one folder" title="Up one folder (Backspace)"><Icon name="chevronLeft" /></button>
		<nav class="flex min-w-0 flex-1 flex-wrap items-center gap-0.5 font-mono text-small" aria-label="Path">
			<a class="crumb" href="/admin/files?path=%2F" aria-current={cwd === '/' ? 'page' : undefined}>/</a>
			{#each crumbs as c, i (c.path)}
				{#if i > 0}<span class="text-muted">/</span>{/if}
				<a class="crumb" href={`/admin/files?path=${q(c.path)}`} aria-current={c.path === cwd ? 'page' : undefined}>{c.name}</a>
			{/each}
		</nav>
		<div class="flex items-center gap-1">
			<label class="sr-only" for="fm-sort">Sort by</label>
			<select id="fm-sort" class="field h-8 w-auto py-0 text-small" bind:value={sort}>
				<option value="name">Name</option>
				<option value="size">Size</option>
				<option value="modified">Modified</option>
			</select>
			<div class="seg" role="group" aria-label="View">
				<button class:on={view === 'grid'} onclick={() => setView('grid')} aria-pressed={view === 'grid'} aria-label="Folder view" title="Folder view"><Icon name="grid" /></button>
				<button class:on={view === 'list'} onclick={() => setView('list')} aria-pressed={view === 'list'} aria-label="List view" title="List view"><Icon name="list" /></button>
			</div>
		</div>
	</div>

	<!-- Actions -->
	<div class="flex flex-wrap items-center gap-2 border-b border-rule-soft px-3 py-2">
		<button class="btn btn-sm" onclick={sizes} disabled={scanning || loading}>{scanning ? 'Measuring…' : 'Show folder sizes'}</button>
		<button class="btn btn-sm" onclick={mkdir}><Icon name="plus" />New folder</button>
		{#if current}
			<span class="mx-1 h-5 w-px bg-rule-soft" aria-hidden="true"></span>
			<span class="max-w-48 truncate text-small font-medium" title={current.path}>{current.name}</span>
			<button class="btn btn-sm" onclick={() => current && activate(current)} disabled={!isDir(current) && current.type !== 'file'}>Open</button>
			{#if current.type === 'file'}<a class="btn btn-sm" href={`/api/v1/admin/host-files/content?path=${q(current.path)}&download=1`}><Icon name="download" />Download</a>{/if}
			{#if !current.protected}
				<button class="btn btn-sm" onclick={() => current && rename(current)}><Icon name="pencil" />Rename</button>
				<button class="btn btn-sm btn-danger" onclick={() => current && remove(current)}><Icon name="trash" />Delete</button>
			{:else}
				<span class="flex items-center gap-1 text-small text-muted"><Icon name="lock" />Protected</span>
			{/if}
		{/if}
		<span class="ml-auto flex items-center gap-1.5 text-small text-muted" title="Updates on its own every few seconds">
			<span class="size-1.5 rounded-pill bg-run" aria-hidden="true"></span>Live ·
			{entries.length.toLocaleString()} item{entries.length === 1 ? '' : 's'}{#if sized} · {fmtBytes(total)}{partial ? ' or more' : ''}{/if}
		</span>
	</div>

	{#if open}
		<section class="border-b border-rule-soft p-3">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<code class="text-small">{open.path}</code>
				<div class="flex gap-2">
					<a class="btn btn-sm" href={`/api/v1/admin/host-files/content?path=${q(open.path)}&download=1`}>Download</a>
					{#if !open.protected && !open.truncated}<button class="btn btn-sm btn-primary" onclick={save} disabled={!open.dirty}>Save</button>{/if}
					<button class="btn btn-sm btn-quiet" onclick={() => (open = null)}>Close</button>
				</div>
			</div>
			{#if open.truncated}<p class="mt-2 text-small text-muted">Only the first 1 MiB is shown; download the file to see all of it.</p>{/if}
			<textarea class="field mt-3 min-h-80 w-full font-mono text-small" bind:value={open.content} oninput={() => open && (open.dirty = true)} readonly={open.protected || open.truncated} spellcheck="false"></textarea>
		</section>
	{/if}

	<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
	<div class="min-h-80 p-3" onclick={(e) => { if (e.target === e.currentTarget) selected = null; }}>
		{#if err}
			<p class="p-3 text-fail">{err}</p>
		{:else if loading && entries.length === 0}
			<p class="p-3 text-muted">Loading…</p>
		{:else if entries.length === 0}
			<p class="p-3 text-muted">This folder is empty.</p>
		{:else if view === 'grid'}
			<ul class="tiles" aria-label="Contents of {cwd}">
				{#each shown as e (e.path)}
					<li>
						<button
							class="tile"
							class:sel={selected === e.path}
							onclick={() => (selected = e.path)}
							ondblclick={() => activate(e)}
							title={e.target ? `${e.path} → ${e.target}` : e.path}
							aria-pressed={selected === e.path}
						>
							<span class="art">
								{#if isDir(e)}
									<svg class="folder" viewBox="0 0 96 72" aria-hidden="true">
										<path class="back" d="M4 10a6 6 0 0 1 6-6h24l8 8h44a6 6 0 0 1 6 6v46a6 6 0 0 1-6 6H10a6 6 0 0 1-6-6z" />
										<path class="front" d="M4 24a6 6 0 0 1 6-6h76a6 6 0 0 1 6 6v40a6 6 0 0 1-6 6H10a6 6 0 0 1-6-6z" />
									</svg>
								{:else}
									<svg class="doc" viewBox="0 0 72 88" aria-hidden="true">
										<path class="sheet" d="M10 2h36l24 24v54a6 6 0 0 1-6 6H10a6 6 0 0 1-6-6V8a6 6 0 0 1 6-6z" />
										<path class="fold" d="M46 2v18a6 6 0 0 0 6 6h18" />
									</svg>
									{#if ext(e.name)}<span class="ext">{ext(e.name)}</span>{/if}
								{/if}
								{#if e.protected}<span class="badge" title="Protected: can be viewed but not changed"><Icon name="lock" size={11} /></span>{/if}
								{#if e.type === 'symlink'}<span class="badge left" title={`Link to ${e.target}`}><Icon name="link" size={11} /></span>{/if}
							</span>
							<span class="name">{e.name}</span>
							<span class="meta">{meta(e)}</span>
						</button>
					</li>
				{/each}
			</ul>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full min-w-[40rem] text-left text-small">
					<thead class="text-muted"><tr><th class="py-1.5 font-medium">Name</th><th class="font-medium">Size</th><th class="font-medium">Modified</th><th class="font-medium">Mode</th></tr></thead>
					<tbody>
						{#each shown as e (e.path)}
							<tr class="row border-t border-rule-soft" class:sel={selected === e.path} onclick={() => (selected = e.path)} ondblclick={() => activate(e)}>
								<td class="py-1.5">
									<button class="flex items-center gap-2 text-left" onclick={() => (selected = e.path)}>
										<span class={isDir(e) ? 'text-action' : 'text-muted'}><Icon name={isDir(e) ? 'folder' : 'file'} /></span>
										<span>{e.name}</span>
										{#if e.target}<span class="text-muted">→ {e.target}</span>{/if}
										{#if e.protected}<span class="text-muted" title="Protected"><Icon name="lock" size={12} /></span>{/if}
									</button>
								</td>
								<td class="font-mono text-muted">{meta(e)}</td>
								<td class="text-muted">{when(e.mod_time_ms)}</td>
								<td class="font-mono text-muted">{e.mode}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
		{#if more}<p class="mt-3 text-small text-muted">Only the first 5,000 entries are shown.</p>{/if}
	</div>
	<p class="border-t border-rule-soft px-3 py-2 text-small text-muted">Click to select, double-click to open. Keys: Enter opens, Backspace goes up, F2 renames, Delete deletes.</p>
</div>

<style>
	.fm {
		padding: 0;
		overflow: hidden;
	}
	.crumb {
		border-radius: 0.375rem;
		padding: 0.125rem 0.375rem;
		color: var(--color-muted);
	}
	.crumb:hover {
		background: color-mix(in oklab, var(--color-ink) 7%, transparent);
		color: var(--color-ink);
	}
	.crumb[aria-current='page'] {
		color: var(--color-ink);
		font-weight: 600;
	}
	.seg {
		display: inline-flex;
		border: 1px solid var(--color-rule);
		border-radius: 0.5rem;
		overflow: hidden;
	}
	.seg button {
		display: grid;
		place-items: center;
		height: 2rem;
		width: 2.25rem;
		color: var(--color-muted);
	}
	.seg button.on {
		background: color-mix(in oklab, var(--color-ink) 9%, transparent);
		color: var(--color-ink);
	}
	.tiles {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(7.5rem, 1fr));
		gap: 0.75rem 0.5rem;
	}
	.tile {
		display: flex;
		width: 100%;
		flex-direction: column;
		align-items: center;
		gap: 0.25rem;
		border-radius: 0.75rem;
		padding: 0.75rem 0.375rem 0.625rem;
		text-align: center;
		outline: none;
		transition: background-color 120ms ease;
	}
	.tile:hover {
		background: color-mix(in oklab, var(--color-ink) 5%, transparent);
	}
	.tile:focus-visible {
		box-shadow: 0 0 0 2px var(--color-action);
	}
	.tile.sel {
		background: color-mix(in oklab, var(--color-action) 14%, transparent);
	}
	.art {
		position: relative;
		display: grid;
		height: 4.5rem;
		width: 5.5rem;
		place-items: center;
	}
	.folder {
		width: 5.5rem;
		height: 4.25rem;
	}
	.folder .back {
		fill: color-mix(in oklab, var(--color-ink) 16%, var(--color-panel));
	}
	.folder .front {
		fill: color-mix(in oklab, var(--color-ink) 24%, var(--color-panel));
	}
	.tile:hover .folder .front {
		fill: color-mix(in oklab, var(--color-ink) 30%, var(--color-panel));
	}
	.tile.sel .folder .back {
		fill: color-mix(in oklab, var(--color-action) 55%, var(--color-panel));
	}
	.tile.sel .folder .front {
		fill: color-mix(in oklab, var(--color-action) 75%, var(--color-panel));
	}
	.doc {
		width: 3.5rem;
		height: 4.25rem;
	}
	.doc .sheet {
		fill: color-mix(in oklab, var(--color-ink) 10%, var(--color-panel));
		stroke: color-mix(in oklab, var(--color-ink) 28%, var(--color-panel));
		stroke-width: 2;
	}
	.doc .fold {
		fill: none;
		stroke: color-mix(in oklab, var(--color-ink) 28%, var(--color-panel));
		stroke-width: 2;
	}
	.tile.sel .doc .sheet,
	.tile.sel .doc .fold {
		stroke: var(--color-action);
	}
	.ext {
		position: absolute;
		bottom: 0.875rem;
		border-radius: 0.25rem;
		background: var(--color-action);
		padding: 0 0.3rem;
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 0.625rem;
		font-weight: 700;
		line-height: 1.1rem;
		color: var(--color-action-ink);
	}
	.badge {
		position: absolute;
		right: 0.125rem;
		bottom: 0.125rem;
		display: grid;
		height: 1.25rem;
		width: 1.25rem;
		place-items: center;
		border-radius: 999px;
		background: var(--color-raised);
		color: var(--color-muted);
		box-shadow: 0 0 0 1px var(--color-rule);
	}
	.badge.left {
		right: auto;
		left: 0.125rem;
	}
	.name {
		display: -webkit-box;
		max-width: 100%;
		overflow: hidden;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		word-break: break-all;
		font-size: 0.8125rem;
		font-weight: 500;
		line-height: 1.2;
	}
	.tile.sel .name {
		color: var(--color-ink);
	}
	.meta {
		font-family: var(--font-mono, ui-monospace, monospace);
		font-size: 0.6875rem;
		color: var(--color-muted);
	}
	.row {
		cursor: default;
	}
	.row.sel {
		background: color-mix(in oklab, var(--color-action) 12%, transparent);
	}
</style>
