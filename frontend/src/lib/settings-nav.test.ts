import { afterEach, describe, expect, it } from 'vitest';
import { render, cleanup } from 'vitest-browser-svelte';
import SettingsList from '$lib/components/settings/SettingsList.svelte';
import { SETTINGS, MOVED, visibleSettings } from './settings-nav';
import { trackingValue } from './settings-values';

afterEach(cleanup);

const member = { is_admin: false, is_owner: false, hosted_account: false };
const admin = { is_admin: true, is_owner: false, hosted_account: false };
const owner = { is_admin: true, is_owner: true, hosted_account: false };
const hostedOwner = { is_admin: true, is_owner: true, hosted_account: true };
const hostedMember = { is_admin: false, is_owner: false, hosted_account: true };
const paths = (who: Parameters<typeof visibleSettings>[0], state?: Parameters<typeof visibleSettings>[1]) =>
	visibleSettings(who, state).map((i) => i.path);

// Spec step 5b: one list of sections, in this order, under these headings.
describe('the sections', () => {
	it('are the spec’s, in order, then the platform’s', () => {
		expect(SETTINGS.map((i) => i.path)).toEqual([
			'plan', 'profile', 'notifications', 'calendars', 'apps', 'booking-page', 'assistant', 'tracking',
			'email', 'google', 'zoom', 'storage', 'payments', 'ai', 'feature-flags'
		]);
	});
	it('old addresses name a listed section', () => {
		for (const to of Object.values(MOVED)) {
			expect(SETTINGS.map((i) => `/settings/${i.path}`)).toContain(to);
		}
	});
});

describe('row values', () => {
	it('Tracking says what is on, or Off', () => {
		expect(trackingValue({})).toBe('Off');
		expect(trackingValue({ ga4_measurement_id: ' ', head_html: '' })).toBe('Off');
		expect(trackingValue({ ga4_measurement_id: 'G-1', gtm_container_id: 'GTM-1' })).toBe('Google Analytics, Tag Manager');
		expect(trackingValue({ datalayer_enabled: true, head_html: '<script>' })).toBe('Data layer, own code');
	});
});

describe('which settings a person sees', () => {
	it('a member sees their own account, calendars and apps', () => {
		expect(paths(member)).toEqual(['profile', 'notifications', 'calendars', 'apps']);
	});
	it('a hosted member sees the same', () => {
		expect(paths(hostedMember)).toEqual(['profile', 'notifications', 'calendars', 'apps']);
	});
	it('the owner of their own install sees every section but Plan (nothing to pay for)', () => {
		expect(paths(owner)).toEqual(SETTINGS.map((i) => i.path).filter((p) => p !== 'plan'));
	});
	it('an admin sees the workspace and Assistant, but not feature flags', () => {
		expect(paths(admin)).toContain('booking-page');
		expect(paths(admin)).toContain('assistant');
		expect(paths(admin)).not.toContain('feature-flags');
	});
	it('a hosted account never sees what only the operator sets', () => {
		expect(paths(hostedOwner)).toEqual(['plan', 'profile', 'notifications', 'calendars', 'apps', 'booking-page', 'tracking']);
	});
	it('a hosted admin sees Assistant only while their assistant is active (their one switch is exceptions)', () => {
		expect(paths(hostedOwner, { assistantActive: false })).not.toContain('assistant');
		expect(paths(hostedOwner, {})).not.toContain('assistant');
		expect(paths(hostedOwner, { assistantActive: true })).toContain('assistant');
		expect(paths(hostedMember, { assistantActive: true })).not.toContain('assistant');
	});
});

// Spec steps 5a and 5b: every section a person can use is in the list, one tap away, as a
// real address, so the phone's Back returns to the list; each row shows its value.
describe('the phone settings list', () => {
	for (const [name, who] of Object.entries({ member, admin, owner, hostedOwner })) {
		it(`${name}: one link per visible section, to its own address`, async () => {
			const { container } = await render(SettingsList, { props: { who, base: '/admin' } });
			const links = [...container.querySelectorAll('[data-testid="settings-list"] a')].map((a) => a.getAttribute('href'));
			expect(links).toEqual(visibleSettings(who).map((i) => `/admin/settings/${i.path}`));
		});
	}
	it('each row is tall enough to tap (44px)', async () => {
		const { container } = await render(SettingsList, { props: { who: owner, base: '' } });
		for (const a of container.querySelectorAll('[data-testid="settings-list"] a')) {
			expect(a.getBoundingClientRect().height).toBeGreaterThanOrEqual(44);
		}
	});
	it('a row shows its value when known, else its hint', async () => {
		const { container } = await render(SettingsList, { props: { who: hostedOwner, base: '', values: { plan: 'Free' } } });
		expect(container.querySelector('[data-testid="settings-value-plan"]')?.textContent).toBe('Free');
		expect(container.querySelector('[data-testid="settings-value-calendars"]')?.textContent).toBe(
			SETTINGS.find((i) => i.path === 'calendars')!.hint
		);
	});
});
