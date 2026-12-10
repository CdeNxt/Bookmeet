import type { AssistantSettings } from '$lib/api';

/**
 * Whether Telegram can reach this person, from GET /v1/settings/assistant (spec step 4).
 * Telegram is not shared between accounts, so most people have none: never show a switch or
 * a hint that cannot work.
 * - 'off': not set up, or not switched on for this person. Say "Not available yet" or nothing.
 * - 'connect': set up and on, but their own chat is not linked. Offer to connect it.
 * - 'on': linked.
 */
export type TelegramState = 'off' | 'connect' | 'on';

export function telegramState(a: AssistantSettings | null | undefined): TelegramState {
	if (!a || !a.telegram?.configured || !a.telegram?.available) return 'off';
	return a.link?.linked ? 'on' : 'connect';
}

/**
 * How to make or change a personal link, in the words of the Personal links page: only the
 * ways this person really has.
 */
export function howToMakeLinks(o: { linksChat: boolean; hosted: boolean; telegram: TelegramState }): string {
	const ways: string[] = [];
	if (o.linksChat) ways.push('ask here');
	if (o.linksChat || o.hosted || o.telegram === 'off') ways.push('in your AI app (Claude or ChatGPT)');
	if (o.telegram === 'on') ways.push('on Telegram');
	if (o.telegram === 'connect') ways.push('on Telegram once you connect it in Settings → Notifications');
	if (ways.length === 1 && ways[0].startsWith('in ')) return `ask ${ways[0]} connected to BookMeet.`;
	if (!o.linksChat) ways[0] = 'ask ' + ways[0];
	if (ways.length === 1) return ways[0] + '.';
	return ways.slice(0, -1).join(', ') + ' or ' + ways[ways.length - 1] + '.';
}
