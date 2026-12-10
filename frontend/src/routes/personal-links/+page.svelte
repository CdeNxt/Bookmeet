<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { pushState } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type PersonalLink, type AssistantSettings } from '$lib/api';
	import { telegramState, howToMakeLinks, type TelegramState } from '$lib/telegram-state';
	import { Button } from '$lib/components/ui/button';
	import BookingReschedule from '$lib/components/bookings/BookingReschedule.svelte';
	import BookingCancelDialog from '$lib/components/bookings/BookingCancelDialog.svelte';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { Input } from '$lib/components/ui/input';
	import { toast } from 'svelte-sonner';
	import { currentUser } from '$lib/stores';
	import { LINK_GROUPS, cleanView, isAll, shownLinks, toggleAll, toggleGroup, viewWords, type LinkGroup } from '$lib/personal-links';
	import LinkCard from '$lib/components/personal-links/LinkCard.svelte';
	import LinksChat from '$lib/components/links-chat/LinksChat.svelte';

	let loading = $state(true);
	let links = $state<PersonalLink[]>([]);
	let query = $state('');
	// The groups of links the person chose to see. Theirs, saved on the server, so it is the
	// same on their phone and their laptop.
	let view = $state<LinkGroup[]>(cleanView(null));
	// Their one tap to search every link when the chosen groups hold no match. It lasts for
	// that search only: a new chip or an emptied search puts the chips back in charge.
	let searchEverywhere = $state(false);
	let cancelOpen = $state(false);
	let pendingCancel = $state<PersonalLink | null>(null);

	// A booked link's meeting is moved and cancelled here exactly as on the Bookings page:
	// the same panel, the same dialog, the same requests ($lib/components/bookings).
	let reschedulingId = $state<string | null>(null);
	let bookingCancelOpen = $state(false);
	let pendingBookingCancel = $state<string | null>(null);

	// On a phone the chat takes the screen. That is a step in the browser's history, not a
	// flag: swiping back, or the browser's Back, closes the chat and leaves this page (and
	// the conversation) where it was, as Back in the chat itself does.
	const chatOpen = $derived(page.state.linksChat === true);
	function openChat() {
		if (!chatOpen) pushState('', { linksChat: true });
	}
	function closeChat() {
		if (chatOpen) history.back();
	}

	const filtered = $derived(shownLinks(links, view, query, searchEverywhere));
	$effect(() => {
		if (!query.trim()) searchEverywhere = false;
	});

	async function chooseView(next: LinkGroup[]) {
		view = next;
		searchEverywhere = false;
		try {
			await api.put('/v1/personal-links/view', { view: next });
		} catch {
			// The choice still holds on this screen; it is only not remembered. A support
			// session is refused here on purpose: it looks, it does not rearrange.
		}
	}

	async function load() {
		const res = await api.get<{ links: PersonalLink[]; view?: string[] }>('/v1/personal-links');
		links = res.links ?? [];
		view = cleanView(res.view);
	}

	// Telegram is named only where this person can use it (spec step 4).
	let telegram = $state<TelegramState>('off');
	const howTo = $derived(
		howToMakeLinks({ linksChat: !!$currentUser?.links_chat, hosted: !!$currentUser?.hosted_account, telegram })
	);

	onMount(async () => {
		api.get<AssistantSettings>('/v1/settings/assistant').then((a) => (telegram = telegramState(a))).catch(() => {});
		try {
			await load();
		} catch (e: any) {
			toast.error(e.message || 'Could not load personal links');
		} finally {
			loading = false;
		}
	});

	async function copyLink(l: PersonalLink) {
		try {
			const res = await api.get<{ url: string }>(`/v1/personal-links/${l.id}/url`);
			await navigator.clipboard.writeText(res.url);
			toast.success(`Link for ${l.guest_name} copied`);
		} catch (e: any) {
			toast.error(e.message || 'Could not copy the link');
		}
	}

	function askCancel(l: PersonalLink) {
		pendingCancel = l;
		cancelOpen = true;
	}

	// The booking's own actions, shown while the link has a live booking.
	function hasBooking(l: PersonalLink): boolean {
		return l.status === 'booked' && !!l.booking_id && !!l.booked_start;
	}

	function askCancelBooking(l: PersonalLink) {
		pendingBookingCancel = l.booking_id ?? null;
		bookingCancelOpen = true;
	}

	async function bookingChanged(message: string) {
		reschedulingId = null;
		toast.success(message);
		try {
			await load();
		} catch {
			// The list is stale until the next visit; the toast above already said what happened.
		}
	}

	async function doCancel() {
		const l = pendingCancel;
		if (!l) return;
		try {
			await api.del(`/v1/personal-links/${l.id}`);
			toast.success('Link cancelled');
		} catch (e: any) {
			toast.error(e.message || 'Could not cancel the link');
		}
		try {
			await load();
		} catch {
			// The list is stale until the next visit; the toast above already said what happened.
		}
	}
