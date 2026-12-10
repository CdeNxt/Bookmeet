// Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md.
import { consoleHeaders } from './console-door';

export type User = {
	booking_accent: string;
	/** Where you travel from for in-person meetings when no earlier meeting gives a start point. */
	home_address?: string;
	handle?: string;
	id: string;
	email: string;
	name: string;
	timezone: string;
	time_format: '12h' | '24h';
	week_start: number; // 0=Sunday, 1=Monday
	date_format: 'dmy' | 'mdy' | 'ymd';
	avatar_url?: string;
	is_admin: boolean;
	is_owner: boolean;
	role: 'owner' | 'admin' | 'member';
	notify_confirmation: boolean;
	notify_cancellation: boolean;
	notify_reschedule: boolean;
	notify_reminder: boolean;
	notify_host_booking: boolean;
	notify_host_cancel: boolean;
	notify_host_reschedule: boolean;
	notify_link_empty?: boolean; // Telegram: a personal link has no times left (default on)
	notify_link_ran_out?: boolean; // Telegram: a personal link ran out without a booking (default off)
	/** Set while the service operator is signed in as this person ("Sign in as"). */
	support?: { by: string; organisation: string };
	/** True for an account on the shared service: what only the BookMeet operator sets is left out. */
	hosted_account?: boolean;
	/** True when the chat on the Personal links page is switched on for this person. */
	links_chat?: boolean;
};

export type EventType = {
	/** Lower first on public person/team pages; ties sort by name, then slug. */
	display_order: number;
	allow_phone_call: boolean;
	allow_in_person: boolean;
	in_person_video: boolean;
	id: string;
	slug: string;
	name: string;
	description?: string;
	duration_minutes: number;
	// How often a booking can START, independent of how long it runs. Defaults to the
	// duration on create; editable so a 45-minute meeting can still be offered on the hour.
	slot_interval_minutes: number;
	is_active: boolean;
	is_public: boolean;
	/** Show already-booked times struck through on the booking page instead of hiding
	 *  them. Off by default: the slots endpoint is public, so this makes the host's
	 *  booked hours visible to anyone with the link. */
	show_taken_slots: boolean;
	/** Who sends the booker's calendar invite. 'calendar': each host's connected calendar,
	 *  from the host's own address. 'calnode': Bookmeet's own invite, from the email sender
	 *  in Settings → Email, so no host's personal address reaches the booker. 'none': no
	 *  invite from either; the hosts' events are guestless, for integrations that send their own. */
	invite_delivery: 'calendar' | 'calnode' | 'none';
	/** Whether Bookmeet can currently send invites (a sender and working email). Only
	 *  returned on the single event type GET. */
	invite_sender_ready?: boolean;
	location_type: string;
	location_value?: string;
	/** The location list for this meeting type's owner and which choices can work for
	 *  them. Only returned on the single event type GET. */
	location_options?: import('./event-type-location').LocationOption[];
	buffer_before_minutes: number;
	buffer_after_minutes: number;
	/** Extra time reserved only for in-person bookings, on top of the basic buffers. */
	in_person_before_minutes: number;
	in_person_after_minutes: number;
	/** Fixed travel time to the venue, added before an in-person meeting. */
	fixed_drive_minutes: number;
	/** 'fixed' uses fixed_drive_minutes; 'google' estimates each trip with Google Maps and uses fixed_drive_minutes as the fallback. */
	travel_mode: 'fixed' | 'google';
	min_notice_minutes: number;
	max_future_days: number;
	max_active_bookings: number;
	price_cents: number; // 0 = free
	currency: string;    // ISO 4217, lowercase (e.g. "usd")
	created_at: string;
	subj_confirmation?: string;
	subj_cancellation?: string;
	subj_reschedule?: string;
	subj_reminder?: string;
	msg_confirmation?: string;
	msg_cancellation?: string;
	msg_reschedule?: string;
	msg_reminder?: string;
	/** Overrides the conversational assistant's opening chat line; unset = built-in translated default. */
	msg_greeting?: string;
	reminders: number[]; // hours_before values
	routing_mode: 'fixed' | 'round_robin' | 'collective';
	rr_strategy: 'even' | 'soonest' | 'priority';
	/** True when archived — hidden from the default list, is_active forced off. Reversible. */
	archived?: boolean;
	/** True if the current user owns this event type; false if they host it, or are an admin viewing someone else's. */
	owned?: boolean;
	/** True if the current user may edit it (the owner, or any admin); false = read-only host. */
	can_edit?: boolean;
	/** The user the event type belongs to; its availability and calendar/Zoom connections are theirs. */
	owner_id?: string;
	/** Owner identity, returned when the viewer is not the owner. */
	owner_name?: string;
	owner_email?: string;
};

