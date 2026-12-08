<script lang="ts">
	import { onMount } from 'svelte';
	import { api, ApiError } from '$lib/api/client';
	import { loadLegal } from '$lib/legal.svelte';
	import { confirmDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Icon from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import SafeMarkdown from '$lib/components/SafeMarkdown.svelte';
	import SettingsSection from '$lib/components/ui/SettingsSection.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';

	type Details = { service_name: string; business_name: string; tax_id: string; address: string; email: string; phone: string; website: string; server_location: string };
	type PageView = { id: 'terms' | 'privacy' | 'refunds'; title: string; path: string; body: string; custom: boolean; default: string; updated_at_ms: number; missing: string[] };
	type View = { enabled: boolean; details: Details; pages: PageView[]; placeholders: { key: string; label: string }[] };

	let v = $state<View | null>(null);
	let error = $state('');
	let saving = $state(false);
	let details = $state<Details>({ service_name: '', business_name: '', tax_id: '', address: '', email: '', phone: '', website: '', server_location: '' });
	let bodies = $state<Record<string, string>>({});
	let tab = $state<PageView['id']>('terms');
	let preview = $state(false);
	const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'The request failed.');

	function take(r: View) {
		v = r;
		details = { ...r.details };
		bodies = Object.fromEntries(r.pages.map((p) => [p.id, p.body]));
	}
	onMount(async () => {
		try {
			take(await api<View>('GET', '/admin/legal'));
		} catch (e) {
			error = msg(e);
		}
	});

	const current = $derived(v?.pages.find((p) => p.id === tab));
	const dirty = $derived(!!v && (JSON.stringify(details) !== JSON.stringify(v.details) || v.pages.some((p) => bodies[p.id] !== p.body)));

	// The preview fills placeholders the way the server does.
	function render(body: string): string {
		const val: Record<string, string> = { ...details } as Record<string, string>;
		if (!val.website && typeof location !== 'undefined') val.website = location.origin;
		return body.replace(/\{\{(\w+)\}\}/g, (m, k: string) => {
			const ph = v?.placeholders.find((p) => p.key === k);
			if (!ph) return m;
			const x = (val[k] ?? '').trim().split(/\s+/).join(' ');
			return x || `[${ph.label.toLowerCase()} not set]`;
		});
	}

	async function save(enabled?: boolean) {
		if (!v) return;
		saving = true;
		try {
			const pages: Record<string, string> = {};
			for (const p of v.pages) if (bodies[p.id] !== p.body) pages[p.id] = bodies[p.id];
			take(await api<View>('PUT', '/admin/legal', { details, pages, ...(enabled === undefined ? {} : { enabled }) }));
			await loadLegal(true);
			toast(enabled === true ? 'Legal pages published' : enabled === false ? 'Legal pages hidden' : 'Saved', 'success');
		} catch (e) {
			toast(msg(e), 'fail');
		} finally {
			saving = false;
		}
	}
	async function togglePublished() {
		if (!v) return;
		if (!v.enabled) {
			const missing = [...new Set(v.pages.flatMap((p) => p.missing))];
			const ok = await confirmDialog({
				title: 'Publish the legal pages?',
				body: (missing.length ? `Not set yet: ${missing.join(', ')}. Those places show a reminder in brackets until you fill them in.\n` : '') +
					'Anyone can then read them at /terms, /privacy and /refunds, and they are linked from the sign-in, sign-up and billing pages. Have the texts checked before relying on them.',
				confirmLabel: 'Publish'
			});
			if (!ok) return;
		}
		await save(!v.enabled);
	}
	async function reset() {
		if (!current) return;
		const ok = await confirmDialog({ title: `Restore the built-in ${current.title}?`, body: 'Your edits to this page are replaced by the built-in draft when you save.', confirmLabel: 'Restore draft', tone: 'danger' });
		if (ok) bodies[current.id] = current.default;
	}
	const fmt = (ms: number) => (ms ? new Date(ms).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' }) : 'never');
</script>

<svelte:head><title>Legal pages · Administration</title></svelte:head>

<div class="mb-1 flex flex-wrap items-baseline justify-between gap-2">
	<h2 class="text-section">Legal pages</h2>
	<a class="link text-small" href="/docs/operate/legal-pages">How the legal pages work</a>
</div>
<p class="mb-4 max-w-prose text-small text-muted">Terms of Service, Privacy Policy and Refund Policy, served at <code>/terms</code>, <code>/privacy</code> and <code>/refunds</code>. Banks reviewing a merchant application look for them. The built-in drafts describe how this panel and its billing work; adapt them to your business and have them checked.</p>

{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
{#if !v && !error}
	<Skeleton rows={8} />
{:else if v}
	<div class="card mb-6 flex flex-wrap items-center gap-3 p-4">
		<div class="min-w-0 flex-1">
			<p class="font-medium">{v.enabled ? 'Published' : 'Not published'}</p>
			<p class="text-small text-muted">{v.enabled ? 'Anyone can read them, and footers link to them.' : 'The pages answer "not published" and no links are shown.'}</p>
		</div>
		{#if v.enabled}<a class="btn btn-sm btn-quiet" href="/terms" target="_blank" rel="noopener"><Icon name="external" size={14} />View</a>{/if}
		<button class="btn btn-sm {v.enabled ? '' : 'btn-primary'}" disabled={saving} onclick={togglePublished}>{v.enabled ? 'Unpublish' : 'Publish'}</button>
	</div>

	<form class="grid gap-8" onsubmit={(e) => { e.preventDefault(); save(); }}>
		<SettingsSection title="Business details" description="Filled into the pages wherever a placeholder such as {'{{business_name}}'} appears. The business name, tax ID, address and email are also the seller on invoices.">
			<div class="grid gap-3 sm:grid-cols-2">
				<label class="block"><span class="label">Service name</span><input class="field" maxlength="100" bind:value={details.service_name} placeholder="Rivet Cloud" /></label>
				<label class="block"><span class="label">Business name</span><input class="field" maxlength="200" bind:value={details.business_name} placeholder="Example LLC" /></label>
				<label class="block"><span class="label">Tax ID (identification code)</span><input class="field" maxlength="64" bind:value={details.tax_id} /></label>
				<label class="block"><span class="label">Contact email</span><input class="field" type="email" maxlength="254" bind:value={details.email} placeholder="support@example.com" /></label>
				<label class="block sm:col-span-2"><span class="label">Registered address</span><input class="field" maxlength="500" bind:value={details.address} placeholder="City, street, number" /></label>
				<label class="block"><span class="label">Phone</span><input class="field" maxlength="64" bind:value={details.phone} placeholder="+995 …" /></label>
				<label class="block"><span class="label">Website</span><input class="field" maxlength="300" bind:value={details.website} placeholder="The panel's public address" /></label>
				<label class="block"><span class="label">Where the servers are</span><input class="field" maxlength="200" bind:value={details.server_location} placeholder="Germany" /><span class="mt-1 block text-small text-muted">Named in the Privacy Policy.</span></label>
			</div>
		</SettingsSection>

		<SettingsSection title="Pages" description="Markdown: ## headings, - lists, **bold**, [links](/refunds) and tables. Raw HTML is shown as text.">
			<div class="flex flex-wrap gap-1 border-b border-rule-soft" role="tablist" aria-label="Legal pages">
				{#each v.pages as p (p.id)}
					<button type="button" role="tab" aria-selected={tab === p.id} class="-mb-px border-b-2 px-3 py-2 text-small {tab === p.id ? 'border-action font-medium text-ink' : 'border-transparent text-muted hover:text-ink'}" onclick={() => (tab = p.id)}>{p.title}{#if bodies[p.id] !== p.body}<span class="text-action"> •</span>{/if}</button>
				{/each}
			</div>
			{#if current}
				<div class="mt-3 flex flex-wrap items-center gap-2 text-small text-muted">
					<span>{bodies[current.id] === current.default ? 'Built-in draft' : 'Edited'} · last changed {fmt(current.updated_at_ms)}</span>
					<span class="flex-1"></span>
					<button type="button" class="btn btn-sm btn-quiet" onclick={() => (preview = !preview)}><Icon name={preview ? 'pencil' : 'eye'} size={14} />{preview ? 'Edit' : 'Preview'}</button>
					{#if bodies[current.id] !== current.default}<button type="button" class="btn btn-sm btn-quiet" onclick={reset}>Restore draft</button>{/if}
				</div>
				{#if current.missing.length}<Notice tone="warn" class="mt-2">Not set yet: {current.missing.join(', ')}.</Notice>{/if}
				{#if preview}
					<div class="card mt-2 max-h-[36rem] overflow-y-auto p-5"><SafeMarkdown source={render(bodies[current.id])} relativeLinks /></div>
				{:else}
					<textarea class="field mt-2 min-h-[28rem] font-mono text-small" spellcheck="true" bind:value={bodies[current.id]} aria-label="{current.title} text"></textarea>
					<p class="mt-1 text-small text-muted">Placeholders: {#each v.placeholders as p, i (p.key)}<code>{'{{'}{p.key}{'}}'}</code>{i < v.placeholders.length - 1 ? ', ' : ''}{/each}</p>
				{/if}
			{/if}
		</SettingsSection>

		<div class="flex gap-2"><button class="btn btn-primary" disabled={saving || !dirty}>{saving ? 'Saving…' : 'Save changes'}</button></div>
	</form>
{/if}
