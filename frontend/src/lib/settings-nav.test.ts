import { afterEach, describe, expect, it } from 'vitest';
import { render, cleanup } from 'vitest-browser-svelte';
import SettingsList from '$lib/components/settings/SettingsList.svelte';
import { SETTINGS, visibleSettings } from './settings-nav';

afterEach(cleanup);

const member = { is_admin: false, is_owner: false, hosted_account: false };
const admin = { is_admin: true, is_owner: false, hosted_account: false };
const owner = { is_admin: true, is_owner: true, hosted_account: false };
const hostedOwner = { is_admin: true, is_owner: true, hosted_account: true };

describe('which settings a person sees', () => {
	it('a member sees only their own account', () => {
		expect(visibleSettings(member).map((i) => i.path)).toEqual(['profile', 'notifications']);
	});
	it('the owner of their own install sees every section but Plan (nothing to pay for)', () => {
		expect(visibleSettings(owner).map((i) => i.path)).toEqual(SETTINGS.map((i) => i.path).filter((p) => p !== 'plan'));
	});
	it('an admin sees the workspace but not feature flags', () => {
		const paths = visibleSettings(admin).map((i) => i.path);
		expect(paths).toContain('branding');
		expect(paths).not.toContain('feature-flags');
	});
	it('a hosted account never sees what only the operator sets', () => {
		expect(visibleSettings(hostedOwner).map((i) => i.path)).toEqual(['profile', 'notifications', 'plan', 'branding', 'tracking']);
	});
});

// Spec step 5a: every section a person can use is in the list, one tap away, as a real
// address, so the phone's Back returns to the list.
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
});