export type EventTypeHost = {
	user_id: string;
	name: string;
	email: string;
	avatar_url?: string;
	role: 'required' | 'rotation' | 'optional';
	priority: number;
	archived: boolean;
};

export type Question = {
	id: string;
	event_type_id: string;
	label: string;
	type: 'text' | 'select' | 'checkbox';
	options?: string[];
	required: boolean;
	position: number;
};

export type Booking = {
	id: string;
	event_type_slug: string;
	/** The meeting type's name; list views only. */
	event_type_name?: string;
	start_at: string;
	end_at: string;
	/** 'confirmed' or 'cancelled' today; the page treats any other word as not cancelled. */
	status: string;
	/** Where the booking stands, decided by the server: the chip it is listed under. */
	group?: 'upcoming' | 'past' | 'cancelled';
	attendees: { name: string; email: string }[];
	created_at: string;
	physical_location?: string;
	location_value?: string;
	/** Payment fields — present only for paid bookings (omitted when free). */
	payment_status?: 'pending' | 'paid' | 'refunded';
	amount_paid_cents?: number;
	amount_paid_currency?: string;
	/** The booker's RSVP to a Bookmeet-sent invite; absent until an answer arrives. */
	rsvp_status?: 'accepted' | 'declined' | 'tentative';
	/** Who sent the booker's calendar invite, fixed when the booking was made. */
	invite_delivery?: 'calendar' | 'calnode' | 'none';
};

export type APIKey = {
	id: string;
	name: string;
	created_at: string;
	last_used_at?: string;
};

export type OAuthConnection = {
	id: string;
	client_name: string;
	created_at: string;
	last_used_at?: string;
	expires_at: string;
};

export type Webhook = {
	id: string;
	url: string;
	events: string[];
	fields?: string[];
	is_active: boolean;
	created_at: string;
};

export type WebhookDelivery = {
	id: string;
	webhook_id: string;
	event: string;
	status: string;
	booking_id?: string;
	response_status?: number;
	attempt_count: number;
	last_attempted_at?: string;
};

export type CalendarConnection = {
	id: string;
	provider: string;
	account_email: string;
	is_destination: boolean;
	check_conflicts: boolean;
};

export type CalendarPick = {
	id: string;
	name: string;
	primary: boolean;
	writable: boolean; // false for a read-only shared calendar: valid for conflicts, not as a write target
	check_conflicts: boolean;
	is_destination: boolean;
};

export type CalendarStatus = {
	connected: boolean;
	configured?: boolean;
	calendar_id?: string;
	provider?: string;    // destination provider name, when connected
	providers?: string[]; // configured providers available to connect
	connections?: CalendarConnection[]; // all connected calendars (many checked, one destination)
	unconfigured_providers?: string[]; // providers Bookmeet supports but this instance has no credentials for
	limit_reached?: string; // set when the account's plan has no room for another calendar account: the sentence to show
};

