import { describe, test, expect, afterEach } from 'vitest';
import { render, cleanup } from 'vitest-browser-svelte';
import BetaInviteButton from './beta-invite-button.svelte';
import betaPage from '../../routes/console/beta/+page.svelte?raw';

// Invite on the console's beta queue, in a real browser. A link still waiting may already
// be in the person's inbox, so replacing it is a quiet button that asks first.

afterEach(() => cleanup());

// The main button is the filled one; a quiet one is outlined.
const primary = (el: Element) => el.classList.contains('bg-primary');

describe('the beta queue uses this button', () => {
	test('the page mounts it and has no Invite button of its own', () => {
		expect(betaPage).toContain("from '$lib/components/beta-invite-button.svelte'");
		expect(betaPage).toContain('<BetaInviteButton');
		expect(betaPage).not.toMatch(/'New link' : 'Invite'/);
	});
});

describe('inviting from the beta queue', () => {
	test('never invited: Invite is the main button and invites at once', async () => {
		let invited = 0;
		const screen = await render(BetaInviteButton, { name: 'Robin', invitation: null, oninvite: () => invited++ });
		const button = screen.getByRole('button', { name: 'Invite' });
		expect(primary(button.element())).toBe(true);
		await button.click();
		expect(invited).toBe(1);
	});

	for (const status of ['expired', 'withdrawn']) {
		test(`a link ${status}: New link is the main button and makes one at once`, async () => {
			let invited = 0;
			const screen = await render(BetaInviteButton, { name: 'Robin', invitation: { status }, oninvite: () => invited++ });
			const button = screen.getByRole('button', { name: 'New link' });
			expect(primary(button.element())).toBe(true);
			await button.click();
			expect(invited).toBe(1);
		});
	}

	test('a link still waiting: a quiet New link that asks first; Keep it changes nothing', async () => {
		let invited = 0;
		const screen = await render(BetaInviteButton, {
			name: 'Robin',
			invitation: { status: 'waiting' },
			oninvite: () => invited++
		});
		const button = screen.getByRole('button', { name: 'New link' });
		expect(primary(button.element())).toBe(false);
		await button.click();
		await expect.element(screen.getByText('Make a new link for Robin?')).toBeVisible();
		await expect.element(screen.getByText('The link you already sent will stop working.')).toBeVisible();
		expect(invited).toBe(0);
		await screen.getByRole('button', { name: 'Keep it' }).click();
		await expect.element(screen.getByText('Make a new link for Robin?')).not.toBeInTheDocument();
		expect(invited).toBe(0);

		await button.click();
		await screen.getByRole('button', { name: 'Make new link' }).click();
		expect(invited).toBe(1);
	});
});
