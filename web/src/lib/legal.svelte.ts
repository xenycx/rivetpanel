// The published legal pages (terms, privacy, refunds), for footers and the
// sign-up page. Loaded once; empty while an administrator has them off.
import { api } from '$lib/api/client';

export type LegalLink = { id: 'terms' | 'privacy' | 'refunds'; title: string; path: string };

export const legal = $state<{ loaded: boolean; pages: LegalLink[] }>({ loaded: false, pages: [] });

let pending: Promise<void> | null = null;

export function loadLegal(force = false): Promise<void> {
	if (pending && !force) return pending;
	pending = api<{ enabled: boolean; pages: LegalLink[] }>('GET', '/legal')
		.then((r) => {
			legal.pages = r.enabled ? r.pages : [];
		})
		.catch(() => {
			legal.pages = [];
		})
		.finally(() => {
			legal.loaded = true;
		});
	return pending;
}

export const legalHref = (id: LegalLink['id']) => legal.pages.find((p) => p.id === id)?.path;