export type EmailSettings = {
	smtp_host: string;
	smtp_port: string;
	smtp_user: string;
	smtp_pass_set: boolean; // true when a password is stored; never returned directly
	smtp_tls: boolean;
	smtp_starttls: boolean;
	email_from: string;
	email_from_name: string;
	resend_api_key_set: boolean; // true when a key is stored; never returned directly
	// Which path mail actually goes out over. "SMTP fields are filled in" and "mail is
	// being delivered over SMTP" can differ, so the server reports the live answer.
	transport: 'none' | 'smtp' | 'resend_api';
	enabled: boolean;
	/** RSVP tracking for invites Bookmeet sends: the Resend inbound address RSVPs are routed
	 *  through (e.g. rsvp@reply.example.com). */
	rsvp_address: string;
	resend_webhook_secret_set: boolean; // never returned directly
	/** True when address, webhook secret and Resend API key are all present. */
	rsvp_tracking: boolean;
	/** Where Resend must deliver email.received: this instance's BASE_URL + the inbound path. */
	rsvp_webhook_url: string;
};

export type GoogleSettings = {
	client_id: string;
	client_secret_set: boolean;
	configured: boolean;
	/** Identity host the server builds OAuth redirect URIs from. */
	base_url: string;
};

export type ZoomSettings = {
	client_id: string;
	client_secret_set: boolean;
	configured: boolean;
	/** Exact redirect URI to register in the Zoom Marketplace app. */
	redirect_uri: string;
};

export type ZoomStatus = {
	configured: boolean; // a Zoom app is set up for the instance
	connected: boolean;  // the current host has connected their Zoom account
};

export type StripeSettings = {
	publishable_key: string;
	secret_key_set: boolean;
	webhook_secret_set: boolean;
	configured: boolean; // can take a payment AND verify the confirming webhook
	/** The endpoint to register in the Stripe dashboard. */
	webhook_url: string;
};

/** Personal booking assistant: the switch, its Telegram bot, and the signed-in user's chat link. */
export type AssistantSettings = {
	enabled: boolean;
	/** may the assistant offer exceptions to the owner's availability (it still asks each time). */
	exceptions: boolean;
	/** true when it can actually work: switched on, a bot connected, and the AI model live. */
	active: boolean;
	ai_active: boolean;
	email_ready: boolean;
	/** available: Telegram is switched on for the signed-in user (feature flag). */
	telegram: { configured: boolean; bot_username: string; available: boolean };
	link: { linked: boolean; telegram_name: string };
};

/** One personal booking link the assistant made for a named guest. */
export type PersonalLink = {
	id: string;
	guest_name: string;
	guest_email: string;
	guest_phone: string;
	event_type_name: string;
	/** How long the meeting is; absent when the guest may pick any meeting type. */
	duration_minutes?: number;
	topic: string;
	place: string;
	/** The time slots offered. outside_hours: some of the slot is outside the owner's hours as they are now. */
	windows: { start: string; end: string; outside_hours?: boolean }[];
	/** open, proposed, followup, booked, expired, cancelled or replaced. The card's pill: linkPill. */
	status: string;
	/** the guest can still use it, so it can be copied and cancelled. */
	active: boolean;
	outside_availability: boolean;
	/** At least one offered time slot is outside the owner's hours. The amber tag on a card that is not booked. */
	outside_hours: boolean;
	booking_id?: string;
	booked_start?: string;
	/** The booking made through the link: its end, when the guest booked it, who booked. */
	booked_end?: string;
	booked_at?: string;
	booked_by_name?: string;
	booked_by_email?: string;
	/** The booked meeting type, which Reschedule looks times up by. */
	booked_event_type_slug?: string;
	/** The booked meeting itself is outside the owner's hours. The amber tag on a booked card. */
	booked_outside_hours?: boolean;
	last_opened_at?: string;
	expires_at: string;
	created_at: string;
};

export type LLMSettings = {
	enabled: boolean;
	endpoint: string;
	model: string;
	api_key_set: boolean;
	configured: boolean;
	/** true when a live client is active (enabled + configured). */
	active: boolean;
	/** admin "additional instructions" appended to the base prompt. */
	extra_instructions: string;
	/** read-only, code-owned base system prompt (not editable). */
	base_prompt: string;
};

