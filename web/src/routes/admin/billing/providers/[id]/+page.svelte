<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, ApiError } from '$lib/api/client';
	import { fmtDate, type Field, type ProviderView } from '$lib/api/billing';
	import { confirmDialog } from '$lib/ui/dialogs.svelte';
	import { toast } from '$lib/ui/toast.svelte';
	import Icon from '$lib/components/ui/Icon.svelte';
	import Notice from '$lib/components/ui/Notice.svelte';
	import Skeleton from '$lib/components/ui/Skeleton.svelte';
	import Switch from '$lib/components/ui/Switch.svelte';

	const id = $derived(page.params.id ?? '');
	let p = $state<ProviderView | null>(null);
	let error = $state('');
	let values = $state<Record<string, string>>({});
	// A secret is only sent when typed; clearing one is an explicit choice.
	let secrets = $state<Record<string, string>>({});
	let clear = $state<Record<string, boolean>>({});
	let enabled = $state(false);
	let busy = $state('');
	const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'The request failed.');

	function take(v: ProviderView) {
		p = v;
		enabled = v.enabled;
		values = Object.fromEntries(v.fields.filter((f) => f.type !== 'secret').map((f) => [f.key, v.settings[f.key] ?? '']));
		secrets = {};
		clear = {};
	}
	onMount(async () => {
		try {
			const all = await api<ProviderView[]>('GET', '/admin/billing/providers');
			const v = all.find((x) => x.id === id);
			if (!v) error = 'There is no payment provider with this name.';
			else take(v);
		} catch (e) {
			error = msg(e);
		}
	});

	function body(withEnabled: boolean) {
		const s: Record<string, string> = {};
		const sec: Record<string, string> = {};
		for (const f of p!.fields) {
			if (f.type === 'secret') {
				if (clear[f.key]) sec[f.key] = '';
				else if (secrets[f.key]?.trim()) sec[f.key] = secrets[f.key].trim();
			} else s[f.key] = values[f.key] ?? '';
		}
		return withEnabled ? { settings: s, secrets: sec, enabled } : { settings: s, secrets: sec };
	}
	async function save(e?: SubmitEvent) {
		e?.preventDefault();
		busy = 'save';
		try {
			take(await api<ProviderView>('PUT', `/admin/billing/providers/${id}`, body(true)));
			toast('Saved', 'success');
		} catch (err) {
			toast(msg(err), 'fail');
		} finally {
			busy = '';
		}
	}
	async function check() {
		busy = 'check';
		try {
			// Save first so the check uses what is on screen.
			take(await api<ProviderView>('PUT', `/admin/billing/providers/${id}`, body(false)));
			take(await api<ProviderView>('POST', `/admin/billing/providers/${id}/check`));
			if (p?.last_error) toast('The connection test failed', 'fail');
			else toast(`${p?.name} answered`, 'success');
		} catch (err) {
			toast(msg(err), 'fail');
		} finally {
			busy = '';
		}
	}
	async function remove() {
		const ok = await confirmDialog({
			title: `Remove ${p!.name}?`,
			body: 'Its settings and secrets are deleted. Payments already made stay in the history. Workspaces renewing through it would need another provider, so it cannot be removed while subscriptions use it.',
			confirmLabel: 'Remove provider',
			tone: 'danger'
		});
		if (!ok) return;
		try {
			await api('DELETE', `/admin/billing/providers/${id}`);
			toast('Provider removed');
			goto('/admin/billing/providers');
		} catch (err) {
			toast(msg(err), 'fail');
		}
	}
	function copy(v: string) {
		navigator.clipboard?.writeText(v).then(() => toast('Copied', 'success'));
	}
	const isOn = (f: Field) => (values[f.key] || f.default || 'false') === 'true';
</script>

<svelte:head><title>{p?.name ?? 'Provider'} · Billing</title></svelte:head>

