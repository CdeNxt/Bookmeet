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

export type LogEntry = {
	operator: string;
	organisation: number;
	organisation_name: string;
	user_email: string;
	started_at: string;
	ended_at: string;
	how: 'active' | 'returned' | 'expired';
};

export type Person = ConsoleUser & {
	connected: string[];
	features: { key: string; on: boolean; own: '' | 'on' | 'off' }[];
	password_sign_in: boolean;
};

export type ConsoleAction = { operator: string; action: string; user_email: string; detail: string; at: string };

export type Customer = Account & {
	people: Person[];
	flags: Flag[];
	account?: FlagAccount;
	log: LogEntry[];
	actions: ConsoleAction[];
};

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
