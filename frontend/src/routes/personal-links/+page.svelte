<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { pushState } from '$app/navigation';
	import { page } from '$app/state';
	import { api, type PersonalLink } from '$lib/api';
	import { Button, buttonVariants } from '$lib/components/ui/button';
	import BookingReschedule from '$lib/components/bookings/BookingReschedule.svelte';
	import BookingCancelDialog from '$lib/components/bookings/BookingCancelDialog.svelte';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { Input } from '$lib/components/ui/input';
	import * as Tooltip from '$lib/components/ui/tooltip';
	import { toast } from 'svelte-sonner';
	import { currentUser } from '$lib/stores';
	import {
		LINK_GROUPS, cleanView, isAll, offerLine, shownLinks, timeSpanWords, toggleAll, toggleGroup, viewWords, whenWords,
		type LinkGroup
	} from '$lib/personal-links';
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

	const statusLabel: Record<string, string> = {
		open: 'Open',
		proposed: 'Open',
		followup: 'Open',
		booked: 'Booked',
		expired: 'Ran out',
		cancelled: 'Cancelled',
		replaced: 'Replaced'
	};
	const statusStyle: Record<string, string> = {
		open: 'bg-blue-50 text-blue-700',
		proposed: 'bg-amber-50 text-amber-700',
		followup: 'bg-blue-50 text-blue-700',
		booked: 'bg-green-50 text-green-700'
	};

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

	onMount(async () => {
		try {
			await load();
		} catch (e: any) {
			toast.error(e.message || 'Could not load personal links');
		} finally {
			loading = false;
		}
	});

	// What each row says under the name, a piece at a time. On a phone every piece gets its
	// own line and wraps, so nothing is cut off; on a wider screen they run together.
	// A booked link's meeting is not here: it is the pill beside the name.
	function offered(l: PersonalLink): string[] {
		const parts = [offerLine(l)];
		if (l.place) parts.push(l.place);
		if (l.status === 'booked' && l.booked_start && l.booked_at) {
			const by = (l.booked_by_name ?? '').trim();
			const someoneElse = by && by.toLowerCase() !== l.guest_name.trim().toLowerCase();
			parts.push(`booked ${someoneElse ? `by ${by} ` : ''}on ${whenWords(l.booked_at)}`);
		}
		return parts.filter(Boolean);
	}

	// How the link is going, and how to reach the guest.
	function progress(l: PersonalLink): string[] {
		const parts: string[] = [];
		if (l.status !== 'booked') parts.push(l.last_opened_at ? `Last opened ${whenWords(l.last_opened_at)}` : 'Not opened yet');
		else if (!l.booked_start) parts.push('Booked');
		if (l.guest_email) parts.push(l.guest_email);
		if (l.guest_phone) parts.push(l.guest_phone);
		return parts;
	}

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
		{#if $currentUser?.links_chat}ask here, or in your AI app or on Telegram.{:else if $currentUser?.hosted_account}ask in your AI app (Claude or ChatGPT) connected to BookMeet.{:else}message your assistant on Telegram.{/if}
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
			{#if $currentUser?.hosted_account}
				Ask in your AI app (Claude or ChatGPT) to set up a meeting with someone and the link appears
				here. Connect the app in
				<a href="{base}/connections" class="font-medium text-primary underline underline-offset-2">Connected apps</a>.
			{:else}
				Ask your assistant on Telegram to set up a meeting with someone and the link appears here. The
				assistant is switched on in
				<a href="{base}/settings/ai" class="font-medium text-primary underline underline-offset-2">Settings → AI</a>.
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
				<!-- Narrow: the words on top at full width, wrapping; the status and buttons on a
				     line of their own beneath. Wide: side by side. Nothing is ever cut short. -->
				<div class="flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between sm:gap-4" data-link-row={l.id}>
					<div class="min-w-0 break-words">
						<p class="font-medium">
							<span class="block sm:inline">{l.guest_name}</span>
							<span class="block text-sm font-normal text-muted-foreground sm:inline sm:text-base"><span class="hidden sm:inline">{'· '}</span>{l.event_type_name || 'Meeting'}{l.topic ? ` · ${l.topic}` : ''}</span>
							{#if l.status === 'booked' && l.booked_start}
								<!-- The one thing to read on a booked link: when the meeting is. -->
								<span
									class="mt-1.5 block w-fit rounded-full bg-green-100 px-2.5 py-0.5 text-xs font-medium whitespace-nowrap text-green-800 sm:mt-0 sm:ml-1.5 sm:inline-block sm:align-middle dark:bg-green-900 dark:text-green-100"
									data-booked-pill
								>{timeSpanWords(l.booked_start, l.booked_end)}</span>
							{/if}
						</p>
						<p class="mt-1 text-xs text-muted-foreground sm:mt-0.5">
							{#each offered(l) as part, i}<span class="block sm:inline">{#if i > 0}<span class="hidden sm:inline">{' · '}</span>{/if}{part}</span>{/each}
							{#if l.outside_hours}
								<!-- Only when one of the link's windows really is outside the owner's hours
								     (worked out on the server, window by window). -->
								<span
									class="mt-1 block w-fit rounded-full bg-amber-100 px-2 py-0.5 font-medium whitespace-nowrap text-amber-800 sm:mt-0 sm:ml-1 sm:inline-block dark:bg-amber-900 dark:text-amber-100"
									data-outside-hours
								>Outside your usual hours</span>
							{/if}
						</p>
						{#if progress(l).length}
						<p class="mt-1 text-xs text-muted-foreground sm:mt-0.5">
								{#each progress(l) as part, i}<span class="block sm:inline">{#if i > 0}<span class="hidden sm:inline">{' · '}</span>{/if}{part}</span>{/each}
							</p>
						{/if}
					</div>
					<div class="flex shrink-0 items-center gap-1">
						<span class="mr-auto rounded-full px-2 py-0.5 text-xs font-medium sm:mr-2 {statusStyle[l.status] ?? 'bg-muted text-muted-foreground'}">
							{statusLabel[l.status] ?? l.status}
						</span>
						{#if hasBooking(l)}
							{#if reschedulingId === l.booking_id}
								<Button variant="outline" size="sm" onclick={() => (reschedulingId = null)}>Cancel reschedule</Button>
							{:else}
								<!-- Words, not icons: these act on a real meeting with a real guest. Move
								     opens the same panel as Reschedule on the Bookings page. -->
								<Button variant="outline" size="sm" onclick={() => (reschedulingId = l.booking_id ?? null)}>Move</Button>
								<Button variant="outline" size="sm" onclick={() => askCancelBooking(l)}>Cancel</Button>
							{/if}
						{:else}
							<Tooltip.Provider>
								<Tooltip.Root>
									<Tooltip.Trigger
										class={buttonVariants({ variant: 'ghost', size: 'icon' })}
										disabled={!l.active}
										aria-label="Copy link"
										onclick={() => copyLink(l)}
									>
										<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="13" height="13" rx="2" ry="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>
									</Tooltip.Trigger>
									<Tooltip.Content>{l.active ? 'Copy link' : 'This link no longer works'}</Tooltip.Content>
								</Tooltip.Root>
							</Tooltip.Provider>
							<Tooltip.Provider>
								<Tooltip.Root>
									<Tooltip.Trigger
										class={buttonVariants({ variant: 'ghost', size: 'icon' })}
										disabled={!l.active}
										aria-label="Cancel link"
										onclick={() => askCancel(l)}
									>
										<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><line x1="4.93" y1="4.93" x2="19.07" y2="19.07"/></svg>
									</Tooltip.Trigger>
									<Tooltip.Content>{l.active ? 'Cancel link' : 'Nothing to cancel'}</Tooltip.Content>
								</Tooltip.Root>
							</Tooltip.Provider>
						{/if}
					</div>
				</div>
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
