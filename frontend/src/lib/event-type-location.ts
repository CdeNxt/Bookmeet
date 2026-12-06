// What the location field holds after the kind of place changes on a meeting type.
//
// What was typed for one kind never fits another (a phone number is not a Meet link), so a
// different kind starts empty instead of carrying the old value over and failing the save.
// Going back to the kind that is saved brings its saved value back.
export function locationValueAfterTypeChange(
	next: string,
	saved: { location_type: string; location_value?: string | null } | null
): string {
	return saved && next === saved.location_type ? (saved.location_value ?? '') : '';
}

// One choice in a meeting type's location list, as the server sends it
// (internal/handler/location_options.go): whether BookMeet can make it work for the meeting
// type's owner as things stand, and if not, what is missing.
export type LocationOption = { type: string; works: boolean; needs?: string };

export type LocationChoice = { value: string; label: string; disabled: boolean; hint: string };

export const LOCATION_LABELS: Record<string, string> = {
	google_meet: 'Google Meet',
	zoom: 'Zoom',
	teams: 'Microsoft Teams',
	phone: 'Phone call',
	link: 'Video link',
	in_person: 'In person',
	// Not offered (docs/parked/built-in-video.md); named only on a meeting type that has it.
	livekit: 'BookMeet video (no longer offered)',
	custom_video: 'Video link',
};

const NEEDS_HINT: Record<string, string> = {
	connect_google: 'Connect Google Calendar',
	connect_microsoft: 'Connect Microsoft',
	connect_zoom: 'Connect Zoom',
	not_available: 'Not available yet',
};

// Used until the server's list arrives, and for a server that sends none.
const FALLBACK: LocationOption[] = ['google_meet', 'zoom', 'teams', 'phone', 'link', 'in_person'].map(
	(type) => ({ type, works: true })
);

// The location list for the picker (spec E4). A choice that can't work yet is greyed and
// says what to do; it can't be picked. The one the meeting type is saved with is never
// greyed, so a type that has a pasted Zoom link, say, can still be opened and saved.
export function locationChoices(options: LocationOption[] | undefined | null, savedType: string | undefined): LocationChoice[] {
	const list = options && options.length > 0 ? options : FALLBACK;
	const choices = list.map((o) => {
		const blocked = !o.works && o.type !== savedType;
		return {
			value: o.type,
			label: LOCATION_LABELS[o.type] ?? o.type,
			disabled: blocked,
			hint: blocked ? (NEEDS_HINT[o.needs ?? ''] ?? 'Not available yet') : '',
		};
	});
	if (savedType && !choices.some((c) => c.value === savedType)) {
		choices.push({ value: savedType, label: LOCATION_LABELS[savedType] ?? savedType, disabled: false, hint: '' });
	}
	return choices;
}

// True when a greyed choice can be put right on the Calendar page.
export function someChoiceNeedsConnecting(options: LocationOption[] | undefined | null, savedType: string | undefined): boolean {
	return (options ?? []).some((o) => !o.works && o.type !== savedType && (o.needs ?? '').startsWith('connect_'));
}