</script>

<svelte:head><title>Personal links — Bookmeet</title></svelte:head>

<div class="mb-8">
	<h1 class="text-2xl font-semibold tracking-tight">Personal links</h1>
	<p class="mt-1 text-sm text-muted-foreground">
		Booking links your assistant made for one guest each. Copy one to send it again, or cancel it. To
		make or change a link,
		{howTo}
	</p>
</div>

{#if $currentUser?.links_chat}
	<LinksChat open={chatOpen} onopen={openChat} onclose={closeChat} onchanged={() => load().catch(() => {})} />
{/if}

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if links.length === 0}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">No personal links yet</p>
		<p class="mt-1 text-sm text-muted-foreground">
			{#if $currentUser?.hosted_account || telegram === 'off' || !$currentUser?.is_admin}
				Ask in your AI app (Claude or ChatGPT){telegram === 'on' ? ' or on Telegram' : ''} to set up a meeting with someone and the link appears
				here. Connect the app in
				<a href="{base}/settings/apps" class="font-medium text-primary underline underline-offset-2">Connected apps</a>.
			{:else}
				Ask your assistant on Telegram to set up a meeting with someone and the link appears here. The
				assistant is switched on in
				<a href="{base}/settings/assistant" class="font-medium text-primary underline underline-offset-2">Settings → Assistant</a>.
			{/if}
		</p>
	</div>
{:else}
	<div class="mb-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
		<!-- One tap each, and more than one can be on. -->
		<div class="flex flex-wrap gap-2" role="group" aria-label="Show links that are" data-link-chips>
			{#each LINK_GROUPS as g (g.key)}
				<Button
					size="sm"
					variant={view.includes(g.key) ? 'default' : 'outline'}
					class="rounded-full"
					aria-pressed={view.includes(g.key)}
					onclick={() => chooseView(toggleGroup(view, g.key))}
				>{g.label}</Button>
			{/each}
			<Button
				size="sm"
				variant={isAll(view) ? 'default' : 'outline'}
				class="rounded-full"
				aria-pressed={isAll(view)}
				onclick={() => chooseView(toggleAll(view))}
			>All</Button>
		</div>
		<Input type="search" placeholder="Search by guest, email or meeting…" bind:value={query} class="sm:max-w-xs" />
	</div>
	{#if filtered.length === 0}
		<div class="rounded-lg border bg-card p-8 text-center" data-links-empty>
			{#if query.trim() && !searchEverywhere && !isAll(view)}
				<p class="text-sm text-muted-foreground">No matches in {viewWords(view)}.</p>
				<Button variant="outline" size="sm" class="mt-3" onclick={() => (searchEverywhere = true)}>Search all</Button>
			{:else if query.trim()}
				<p class="text-sm text-muted-foreground">No links match “{query.trim()}”.</p>
			{:else}
				<p class="text-sm text-muted-foreground">No links in {viewWords(view)}.</p>
				<Button variant="outline" size="sm" class="mt-3" onclick={() => chooseView(toggleAll(view))}>Show all</Button>
			{/if}
		</div>
	{:else}
		<div class="divide-y rounded-lg border bg-card">
			{#each filtered as l (l.id)}
				<LinkCard
					link={l}
					moving={hasBooking(l) && reschedulingId === l.booking_id}
					onmove={() => (reschedulingId = l.booking_id ?? null)}
					onclosemove={() => (reschedulingId = null)}
					oncancelbooking={() => askCancelBooking(l)}
					oncopy={() => copyLink(l)}
					oncancellink={() => askCancel(l)}
				/>
				{#if hasBooking(l) && reschedulingId === l.booking_id}
					<BookingReschedule
						bookingId={l.booking_id ?? ''}
						eventTypeSlug={l.booked_event_type_slug ?? ''}
						attendeeName={l.booked_by_name || l.guest_name}
						ondone={() => bookingChanged('Booking rescheduled')}
						oncancel={() => (reschedulingId = null)}
					/>
				{/if}
			{/each}
		</div>
	{/if}
{/if}

<ConfirmDialog
	bind:open={cancelOpen}
	title="Cancel this link?"
	description={`${pendingCancel?.guest_name ?? 'The guest'} will no longer be able to book with it. It stays in this list as cancelled. This cannot be undone; your assistant can make a new link.`}
	confirmText="Cancel link"
	cancelText="Keep it"
	destructive
	onConfirm={doCancel}
/>

<BookingCancelDialog
	bind:open={bookingCancelOpen}
	bookingId={pendingBookingCancel}
	ondone={() => bookingChanged('Booking cancelled')}
	onerror={(m) => toast.error(m || 'Could not cancel the booking')}
/>
