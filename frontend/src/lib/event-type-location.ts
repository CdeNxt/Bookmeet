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
