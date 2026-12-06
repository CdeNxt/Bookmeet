import { describe, expect, it } from 'vitest';
import { locationChoices, locationValueAfterTypeChange, someChoiceNeedsConnecting, type LocationOption } from './event-type-location';

describe('the location field when the kind of place changes', () => {
	const saved = { location_type: 'phone', location_value: '+1 415 555 0100' };

	it('starts empty for a different kind, so a phone number is never sent as a Meet link', () => {
		expect(locationValueAfterTypeChange('google_meet', saved)).toBe('');
		expect(locationValueAfterTypeChange('zoom', saved)).toBe('');
	});

	it('brings the saved value back when the saved kind is chosen again', () => {
		expect(locationValueAfterTypeChange('phone', saved)).toBe('+1 415 555 0100');
	});

	it('is empty for a new meeting type and for a saved kind with no value', () => {
		expect(locationValueAfterTypeChange('google_meet', null)).toBe('');
		expect(locationValueAfterTypeChange('google_meet', { location_type: 'google_meet', location_value: null })).toBe('');
	});
});

describe('the location list shows what works', () => {
	const options: LocationOption[] = [
		{ type: 'google_meet', works: true },
		{ type: 'zoom', works: false, needs: 'connect_zoom' },
		{ type: 'teams', works: false, needs: 'connect_microsoft' },
		{ type: 'phone', works: true },
		{ type: 'link', works: true },
		{ type: 'in_person', works: true },
	];

	it('keeps the server order, Google Meet first', () => {
		expect(locationChoices(options, 'phone').map((c) => c.value)).toEqual([
			'google_meet', 'zoom', 'teams', 'phone', 'link', 'in_person',
		]);
	});

	it('greys a choice that cannot work yet and says what to do', () => {
		const zoom = locationChoices(options, 'phone').find((c) => c.value === 'zoom')!;
		expect(zoom.disabled).toBe(true);
		expect(zoom.hint).toBe('Connect Zoom');
		const teams = locationChoices(options, 'phone').find((c) => c.value === 'teams')!;
		expect(teams.hint).toBe('Connect Microsoft');
		expect(locationChoices(options, 'phone').find((c) => c.value === 'google_meet')!.disabled).toBe(false);
	});

	it('says "Not available yet" where there is nothing to connect', () => {
		const opts = options.map((o) => (o.type === 'zoom' ? { ...o, needs: 'not_available' } : o));
		expect(locationChoices(opts, 'phone').find((c) => c.value === 'zoom')!.hint).toBe('Not available yet');
		expect(someChoiceNeedsConnecting([{ type: 'zoom', works: false, needs: 'not_available' }], 'phone')).toBe(false);
	});

	it('never greys the location the meeting type is saved with', () => {
		const zoom = locationChoices(options, 'zoom').find((c) => c.value === 'zoom')!;
		expect(zoom.disabled).toBe(false);
		expect(zoom.hint).toBe('');
	});

	it('names a saved location that is no longer in the list, and only then', () => {
		expect(locationChoices(options, 'livekit').at(-1)).toMatchObject({ value: 'livekit', disabled: false });
		expect(locationChoices(options, 'phone').some((c) => c.value === 'livekit')).toBe(false);
	});

	it('offers everything until the server list arrives', () => {
		expect(locationChoices(undefined, 'link').every((c) => !c.disabled)).toBe(true);
		expect(someChoiceNeedsConnecting(options, 'phone')).toBe(true);
	});
});
