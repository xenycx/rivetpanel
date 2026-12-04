<script lang="ts">
	import type { DashboardWidget, PageLayout, PagePalette, Site, WidgetOverride } from '$lib/api/types';
	import Icon from '$lib/components/ui/Icon.svelte';

	let {
		layout = $bindable(),
		theme = $bindable(),
		accent,
		widgets,
		widgetsPublic,
		widgetsError = ''
	}: {
		layout: PageLayout;
		theme: Site['page_theme'];
		accent: string;
		widgets: DashboardWidget[];
		widgetsPublic: boolean;
		widgetsError?: string;
	} = $props();

	type Look = { id: string; label: string; theme: Site['page_theme']; palette: PagePalette; bg: string; fg: string };
	const looks: Look[] = [
		{ id: 'midnight', label: 'Midnight', theme: 'midnight', palette: '', bg: '#090c14', fg: '#edf2ff' },
		{ id: 'daylight', label: 'Daylight', theme: 'daylight', palette: '', bg: '#f4f7fb', fg: '#142033' },
		{ id: 'system', label: 'Visitor’s system', theme: 'system', palette: '', bg: 'linear-gradient(135deg,#f4f7fb 50%,#090c14 50%)', fg: '#7a8396' },
		{ id: 'aurora', label: 'Aurora', theme: 'midnight', palette: 'aurora', bg: 'radial-gradient(circle at 25% 0,#5865f255,transparent 60%),radial-gradient(circle at 85% 10%,#14b8a644,transparent 55%),#050912', fg: '#e8f0ff' },
		{ id: 'paper', label: 'Paper', theme: 'daylight', palette: 'paper', bg: '#f2ede3', fg: '#221e18' },
		{ id: 'terminal', label: 'Terminal', theme: 'midnight', palette: 'terminal', bg: '#030705', fg: '#c6f3d1' },
		{ id: 'ember', label: 'Ember', theme: 'midnight', palette: 'ember', bg: 'radial-gradient(circle at 80% 0,#f9731640,transparent 60%),#100906', fg: '#fbece2' }
	];
	const look = $derived(layout.palette ? layout.palette : theme);
	function pickLook(l: Look) {
		theme = l.theme;
		layout.palette = l.palette;
	}

	const chartKinds = new Set(['chart', 'line', 'area', 'sparkline']);
	const heroKinds = new Set(['metric', 'status', 'progress', 'gauge']);
	const botGroups = $derived([...new Set(widgets.map((w) => w.group || 'Overview'))]);
	// Owner order first, then the bot's groups as the page would show them.
	const orderedGroups = $derived.by(() => {
		const known = (layout.group_order ?? []).filter((g) => botGroups.includes(g));
		const first = new Map<string, number>();
		for (const w of widgets) { const g = w.group || 'Overview'; first.set(g, Math.min(first.get(g) ?? Infinity, w.position)); }
		// Same order as the public page: Overview, then by the bot's positions.
		const rest = botGroups.filter((g) => !known.includes(g));
		rest.sort((a, b) => (a === 'Overview' ? -1 : b === 'Overview' ? 1 : (first.get(a)! - first.get(b)!) || a.localeCompare(b)));
		return [...known, ...rest];
	});
	const heroChoices = $derived(widgets.filter((w) => heroKinds.has(w.kind)));
	let openGroup = $state('');

	function ov(key: string): WidgetOverride {
		return layout.widgets?.[key] ?? {};
	}
	function setOv(key: string, patch: Partial<WidgetOverride>) {
		const next = { ...ov(key), ...patch };
		for (const k of Object.keys(next) as (keyof WidgetOverride)[]) if (!next[k]) delete next[k];
		const all = { ...(layout.widgets ?? {}) };
		if (Object.keys(next).length) all[key] = next;
		else delete all[key];
		layout.widgets = all;
	}
	function moveGroup(g: string, dir: -1 | 1) {
		const list = [...orderedGroups];
		const i = list.indexOf(g), j = i + dir;
		if (i < 0 || j < 0 || j >= list.length) return;
		[list[i], list[j]] = [list[j], list[i]];
		layout.group_order = list;
	}
	function toggleGroup(g: string) {
		const hidden = new Set(layout.hidden_groups ?? []);
		if (hidden.has(g)) hidden.delete(g);
		else hidden.add(g);
		layout.hidden_groups = [...hidden];
	}
	function toggleHero(key: string) {
		const list = [...(layout.hero_widgets ?? [])];
		const i = list.indexOf(key);
		if (i >= 0) list.splice(i, 1);
		else if (list.length < 4) list.push(key);
		layout.hero_widgets = list;
	}
	function addLink() {
		layout.links = [...(layout.links ?? []), { label: '', url: '' }];
	}
	function removeLink(i: number) {
		layout.links = (layout.links ?? []).filter((_, n) => n !== i);
	}
	const hiddenCount = $derived(Object.values(layout.widgets ?? {}).filter((o) => o.hidden).length);

	type Choice = { v: string; label: string };
	const fonts: Choice[] = [{ v: '', label: 'Inter' }, { v: 'grotesk', label: 'Space Grotesk' }, { v: 'serif', label: 'Fraunces' }, { v: 'rounded', label: 'Nunito' }, { v: 'mono', label: 'JetBrains Mono' }];
	const backgrounds: Choice[] = [{ v: '', label: 'Glow' }, { v: 'grid', label: 'Grid' }, { v: 'dots', label: 'Dots' }, { v: 'plain', label: 'Plain' }];
	const radii: Choice[] = [{ v: 'sharp', label: 'Sharp' }, { v: '', label: 'Soft' }, { v: 'round', label: 'Round' }];
