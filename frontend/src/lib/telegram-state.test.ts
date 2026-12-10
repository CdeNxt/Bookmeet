import { describe, expect, it } from 'vitest';
import { howToMakeLinks, telegramState } from './telegram-state';
import type { AssistantSettings } from './api';

const settings = (configured: boolean, available: boolean, linked: boolean) =>
	({ telegram: { configured, available, bot_username: 'b' }, link: { linked, telegram_name: '' } }) as unknown as AssistantSettings;

describe('telegramState: never a dead switch', () => {
	it('is off when the bot is not set up or Telegram is not on for this person', () => {
		expect(telegramState(null)).toBe('off');
		expect(telegramState(settings(false, true, false))).toBe('off');
		expect(telegramState(settings(true, false, false))).toBe('off');
		expect(telegramState(settings(true, false, true))).toBe('off');
	});
	it('asks to connect when it is set up but this chat is not linked', () => {
		expect(telegramState(settings(true, true, false))).toBe('connect');
	});
	it('is on when linked', () => {
		expect(telegramState(settings(true, true, true))).toBe('on');
	});
});

describe('howToMakeLinks names only the ways this person has', () => {
	it('never says Telegram when Telegram is off', () => {
		for (const hosted of [true, false])
			for (const linksChat of [true, false])
				expect(howToMakeLinks({ hosted, linksChat, telegram: 'off' })).not.toMatch(/Telegram/);
	});
	it('says Telegram when it is on', () => {
		expect(howToMakeLinks({ hosted: false, linksChat: false, telegram: 'on' })).toBe('ask on Telegram.');
		expect(howToMakeLinks({ hosted: true, linksChat: true, telegram: 'on' })).toBe(
			'ask here, in your AI app (Claude or ChatGPT) or on Telegram.'
		);
	});
	it('points to Notifications to connect, a page every account has', () => {
		expect(howToMakeLinks({ hosted: true, linksChat: false, telegram: 'connect' })).toMatch(/Settings → Notifications/);
	});
	it('falls back to the AI app', () => {
		expect(howToMakeLinks({ hosted: true, linksChat: false, telegram: 'off' })).toBe(
			'ask in your AI app (Claude or ChatGPT) connected to BookMeet.'
		);
	});
});