<a class="link mb-3 inline-flex items-center gap-1 text-small" href="/admin/billing/providers">← Payment providers</a>
{#if error}<Notice tone="fail" live>{error}</Notice>{/if}
{#if !p && !error}
	<Skeleton rows={6} />
{:else if p}
	<div class="mb-4 flex flex-wrap items-start justify-between gap-3">
		<div>
			<h3 class="text-title">{p.name}</h3>
			<p class="text-small text-muted">{p.publisher} · version {p.version}</p>
			<p class="mt-1 max-w-prose text-small">{p.description}</p>
		</div>
		{#if p.docs}<a class="btn btn-sm" href={p.docs}><Icon name="book" size={14} />Setup guide</a>{/if}
	</div>

	{#if p.dev_only}<Notice tone="warn" class="mb-4">This provider takes no money. It exists only in development mode, to try subscriptions, renewals and failures without a bank.</Notice>{/if}

	<div class="grid gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]">
		<form class="grid gap-4" onsubmit={save}>
			{#each p.fields as f (f.key)}
				{#if f.type === 'secret'}
					<label class="block">
						<span class="label">{f.label}{#if f.required}{" "}<span class="text-muted">(required)</span>{/if}</span>
						<input class="field font-mono" type="password" autocomplete="new-password" bind:value={secrets[f.key]} disabled={clear[f.key]}
							placeholder={p.secrets_set[f.key] ? 'Saved; type to replace' : 'Not set'} />
						{#if f.description}<span class="mt-1 block text-small text-muted">{f.description}</span>{/if}
						{#if p.secrets_set[f.key]}
							<span class="mt-1 flex items-center gap-2 text-small"><input type="checkbox" bind:checked={clear[f.key]} />Delete the saved value</span>
						{/if}
					</label>
				{:else if f.type === 'boolean'}
					<Switch label={f.label} checked={isOn(f)} onchange={() => (values[f.key] = isOn(f) ? 'false' : 'true')}>{f.description}</Switch>
				{:else if f.type === 'enum'}
					<label class="block">
						<span class="label">{f.label}</span>
						<select class="field" bind:value={values[f.key]}>
							<option value="">Default{f.default ? ` (${f.default})` : ''}</option>
							{#each f.options ?? [] as o (o)}<option value={o}>{o}</option>{/each}
						</select>
						{#if f.description}<span class="mt-1 block text-small text-muted">{f.description}</span>{/if}
					</label>
				{:else if f.type === 'text'}
					<label class="block">
						<span class="label">{f.label}{#if f.required}{" "}<span class="text-muted">(required)</span>{/if}</span>
						<textarea class="field {f.key === 'public_key' ? 'font-mono text-small' : ''}" rows={f.key === 'public_key' ? 6 : 4} bind:value={values[f.key]} placeholder={f.placeholder}></textarea>
						{#if f.description}<span class="mt-1 block text-small text-muted">{f.description}</span>{/if}
					</label>
				{:else}
					<label class="block">
						<span class="label">{f.label}{#if f.required}{" "}<span class="text-muted">(required)</span>{/if}</span>
						<input class="field" inputmode={f.type === 'number' ? 'numeric' : undefined} bind:value={values[f.key]} placeholder={f.placeholder || (f.default ? `Default: ${f.default}` : '')} />
						{#if f.description}<span class="mt-1 block text-small text-muted">{f.description}</span>{/if}
					</label>
				{/if}
			{/each}

			<div class="border-t border-rule pt-4">
				<Switch label="Offer to workspace owners" bind:checked={enabled}>
					Off: nobody can start a new payment with it. Payments already started still settle.
				</Switch>
			</div>
			<div class="flex flex-wrap gap-2">
				<button class="btn btn-primary" disabled={!!busy}>{busy === 'save' ? 'Saving…' : 'Save'}</button>
				{#if p.features.checkout}
					<button class="btn" type="button" onclick={check} disabled={!!busy}><Icon name="activity" size={14} />{busy === 'check' ? 'Testing…' : 'Save and test connection'}</button>
				{/if}
				{#if p.installed}<button class="btn btn-quiet ml-auto" type="button" onclick={remove} disabled={!!busy || p.in_use > 0}>Remove</button>{/if}
			</div>
		</form>

		<aside class="grid content-start gap-4 text-small">
			{#if p.callback_url}
				<div class="card p-4">
					<p class="font-medium">Callback URL</p>
					<p class="mt-1 text-muted">Give this address to the bank. It is told about every payment here; the panel then asks the bank for the real status.</p>
					<p class="mt-2 flex items-center gap-2"><code class="min-w-0 flex-1 truncate rounded-control bg-paper-2 px-2 py-1 font-mono">{p.callback_url}</code><button class="btn btn-sm btn-quiet" type="button" aria-label="Copy the callback URL" onclick={() => copy(p!.callback_url!)}><Icon name="copy" size={14} /></button></p>
					{#if !p.callback_url.startsWith('https://')}<p class="mt-2 text-warn">Banks need an https address. Set the panel's public URL to its https address first.</p>{/if}
				</div>
			{/if}
			<div class="card p-4">
				<p class="font-medium">Status</p>
				<dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
					<dt class="text-muted">State</dt><dd>{p.installed ? (p.enabled ? 'On' : 'Off') : 'Not set up'}</dd>
					<dt class="text-muted">In use</dt><dd>{p.in_use} subscription{p.in_use === 1 ? '' : 's'}</dd>
					{#if p.last_check_ms}<dt class="text-muted">Last test</dt><dd>{fmtDate(p.last_check_ms)}: {p.last_error ? 'failed' : 'answered'}</dd>{/if}
				</dl>
				{#if p.last_error}<p class="mt-2 break-words text-fail">{p.last_error}</p>{/if}
			</div>
			{#if p.hosts?.length}
				<div class="card p-4">
					<p class="font-medium">Connects to</p>
					<ul class="mt-1 font-mono text-muted">{#each p.hosts as h (h)}<li>{h}</li>{/each}</ul>
					<p class="mt-2 text-muted">Allow these hosts if the server's outgoing traffic is filtered.</p>
				</div>
			{/if}
		</aside>
	</div>
{/if}
