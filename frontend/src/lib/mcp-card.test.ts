import { describe, test, expect, afterEach } from 'vitest';
import cardSource from '../../../internal/handler/assets/mcp-card.html?raw';

// BookMeet's card for Claude and ChatGPT (internal/handler/assets/mcp-card.html), in a real
// browser, with this page as the app. In the real apps (1.55.0) the card was never told
// which tool ran, and several results came out as the blank "Your assistant has the
// details" card. Here the app tells it nothing either: the card must draw every result
// from the result's own _meta, or, failing that, from what the result holds.

const blank = 'Your assistant has the details';

const offer = {
	owner_timezone: 'America/Los_Angeles',
	today: '2026-12-07',
	meeting: '1hr Meeting',
	duration_minutes: 60,
	windows: [
		{ date: '2026-12-14', from: '14:00', to: '16:00', start: '2026-12-14T14:00:00-08:00', end: '2026-12-14T16:00:00-08:00', text: 'Mon 14 Dec, 2:00 PM to 4:00 PM', verdict: 'open', times_offered: 2 }
	],
	times_offered: 2,
	can_create: false,
	needs_owner_approval: false,
	place_options: ['Equator Coffees, 2 Miller Ave, Mill Valley', 'Equator Coffees, 244 CA-1, Mill Valley'],
	can_have_place: true,
	event_type: 'hour',
	guest_name: 'Alex',
	place_query: 'Equator Coffee Mill Valley',
	owner_note: 'Pick the place for this meeting.'
};
const brief = {
	link_id: 'l1',
	guest_name: 'Alex',
	meeting: '1hr Meeting',
	status: 'open',
	status_text: 'Not opened yet',
	usable: true,
	windows: [{ date: '2026-12-14', from: '14:00', to: '16:00', text: 'Mon 14 Dec, 2:00 PM to 4:00 PM' }],
	expires: { at: '2026-12-21T00:00:00Z', text: 'Mon 21 Dec' }
};

// Each result as its tool returns it, and words its card must show.
const results: { tool: string; result: object; shows: string }[] = [
	{ tool: 'create_personal_link', result: { link_id: '', url: '', message_to_send: '', expires: {}, offer }, shows: 'Equator Coffees, 244 CA-1' },
	{
		tool: 'create_personal_link',
		result: { link_id: 'l1', url: 'https://bookmeet.date/i/abc', message_to_send: 'Hi', expires: brief.expires, offer: { ...offer, can_create: true, place: offer.place_options[0], place_options: [] } },
		shows: 'Link ready for Alex'
	},
	{ tool: 'check_personal_link_offer', result: offer, shows: 'Personal link for Alex' },
	{ tool: 'list_personal_links', result: { owner_timezone: 'America/Los_Angeles', now: {}, links: [brief], total: 1 }, shows: 'Alex' },
	{ tool: 'get_personal_link', result: { ...brief, owner_timezone: 'America/Los_Angeles', url: 'https://bookmeet.date/i/abc' }, shows: 'Alex' },
	{ tool: 'cancel_personal_link', result: { link_id: 'l1', guest_name: 'Alex', status: 'cancelled', status_text: 'Cancelled' }, shows: 'Link cancelled' }
];

let frame: HTMLIFrameElement | null = null;
afterEach(() => {
	frame?.remove();
	frame = null;
});

// open loads the card as an app would and answers its start-up with no tool named.
async function open(): Promise<HTMLIFrameElement> {
	const f = document.createElement('iframe');
	f.style.width = '420px';
	f.style.height = '900px';
	const ready = new Promise<void>((resolve) => {
		window.addEventListener('message', function onMsg(e) {
			const m = e.data;
			if (e.source !== f.contentWindow || !m || m.jsonrpc !== '2.0') return;
			if (m.method === 'ui/initialize') f.contentWindow!.postMessage({ jsonrpc: '2.0', id: m.id, result: { hostContext: {} } }, '*');
			if (m.method === 'ui/notifications/initialized') {
				window.removeEventListener('message', onMsg);
				resolve();
			}
		});
	});
	f.srcdoc = cardSource;
	document.body.appendChild(f);
	await ready;
	frame = f;
	return f;
}

async function shown(f: HTMLIFrameElement, params: object): Promise<string> {
	f.contentWindow!.postMessage({ jsonrpc: '2.0', method: 'ui/notifications/tool-result', params }, '*');
	await new Promise((r) => setTimeout(r, 50));
	return f.contentDocument!.body.innerText;
}

describe('the card, when the app does not say which tool ran', () => {
	for (const r of results) {
		test(`${r.tool} with its name in _meta`, async () => {
			const text = await shown(await open(), { structuredContent: r.result, _meta: { 'bookmeet/tool': r.tool } });
			expect(text).not.toContain(blank);
			expect(text).toContain(r.shows);
		});
		test(`${r.tool} from what it holds alone`, async () => {
			const text = await shown(await open(), { structuredContent: r.result });
			expect(text).not.toContain(blank);
			expect(text).toContain(r.shows);
		});
	}

	test('the offer starts from what was asked, not from arguments the app never sent', async () => {
		const f = await open();
		const text = await shown(f, { structuredContent: offer, _meta: { 'bookmeet/tool': 'check_personal_link_offer' } });
		expect(text).toContain('1hr Meeting · 60 min');
		expect(f.contentDocument!.getElementById('guest-name')).toBeNull(); // Alex is known
	});
});
