// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.
// The settings sections, in one place (spec step 5b): the laptop's side column, the phone's
// list, the browser test and the server test (internal/orgs/settings_sections_test.go) all
// read settings-sections.json, so a section added there appears everywhere and is checked.
import data from './settings-sections.json';

export type SettingsItem = {
	section: string;
	path: string; // under /settings, without the base
	label: string;
	hint: string; // one short line under the label in the phone list, until its value is known
	who: 'everyone' | 'admin' | 'owner';
	hosted: 'any' | 'only' | 'never';
	plan: 'free' | 'partly-pro';
	when?: 'assistant-switch';
	api: string[];
};

export const SETTINGS: SettingsItem[] = data.sections as SettingsItem[];

/** Old settings addresses, and where they live now. Each old page sends people on, query
 *  kept, so sign-in returns from Google, Microsoft, Zoom and Gmail still land. */
export const MOVED: Record<string, string> = {
	'/calendar': '/settings/calendars',
	'/connections': '/settings/apps',
	'/settings/branding': '/settings/booking-page'
};

export type Who = { is_admin?: boolean; is_owner?: boolean; hosted_account?: boolean } | null | undefined;

/** What the menu needs to know beyond the person. Unknown (not loaded yet) hides rows that
 *  depend on it, so a row never appears that leads to a page with nothing to use. */
export type SettingsState = { assistantActive?: boolean };

function hasSwitch(who: Who, state: SettingsState | undefined): boolean {
	// The assistant row is there only for someone with a switch on it: an admin of their own
	// install has the on switch; a hosted admin only the exceptions switch, and only once
	// BookMeet's assistant is active for their account.
	if (!who?.is_admin) return false;
	if (!who.hosted_account) return true;
	return state?.assistantActive === true;
}

/** The sections this person may open, in menu order. */
export function visibleSettings(who: Who, state?: SettingsState): SettingsItem[] {
	return SETTINGS.filter((i) => {
		if (i.who === 'admin' && !who?.is_admin) return false;
		if (i.who === 'owner' && !who?.is_owner) return false;
		if (i.hosted === 'never' && who?.hosted_account) return false;
		if (i.hosted === 'only' && !who?.hosted_account) return false;
		if (i.when === 'assistant-switch' && !hasSwitch(who, state)) return false;
		return true;
	});
}

/** The visible sections grouped by heading, in order. */
export function groupedSettings(who: Who, state?: SettingsState): { section: string; items: SettingsItem[] }[] {
	const out: { section: string; items: SettingsItem[] }[] = [];
	for (const i of visibleSettings(who, state)) {
		const last = out[out.length - 1];
		if (last?.section === i.section) last.items.push(i);
		else out.push({ section: i.section, items: [i] });
	}
	return out;
}
