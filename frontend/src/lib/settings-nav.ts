// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.
// The settings sections, in one place: the laptop's side column and the phone's list both
// read this, so a section added here appears in both (spec step 5a).

export type SettingsItem = {
	section: string;
	path: string; // under /settings, without the base
	label: string;
	hint: string; // one short line under the label in the phone list
	adminOnly?: boolean;
	ownerOnly?: boolean;
	notHosted?: boolean;
	hostedOnly?: boolean; // only an account on the shared service has a plan to pay for
};

export const SETTINGS: SettingsItem[] = [
	{ section: 'Your account', path: 'profile', label: 'Profile', hint: 'Name, photo, time zone, booking page address' },
	{ section: 'Your account', path: 'notifications', label: 'Notifications', hint: 'What you and your guests are told' },
	{ section: 'Workspace', path: 'plan', label: 'Plan', hint: 'Free or Pro, and billing', adminOnly: true, hostedOnly: true },
	{ section: 'Workspace', path: 'branding', label: 'Branding', hint: 'Logo, colours, booking page words', adminOnly: true },
	{ section: 'Workspace', path: 'email', label: 'Email', hint: 'How BookMeet sends email', adminOnly: true, notHosted: true },
	{ section: 'Workspace', path: 'google', label: 'Google OAuth', hint: 'Your own Google app', adminOnly: true, notHosted: true },
	{ section: 'Workspace', path: 'zoom', label: 'Zoom', hint: 'Zoom app for meeting links', adminOnly: true, notHosted: true },
	// No 'Video' entry: BookMeet's own video is not offered (docs/parked/built-in-video.md).
	// The page is still at /settings/video and says so.
	{ section: 'Workspace', path: 'storage', label: 'Storage', hint: 'Where recordings are kept', adminOnly: true, notHosted: true },
	{ section: 'Workspace', path: 'payments', label: 'Payments', hint: 'Take payment when someone books', adminOnly: true, notHosted: true },
	{ section: 'Workspace', path: 'ai', label: 'AI', hint: 'AI model and assistant', adminOnly: true, notHosted: true },
	{ section: 'Workspace', path: 'tracking', label: 'Tracking', hint: 'Analytics on your booking pages', adminOnly: true },
	{ section: 'Workspace', path: 'feature-flags', label: 'Feature flags', hint: 'Turn features on or off', ownerOnly: true, notHosted: true }
];

type Who = { is_admin?: boolean; is_owner?: boolean; hosted_account?: boolean } | null | undefined;

/** The sections this person may open, in menu order. */
export function visibleSettings(who: Who): SettingsItem[] {
	return SETTINGS.filter(
		(i) => (!i.adminOnly || !!who?.is_admin) && (!i.ownerOnly || !!who?.is_owner) && (!i.notHosted || !who?.hosted_account) && (!i.hostedOnly || !!who?.hosted_account)
	);
}

/** The visible sections grouped by heading, in order. */
export function groupedSettings(who: Who): { section: string; items: SettingsItem[] }[] {
	const out: { section: string; items: SettingsItem[] }[] = [];
	for (const i of visibleSettings(who)) {
		const last = out[out.length - 1];
		if (last?.section === i.section) last.items.push(i);
		else out.push({ section: i.section, items: [i] });
	}
	return out;
}
