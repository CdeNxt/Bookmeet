// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.
// What each row of the phone's settings list says under its label (spec step 5b): the
// section's current value where one is cheap to know, else its hint. Every read is best
// effort: a failed one leaves that row on its hint, and nothing here is needed to open a page.
import { api, type AssistantSettings } from '$lib/api';
import type { BillingView } from '$lib/billing';
import type { SettingsItem, SettingsState } from '$lib/settings-nav';

type Me = { name?: string; iana_timezone?: string };

/** What tracking is on, in a few words: "Google Analytics, Tag Manager", or "Off". */
export function trackingValue(t: { ga4_measurement_id?: string; gtm_container_id?: string; datalayer_enabled?: boolean; head_html?: string }): string {
	const on = [
		t.ga4_measurement_id?.trim() ? 'Google Analytics' : '',
		t.gtm_container_id?.trim() ? 'Tag Manager' : '',
		t.datalayer_enabled ? 'data layer' : '',
		t.head_html?.trim() ? 'own code' : ''
	].filter(Boolean);
	if (!on.length) return 'Off';
	const s = on.join(', ');
	return s[0].toUpperCase() + s.slice(1);
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

async function get<T>(path: string): Promise<T | null> {
	try {
		return await api.get<T>(path);
	} catch {
		return null;
	}
}

/** The assistant's state, which also decides whether a hosted admin's menu has Assistant. */
export async function loadAssistant(): Promise<AssistantSettings | null> {
	return get<AssistantSettings>('/v1/settings/assistant');
}

export function stateFrom(a: AssistantSettings | null): SettingsState {
	return { assistantActive: a ? a.active : undefined };
}

/** Values for the visible rows only, so nobody's list asks for what they may not read. */
export async function loadSettingsValues(items: SettingsItem[], who: Me | null, assistant: AssistantSettings | null): Promise<Record<string, string>> {
	const want = new Set(items.map((i) => i.path));
	const out: Record<string, string> = {};
	const jobs: Promise<void>[] = [];

	if (want.has('profile') && who?.name) {
		out.profile = who.iana_timezone ? `${who.name} · ${who.iana_timezone.replace(/_/g, ' ')}` : who.name;
	}
	if (want.has('plan')) {
		jobs.push(get<BillingView>('/v1/billing').then((v) => {
			if (v) out.plan = v.plan === 'pro' ? 'Pro' : 'Free';
		}));
	}
	if (want.has('calendars')) {
		jobs.push(get<{ connections?: unknown[] }>('/v1/calendar/status').then((s) => {
			if (s) out.calendars = s.connections?.length ? plural(s.connections.length, 'calendar account', 'calendar accounts') : 'None connected';
		}));
	}
	if (want.has('apps')) {
		jobs.push(get<{ items?: unknown[] }>('/v1/oauth/connections').then((r) => {
			if (!r) return;
			const n = r.items?.length ?? 0;
			const telegram = assistant?.link.linked ? 'Telegram' : '';
			const apps = n ? plural(n, 'AI app', 'AI apps') : '';
			out.apps = [apps, telegram].filter(Boolean).join(', ') || 'None connected';
		}));
	}
	if (want.has('booking-page')) {
		jobs.push(get<{ business_name?: string }>('/v1/settings/branding').then((b) => {
			if (b) out['booking-page'] = b.business_name?.trim() || 'No name set';
		}));
	}
	if (want.has('tracking')) {
		type Tracking = { ga4_measurement_id?: string; gtm_container_id?: string; datalayer_enabled?: boolean; head_html?: string };
		jobs.push(get<Tracking>('/v1/settings/tracking').then((t) => {
			if (t) out.tracking = trackingValue(t);
		}));
	}
	if (want.has('assistant') && assistant) {
		out.assistant = assistant.active ? 'On' : assistant.enabled ? 'On, not ready' : 'Off';
	}
	if (want.has('notifications') && assistant) {
		out.notifications = assistant.link.linked ? 'Email and Telegram' : 'Email';
	}
	await Promise.all(jobs);
	return out;
}