export type TeamMember = {
	id: string;
	email: string;
	name: string;
	handle?: string;
	timezone: string;
	is_admin: boolean;
	is_owner: boolean;
	role: 'owner' | 'admin' | 'member';
	email_login: boolean;
	provider?: string;
	avatar_url?: string;
	created_at: string;
	archived: boolean;
	archived_at?: string;
	archived_by?: string;
	archived_by_name?: string;
	teams: { id: string; name: string }[];
};

export type Team = {
	id: string;
	name: string;
	slug: string;
	created_at: string;
	member_count: number;
	members?: TeamMemberRef[];
};

export type TeamMemberRef = {
	id: string;
	name: string;
	email: string;
	avatar_url?: string;
	routing_priority: number;
	archived: boolean;
};

export type UpcomingBooking = {
	id: string;
	start_at: string;
	end_at: string;
	event_type_name: string;
	event_type_slug: string;
	attendee_name: string;
	attendee_email: string;
};

export type Invite = {
	id: string;
	email: string;
	expires_at: string;
	created_by: string;
};

export type AvailabilityRule = {
	id: string;
	event_type_id: string | null;
	day_of_week: number;
	start_time: string;
	end_time: string;
};

export type AvailabilityOverride = {
	id: string;
	date: string;
	is_available: boolean;
	reason: 'day_off' | 'out_of_office' | 'custom_hours';
	start_time: string | null;
	end_time: string | null;
	/** Set on per-date rows that belong to a multi-day out-of-office span. */
	group_id?: string;
};

async function apiFetch<T>(path: string, opts: RequestInit = {}): Promise<T> {
	const res = await fetch(path, {
		credentials: 'same-origin',
		headers: {
			...(opts.body && typeof opts.body === 'string'
				? { 'Content-Type': 'application/json' }
				: {}),
			...consoleHeaders,
			...((opts.headers as Record<string, string>) ?? {})
		},
		...opts
	});

	if (res.status === 401) {
		window.location.href = '/admin/login';
		throw new Error('unauthenticated');
	}

	if (res.status === 204) return null as T;

	const data = await res.json().catch(() => ({ error: res.statusText }));
	if (!res.ok) {
		const err = new Error(data.error ?? `HTTP ${res.status}`) as Error & { status?: number };
		err.status = res.status;
		throw err;
	}
	return data as T;
}

export const api = {
	get: <T>(path: string) => apiFetch<T>(path),

	post: <T>(path: string, body?: unknown) =>
		apiFetch<T>(path, { method: 'POST', body: body ? JSON.stringify(body) : undefined }),

	postForm: <T>(path: string, data: FormData) =>
		apiFetch<T>(path, { method: 'POST', body: data }),

	patch: <T>(path: string, body?: unknown) =>
		apiFetch<T>(path, { method: 'PATCH', body: body ? JSON.stringify(body) : undefined }),

	put: <T>(path: string, body?: unknown) =>
		apiFetch<T>(path, { method: 'PUT', body: body ? JSON.stringify(body) : undefined }),

	del: <T = null>(path: string) => apiFetch<T>(path, { method: 'DELETE' })
};

/** One feature flag: a major feature the workspace owner can switch per person. */
export type FeatureFlag = {
	key: string;
	name: string;
	description: string;
	/** what someone other than the owner gets with no switch set */
	default: boolean;
	/** runs on BookMeet's own AI key, so the installation pays for it */
	uses_bookmeet_ai: boolean;
};

export type FeatureFlagState = 'on' | 'off' | 'forced_off';

export type FeatureFlagPerson = {
	id: string;
	name: string;
	email: string;
	is_owner: boolean;
	/** what is in force for them, per flag */
	on: Record<string, boolean>;
	/** their own switches, per flag (absent: follows everyone / the default) */
	set: Record<string, FeatureFlagState>;
};

export type FeatureFlagsPage = {
	flags: FeatureFlag[];
	/** the "everyone" switch per flag; absent: the default */
	everyone: Record<string, FeatureFlagState>;
	people: FeatureFlagPerson[];
};