</script>

{#snippet segmented(label: string, value: string, choices: Choice[], set: (v: string) => void)}
	<div>
		<span class="label">{label}</span>
		<div class="grid gap-1 rounded-control bg-paper-2 p-1" style:grid-template-columns={`repeat(${choices.length},minmax(0,1fr))`} role="radiogroup" aria-label={label}>
			{#each choices as c (c.v)}
				<button type="button" role="radio" aria-checked={value === c.v} class="truncate rounded-inner px-2 py-1.5 text-small font-medium {value === c.v ? 'bg-raised shadow-sm' : 'text-muted hover:text-ink'}" onclick={() => set(c.v)}>{c.label}</button>
			{/each}
		</div>
	</div>
{/snippet}

<section class="grid gap-4 rounded-tile border border-rule-soft bg-panel p-4" aria-labelledby="look-title">
	<div>
		<h3 id="look-title" class="font-medium">Look and feel</h3>
		<p class="text-small text-muted">Theme, type and surface of the whole page. The accent colour tints charts, buttons and tabs.</p>
	</div>
	<div class="grid grid-cols-2 gap-2 sm:grid-cols-4" role="radiogroup" aria-label="Theme">
		{#each looks as l (l.id)}
			<button type="button" role="radio" aria-checked={look === l.id} class="group overflow-hidden rounded-control border text-left transition {look === l.id ? 'border-action ring-2 ring-action/30' : 'border-rule-soft hover:border-rule'}" onclick={() => pickLook(l)}>
				<span class="block h-14 p-2" style:background={l.bg}>
					<span class="block h-1.5 w-10 rounded-pill" style:background={l.fg} style:opacity=".85"></span>
					<span class="mt-1.5 block h-1 w-7 rounded-pill" style:background={l.fg} style:opacity=".4"></span>
					<span class="mt-2 flex gap-1"><span class="h-3 w-5 rounded-sm" style:background={accent}></span><span class="h-3 w-5 rounded-sm" style:background={l.fg} style:opacity=".15"></span></span>
				</span>
				<span class="block border-t border-rule-soft px-2 py-1.5 text-small font-medium">{l.label}</span>
			</button>
		{/each}
	</div>
	<label class="block"><span class="label">Typeface</span>
		<select class="field" value={layout.font ?? ''} onchange={(e) => (layout.font = e.currentTarget.value as PageLayout['font'])}>
			{#each fonts as f (f.v)}<option value={f.v}>{f.label}</option>{/each}
		</select>
		<span class="help">Served from the page’s own address: visitors never load a third-party font host.</span>
	</label>
	{@render segmented('Background', layout.background ?? '', backgrounds, (v) => (layout.background = v as PageLayout['background']))}
	<div class="grid gap-4 sm:grid-cols-2">
		{@render segmented('Corners', layout.radius ?? '', radii, (v) => (layout.radius = v as PageLayout['radius']))}
		{@render segmented('Spacing', layout.density ?? '', [{ v: '', label: 'Comfortable' }, { v: 'compact', label: 'Compact' }], (v) => (layout.density = v as PageLayout['density']))}
	</div>
	{@render segmented('Large numbers', layout.numbers ?? '', [{ v: '', label: '11,388,400' }, { v: 'compact', label: '11.4M' }], (v) => (layout.numbers = v as PageLayout['numbers']))}
</section>

<section class="grid gap-4 rounded-tile border border-rule-soft bg-panel p-4" aria-labelledby="hero-title">
	<div>
		<h3 id="hero-title" class="font-medium">Hero</h3>
		<p class="text-small text-muted">The first screen a visitor sees.</p>
	</div>
	{@render segmented('Size', layout.hero ?? '', [{ v: '', label: 'Large' }, { v: 'compact', label: 'Compact' }], (v) => (layout.hero = v as PageLayout['hero']))}
	<div>
		<span class="label">Buttons</span>
		<div class="grid gap-2">
			{#each layout.links ?? [] as link, i (i)}
				<div class="grid grid-cols-[minmax(0,9rem)_minmax(0,1fr)_auto] gap-2">
					<input class="field" maxlength="40" placeholder={i === 0 ? 'Add to Discord' : 'Support server'} bind:value={link.label} aria-label={`Button ${i + 1} label`} />
					<input class="field font-mono text-small" type="url" maxlength="512" placeholder="https://discord.gg/…" bind:value={link.url} aria-label={`Button ${i + 1} address`} />
					<button type="button" class="btn btn-quiet btn-sm" onclick={() => removeLink(i)} aria-label={`Remove button ${i + 1}`}><Icon name="x" size={14} /></button>
				</div>
			{/each}
			{#if (layout.links ?? []).length < 4}<button type="button" class="btn btn-sm justify-self-start" onclick={addLink}><Icon name="plus" size={14} />Add a button</button>{/if}
		</div>
		<span class="help">The first button is filled with the accent colour. Up to four.</span>
	</div>
	<div>
		<span class="label">Live numbers in the hero</span>
		{#if heroChoices.length}
			<div class="flex flex-wrap gap-1.5">
				{#each heroChoices as w (w.key)}
					{@const on = (layout.hero_widgets ?? []).includes(w.key)}
					<button type="button" aria-pressed={on} class="rounded-pill border px-3 py-1 text-small {on ? 'border-action bg-action/10 text-ink' : 'border-rule-soft text-muted hover:text-ink'}" disabled={!on && (layout.hero_widgets ?? []).length >= 4} onclick={() => toggleHero(w.key)}>{ov(w.key).title || w.title}</button>
				{/each}
			</div>
			<span class="help">Pick up to four metric or status widgets. They also stay in their group.</span>
		{:else}
			<p class="text-small text-muted">The bot has not published a metric or status widget yet.</p>
		{/if}
	</div>
	<label class="flex items-start gap-3"><input class="mt-1" type="checkbox" bind:checked={layout.hide_branding} /><span><span class="block font-medium">Hide “Powered by RivetPanel”</span><span class="text-small text-muted">Removes the footer line.</span></span></label>
</section>

<section class="grid gap-4 rounded-tile border border-rule-soft bg-panel p-4" aria-labelledby="widgets-title">
	<div>
		<h3 id="widgets-title" class="font-medium">Widgets on the page</h3>
		<p class="text-small text-muted">{widgetsPublic ? 'Arrange, rename and hide what the bot publishes. Hidden widgets and groups are never sent to visitors.' : 'Turn on “Publish bot widgets” above to show these on the page.'}</p>
	</div>
	<div class="grid gap-3 sm:grid-cols-2">
		<label class="block"><span class="label">Section title</span><input class="field" maxlength="60" placeholder="Live from the bot" bind:value={layout.section_title} /></label>
		<label class="block"><span class="label">Section subtitle</span><input class="field" maxlength="120" placeholder="Updated by the bot through RivetPanel" bind:value={layout.section_subtitle} /></label>
	</div>
	<div class="grid gap-4 sm:grid-cols-2">
		{@render segmented('Groups', layout.groups ?? '', [{ v: '', label: 'Tabs' }, { v: 'stacked', label: 'One long page' }], (v) => (layout.groups = v as PageLayout['groups']))}
		{@render segmented('Refresh', layout.static ? 'off' : '', [{ v: '', label: 'Live, every 30 s' }, { v: 'off', label: 'On reload' }], (v) => (layout.static = v === 'off'))}
	</div>
	{#if widgetsError}
		<p class="text-small text-muted">{widgetsError}</p>
	{:else if !widgets.length}
		<p class="rounded-control border border-dashed border-rule p-4 text-center text-small text-muted">No widgets yet. They appear here as soon as the bot publishes them in a telemetry push.</p>
	{:else}
		<div class="overflow-hidden rounded-control border border-rule-soft">
			{#each orderedGroups as g, gi (g)}
				{@const hidden = (layout.hidden_groups ?? []).includes(g)}
				{@const items = widgets.filter((w) => (w.group || 'Overview') === g)}
				{@const isDefault = (layout.default_group || orderedGroups.filter((x) => !(layout.hidden_groups ?? []).includes(x))[0]) === g}
				<div class="border-b border-rule-soft last:border-b-0">
					<div class="flex items-center gap-2 bg-paper-2/60 px-3 py-2">
						<button type="button" class="flex min-w-0 flex-1 items-center gap-2 text-left" aria-expanded={openGroup === g} onclick={() => (openGroup = openGroup === g ? '' : g)}>
							<span class="text-muted transition {openGroup === g ? 'rotate-90' : ''}" aria-hidden="true"><Icon name="chevron-right" size={14} /></span>
							<span class="truncate font-medium {hidden ? 'text-muted line-through' : ''}">{g}</span>
							<span class="text-label text-muted">{items.length}</span>
							{#if isDefault && !hidden && (layout.groups ?? '') !== 'stacked'}<span class="pill" data-tone="run">Opens first</span>{/if}
						</button>
						{#if !hidden && (layout.groups ?? '') !== 'stacked' && !isDefault}<button type="button" class="btn btn-quiet btn-sm" onclick={() => (layout.default_group = g)}>Open first</button>{/if}
						<button type="button" class="btn btn-quiet btn-sm px-2" disabled={gi === 0} onclick={() => moveGroup(g, -1)} aria-label={`Move ${g} up`}><Icon name="arrow-up" size={14} /></button>
						<button type="button" class="btn btn-quiet btn-sm px-2" disabled={gi === orderedGroups.length - 1} onclick={() => moveGroup(g, 1)} aria-label={`Move ${g} down`}><Icon name="arrow-down" size={14} /></button>
						<button type="button" class="btn btn-quiet btn-sm" aria-pressed={!hidden} onclick={() => toggleGroup(g)}><Icon name="eye" size={14} />{hidden ? 'Show' : 'Hide'}</button>
					</div>
					{#if openGroup === g}
						<ul class="divide-y divide-rule-soft">
							{#each items as w (w.key)}
								{@const o = ov(w.key)}
								<li class="grid gap-2 px-3 py-2.5 {o.hidden ? 'opacity-60' : ''}">
									<div class="flex flex-wrap items-center gap-2">
										<input class="field min-w-40 flex-1 py-1.5" maxlength="80" placeholder={w.title} value={o.title ?? ''} oninput={(e) => setOv(w.key, { title: e.currentTarget.value })} aria-label={`Title for ${w.title}`} />
										<span class="rounded-pill bg-paper-2 px-2 py-0.5 font-mono text-label text-muted">{w.kind}</span>
										<label class="flex items-center gap-1.5 text-small"><input type="checkbox" checked={!o.hidden} onchange={(e) => setOv(w.key, { hidden: !e.currentTarget.checked })} />Shown</label>
									</div>
									<div class="flex flex-wrap items-center gap-3 text-small">
										<label class="flex items-center gap-1.5 text-muted">Width
											<select class="field w-auto py-1 text-small" value={String(o.span ?? 0)} onchange={(e) => setOv(w.key, { span: Number(e.currentTarget.value) as WidgetOverride['span'] })}>
												<option value="0">Bot’s choice ({w.span})</option><option value="1">1 column</option><option value="2">2 columns</option><option value="3">Full width</option>
											</select>
										</label>
										{#if chartKinds.has(w.kind)}
											<label class="flex items-center gap-1.5 text-muted">Draw as
												<select class="field w-auto py-1 text-small" value={o.style ?? ''} onchange={(e) => setOv(w.key, { style: e.currentTarget.value as WidgetOverride['style'] })}>
													<option value="">Bot’s choice</option><option value="bars">Bars</option><option value="line">Line</option><option value="area">Area</option>
												</select>
											</label>
										{/if}
										<label class="flex items-center gap-1.5"><input type="checkbox" checked={!!o.featured} onchange={(e) => setOv(w.key, { featured: e.currentTarget.checked })} />Featured</label>
									</div>
								</li>
							{/each}
						</ul>
					{/if}
				</div>
			{/each}
		</div>
		<p class="text-small text-muted">Featured widgets move to the top of their group at full width. {hiddenCount ? `${hiddenCount} widget${hiddenCount === 1 ? '' : 's'} hidden.` : ''}</p>
	{/if}
</section>
