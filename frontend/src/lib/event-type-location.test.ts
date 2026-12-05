import { describe, expect, it } from 'vitest';
import { locationValueAfterTypeChange } from './event-type-location';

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
