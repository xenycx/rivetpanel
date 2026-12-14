import { goto } from '$app/navigation';
import { api, setCsrf, setUnauthorizedHandler } from '$lib/api/client';
import type { EmailVerification, User } from '$lib/api/types';
import { adminPermissions } from '$lib/permissions';

export type Features = { runner: boolean; console: boolean; stats: boolean; files: boolean; deploy: boolean; backups: boolean; analytics: boolean; sftp: boolean; operations: boolean; oauth: boolean; schedules: boolean; mfa: boolean; automation: boolean; health: boolean; sites: boolean; /** Sites can be built or run from GitHub (needs the Docker runner). */ site_builds: boolean; /** Container apps and Compose stacks (module and registry policy). */ containers: boolean; /** Interactive terminals in running containers. */ terminal: boolean; workspaces: boolean; ai: boolean; mail: boolean; public_repos: boolean; addons: boolean; games: boolean; agents: boolean; api_clients: boolean; passkeys: boolean; usage: boolean; extensions: boolean; /** Plans, subscriptions and payments (module "billing"). */ billing: boolean; /** The host file manager (RIVET_HOST_ROOT is set). */ host_files: boolean; /** Docker disk use and image cleanup. */ docker_admin: boolean };
const allOn: Features = { runner: true, console: true, stats: true, files: true, deploy: true, backups: true, analytics: true, sftp: true, operations: true, oauth: true, schedules: true, mfa: true, automation: true, health: true, sites: false, site_builds: false, containers: false, terminal: false, workspaces: true, ai: true, mail: false, public_repos: true, addons: true, games: false, agents: false, api_clients: true, passkeys: true, usage: true, extensions: false, billing: false, host_files: false, docker_admin: false };
export const session = $state<{
	user: User | null;
	loaded: boolean;
	hasPassword: boolean;
	emailAlerts: boolean;
	emailNews: boolean;
	features: Features;
	/** Effective role permissions; the server enforces them, the interface only follows. */
	permissions: string[];
	verification: EmailVerification;
	/** The administrator acting as this account (null for an ordinary sign-in). */
	impersonator: { id: string; email: string } | null;
}>({
	user: null,
	loaded: false,
	hasPassword: true,
	emailAlerts: true,
	emailNews: true,
	features: allOn,
	permissions: [],
	verification: { verified: true, withheld: [], available: false, pending_email: '', sent_at_ms: 0 },
	impersonator: null
});

/** Whether the signed-in account holds a permission (administrators hold all). */
export function can(p: string): boolean {
	return session.user?.role === 'admin' || session.permissions.includes(p);
}

// Administration permissions (support staff, knowledgebase, status page and
// analytics included, so those roles reach their sections too).
export { adminPermissions };

/** Whether the account may give a role to someone (an account or an invitation): only
 * built-in administrators give the Administrator role; others only roles within their own permissions. */
export function canGrantRole(r: { id: string; permissions: string[] }): boolean {
	return session.user?.role === 'admin' || (r.id !== 'admin' && r.permissions.every((p) => can(p)));
}

/** Whether the account may open any part of the administration area. */
export function canAdminister(): boolean {
	return session.user?.role === 'admin' || adminPermissions.some((p) => session.permissions.includes(p));
}

setUnauthorizedHandler(() => {
	if (session.user) {
		session.user = null;
		goto('/login');
	}
});

export async function loadSession() {
	try {
		const r = await api<{ user: User; csrf_token: string; has_password: boolean; email_alerts: boolean; email_news: boolean; features: Features; permissions?: string[]; email_verification?: EmailVerification; impersonator?: { id: string; email: string } | null }>('GET', '/auth/me');
		setCsrf(r.csrf_token);
		session.user = r.user;
		session.hasPassword = r.has_password;
		session.emailAlerts = r.email_alerts !== false;
		session.emailNews = r.email_news !== false;
		session.features = { ...allOn, ...r.features };
		session.permissions = r.permissions ?? [];
		if (r.email_verification) session.verification = r.email_verification;
		session.impersonator = r.impersonator ?? null;
	} catch {
		session.user = null;
	} finally {
		session.loaded = true;
	}
}

/** Signs in with a password. Returns 'mfa' when a second step is needed. */
export async function login(email: string, password: string): Promise<'ok' | 'mfa'> {
	const r = await api<{ user?: User; csrf_token?: string; mfa_required?: boolean }>('POST', '/auth/login', { email, password });
	if (r.mfa_required) return 'mfa';
	await loadSession(); // picks up features and account details
	return 'ok';
}

/** Second step of a sign-in: an authenticator code or a recovery code. */
export async function verifyMFA(code: string) {
	await api('POST', '/auth/mfa', { code });
	await loadSession();
}

/**
 * Signs out the active account. With other accounts signed in on this
 * browser the next one takes over; `all` signs out every one of them. While
 * impersonating, it returns to the administrator's own account.
 */
export async function logout(all = false) {
	let next: { user: User | null } | null = null;
	try {
		next = await api<{ user: User | null } | null>('POST', all ? '/auth/logout?all=1' : '/auth/logout');
	} finally {
		if (next?.user) enter('/dashboard');
		else {
			session.user = null;
			setCsrf('');
			goto('/login');
		}
	}
}

/**
 * Opens the panel as the account that is now active. A full page load drops
 * everything the previous account had loaded (lists, chats, workspace
 * choice), so nothing of one account shows under another; the interface
 * itself comes from the browser cache.
 */
function enter(path: string) {
	try {
		localStorage.removeItem('rivetpanel.workspace');
	} catch {
		/* optional */
	}
	location.assign(path);
}

export type SignedInAccount = { session_id: string; user: User };

/** The other accounts signed in on this browser (the switcher). */
export async function listAccounts(): Promise<SignedInAccount[]> {
	return (await api<{ accounts: SignedInAccount[] }>('GET', '/auth/accounts')).accounts;
}

/** Makes another signed-in account the active one. */
export async function switchAccount(sessionID: string, path = '/dashboard') {
	await api('POST', '/auth/accounts/switch', { session_id: sessionID });
	enter(path);
}

/** Keeps this account signed in and opens the sign-in page for another. */
export async function addAccount() {
	await api('POST', '/auth/accounts/park');
	setCsrf('');
	location.assign('/login?add=1');
}

/** Administrators: act as another account in one step. */
export async function impersonate(userID: string) {
	await api('POST', `/admin/users/${userID}/impersonate`);
	enter('/dashboard');
}

/** Ends an impersonation and returns to the administrator's account (on the page of the account that was impersonated). */
export async function stopImpersonating() {
	const was = session.user?.id;
	const r = await api<{ user: User | null }>('POST', '/auth/impersonation/stop');
	if (r.user) enter(was ? `/admin/users/${was}` : '/admin/users');
	else {
		session.user = null;
		goto('/login');
	}
}

// Where to go after signing in (an invitation link, a deep link). Kept in
// sessionStorage so tokens in URL fragments never reach a server or a query.
const NEXT = 'rivetpanel.next';
export function rememberNext(path: string) {
	try {
		if (path.startsWith('/') && !path.startsWith('//') && !path.startsWith('/login')) sessionStorage.setItem(NEXT, path);
	} catch {
		/* storage unavailable: land on the home page */
	}
}
export function takeNext(): string {
	try {
		const p = sessionStorage.getItem(NEXT);
		sessionStorage.removeItem(NEXT);
		if (p && p.startsWith('/') && !p.startsWith('//')) return p;
	} catch {
		/* ignore */
	}
	return '/dashboard';
}
