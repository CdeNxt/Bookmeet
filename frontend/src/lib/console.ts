import { writable } from 'svelte/store';
import { whenWords } from '$lib/personal-links';

// What the operator console's own listener answers (internal/orgs/console.go). These
// pages exist only there: in the customer app they draw "Page not found" and ask nothing.

export type ConsoleUser = { id: string; name: string; email: string; role: string };

export type Account = {
	id: number;
	name: string;
	created_at: string;
	available: boolean;
	owner: ConsoleUser | null;
	members: number;
	last_active: string;
	mail: 'own' | 'bookmeet' | 'none' | '';
	matched?: ConsoleUser[];
};

export type Flag = { key: string; name: string; description: string; uses_bookmeet_ai: boolean };
export type FlagAccount = { id: number; name: string; on: Record<string, boolean>; own: Record<string, boolean> };
export type Flags = { flags: Flag[]; all_accounts: Record<string, boolean>; accounts: FlagAccount[] };

// ── who is using the console, and what they may do ──
// A hint for what to draw. The server checks every request against its staff list.

export type ConsoleMe = {
	login: string;
	door: string;
	owner: boolean;
	permissions: string[];
	/** Told to the owner: the server's operator address names someone else. */
	owner_setting_differs: boolean;
};
export const consoleMe = writable<ConsoleMe | null>(null);
export const can = (me: ConsoleMe | null, perm: string): boolean => me?.permissions.includes(perm) ?? false;

export type PermissionArea = { key: string; label: string; actions: string[] };
export const permKey = (area: string, action: string) => `${area}.${action}`;
export const actionWord = (action: string) => action.charAt(0).toUpperCase() + action.slice(1);

/** "customers.view" as "Customers: view". */
export function permWords(areas: PermissionArea[], perm: string): string {
	const [area, action] = perm.split('.');
	return `${areas.find((a) => a.key === area)?.label ?? area}: ${action}`;
}

export type StaffMember = {
	id: number;
	email: string;
	owner: boolean;
	group_id: number;
	overrides: Record<string, boolean>;
	permissions: string[];
};
export type StaffGroup = { id: number; name: string; permissions: string[]; members: number };
type StaffState = { name?: string; group?: string; permissions: string[]; members?: string[] };
export type StaffLogEntry = {
	actor: string;
	action:
		| 'owner_created'
		| 'staff_added'
		| 'staff_changed'
		| 'staff_removed'
		| 'group_created'
		| 'group_changed'
		| 'group_deleted';
	target: string;
	before: StaffState | null;
	after: StaffState | null;
	at: string;
};
export type StaffPage = {
	areas: PermissionArea[];
	staff: StaffMember[];
	groups: StaffGroup[];
	log: StaffLogEntry[];
	you: { login: string; owner: boolean; permissions: string[]; grantable: string[] };
};

export type LogEntry = {
	operator: string;
	organisation: number;
	organisation_name: string;
	user_name: string;
	user_email: string;
	reason: string;
	started_at: string;
	ended_at: string;
	how: 'active' | 'returned' | 'expired';
};

export type Person = ConsoleUser & {
	connected: string[];
	features: { key: string; on: boolean; own: '' | 'on' | 'off' }[];
	password_sign_in: boolean;
};

export type ConsoleAction = {
	operator: string;
	action: string;
	user_name: string;
	user_email: string;
	detail: string;
	before: string;
	after: string;
	at: string;
};

export const actionLabel: Record<string, string> = {
	feature: 'Feature for a person',
	account_feature: 'Feature for an account',
	password_reset: 'Password reset',
	invitation: 'Invitation made',
	invitation_withdrawn: 'Invitation withdrawn',
	account_plan: 'Plan and limits',
	beta_stage: 'Beta signup stage',
	beta_note: 'Beta signup note',
	beta_deleted: 'Beta signup deleted'
};

/** A person as "Name (address)", or the name alone for someone without contact details. */
export const nameAndAddress = (u: { name: string; email: string }) => (u.email ? `${u.name} (${u.email})` : u.name);

export type Customer = Account & {
	people: Person[];
	flags: Flag[];
	account?: FlagAccount;
	log: LogEntry[];
	actions: ConsoleAction[];
	plan?: AccountPlan; // only for staff who may see plans
};

/** What a plan allows. 0 is no limit. */
export type PlanLimits = { active_links: number; calendars: number };

/** One account's plan as the console shows it. */
export type AccountPlan = {
	plan: 'free' | 'pro';
	limits: PlanLimits; // what applies now, the account's own numbers included
	source: 'operator' | 'console' | 'default';
	override: '' | 'free' | 'pro';
	own: { active_links: number | null; calendars: number | null }; // null: the plan's number
	plans: Record<string, PlanLimits>;
	usage: { active_links: number; calendars: number } | null;
	note: string;
	set_by: string;
	set_at: string;
};

export const planLabel = (p: string) => (p === 'pro' ? 'Pro' : 'Free');

/** "3 of 10", or "3 (no limit)". */
export const usageOf = (used: number | undefined, limit: number) =>
	limit > 0 ? `${used ?? '?'} of ${limit}` : `${used ?? '?'} (no limit)`;

/** A time for the page in words ("Sat 5 Dec, 8:09 PM"), or "never". Every use sits beside a label saying what the time is. */
export function when(v: string): string {
	return v ? whenWords(v) : 'never';
}

export function mailLabel(mail: Account['mail']): string {
	if (mail === 'own') return 'its own settings';
	if (mail === 'bookmeet') return 'from BookMeet';
	if (mail === 'none') return 'not sending';
	return 'unknown';
}

/** How a "Sign in as" entry ended, with the time labelled. */
export function logEnding(e: LogEntry): string {
	if (e.how === 'active') return 'In progress';
	if (e.how === 'expired') return `Ran out after an hour: ${when(e.ended_at)}`;
	return `Ended: ${when(e.ended_at)}`;
}
