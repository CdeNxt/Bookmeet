<script lang="ts">
	import type { PersonalLink } from '$lib/api';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';
	import {
		PILL_LABEL, dayWords, lengthWords, linkPill, offerSummary, slotsInOrder, timeSpanWords,
		type LinkPill
	} from '$lib/personal-links';

	// One personal link, to be read in two seconds: who and how long, one status pill always
	// in the same place, and every time with a word in front saying what it is. The page
	// decides what the buttons do; a booked link's Move and Cancel are the Bookings page's own
	// panel and dialog, mounted by the page.
	let {
		link: l,
		moving = false,
		onmove,
		onclosemove,
		oncancelbooking,
		oncopy,
		oncancellink
	}: {
		link: PersonalLink;
		/** The reschedule panel for this link's booking is open under the card. */
		moving?: boolean;
		onmove?: () => void;
		onclosemove?: () => void;
		oncancelbooking?: () => void;
		oncopy?: () => void;
		oncancellink?: () => void;
	} = $props();

	const pillStyle: Record<LinkPill, string> = {
		not_opened: 'border-border bg-background text-foreground',
		opened: 'bg-blue-100 text-blue-800 dark:bg-blue-900 dark:text-blue-100',
		booked: 'bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-100',
		expired: 'bg-muted text-muted-foreground',
		cancelled: 'bg-red-100 text-red-800 dark:bg-red-950 dark:text-red-200'
	};

	let slotsOpen = $state(false);

	const pill = $derived(linkPill(l.status, !!l.last_opened_at));
	const length = $derived(lengthWords(l.duration_minutes));
	const about = $derived([l.event_type_name || 'Meeting', l.topic].filter(Boolean).join(' · '));
	const slots = $derived(slotsInOrder(l.windows));
	const offer = $derived(offerSummary(l.windows));
	// The meeting, once there is one to show; and the booking the buttons act on.
	const meeting = $derived(pill === 'booked' && !!l.booked_start);
	const hasBooking = $derived(meeting && !!l.booking_id);
	const bookedBy = $derived.by(() => {
		const by = (l.booked_by_name ?? '').trim();
		return by && by.toLowerCase() !== l.guest_name.trim().toLowerCase() ? by : '';
	});
	const contact = $derived([l.place, l.guest_email, l.guest_phone].filter(Boolean));
	// Only what is true of what the card shows: the meeting itself on a booked card, the
	// offered time slots on any other.
	const outside = $derived(pill === 'booked' ? !!l.booked_outside_hours : l.outside_hours);
	const listId = $derived(`slots-${l.id}`);
</script>

{#snippet slotList(marks: boolean)}
	<ul id={listId} class="space-y-0.5 pl-3 text-sm text-muted-foreground" data-slot-list>
		{#each slots as s (s.start + s.end)}
			<li>
				{timeSpanWords(s.start, s.end)}{#if marks && s.outside_hours}<span class="text-amber-700 dark:text-amber-300">{' · '}outside your usual hours</span>{/if}
			</li>
		{/each}
	</ul>
{/snippet}

{#snippet slotToggle(words: string)}
	<Button
		variant="ghost"
		size="sm"
		class="-ml-2.5 h-auto min-h-7 justify-start py-1 text-left text-sm font-normal whitespace-normal"
		aria-expanded={slotsOpen}
		aria-controls={listId}
		onclick={() => (slotsOpen = !slotsOpen)}
		data-slot-toggle
	>{words} <span aria-hidden="true">{slotsOpen ? '▾' : '▸'}</span></Button>
{/snippet}

<div class="p-4" data-link-row={l.id} data-link-pill={pill}>
	<!-- Line 1: who and how long; the status, always here and nowhere else. -->
	<div class="flex items-start justify-between gap-3">
		<p class="min-w-0 font-medium break-words">
			{l.guest_name}{#if length}<span class="font-normal text-muted-foreground">{' · '}{length}</span>{/if}
		</p>
		<p class="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
			Status:
			<Badge variant="secondary" class={pillStyle[pill]} data-status-pill>{PILL_LABEL[pill]}</Badge>
		</p>
	</div>
	<p class="mt-0.5 text-sm break-words text-muted-foreground">{about}</p>

	<div class="mt-3 flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between sm:gap-4">
		<div class="min-w-0 space-y-1 break-words">
			{#if pill === 'booked'}
				{#if meeting}
					<p class="text-sm font-medium text-green-700 dark:text-green-400" data-meeting>
						Meeting: {timeSpanWords(l.booked_start ?? '', l.booked_end)}
					</p>
					{#if l.booked_at}
						<p class="text-xs text-muted-foreground" data-booked-on>
							Booked {dayWords(l.booked_at)}{bookedBy ? ` by ${bookedBy}` : ''}
						</p>
					{/if}
				{/if}
				{#if outside}
					<Badge variant="secondary" class="bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-100" data-outside-hours>Outside your usual hours</Badge>
				{/if}
				{#if slots.length}
					<div>
						{@render slotToggle(`Times offered (${slots.length})`)}
						{#if slotsOpen}{@render slotList(false)}{/if}
					</div>
				{/if}
			{:else}
				{#if offer.kind === 'hours'}
					<p class="text-sm" data-offer>
						<span class="font-medium">{l.active ? 'Can book:' : 'Offered:'}</span>
						{offer.text}
					</p>
				{:else if offer.kind === 'list'}
					<div data-offer>
						{@render slotToggle(offer.text)}
						{#if slotsOpen}{@render slotList(true)}{/if}
					</div>
				{/if}
				{#if outside}
					<Badge variant="secondary" class="bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-100" data-outside-hours>Outside your usual hours</Badge>
				{/if}
				{#if l.last_opened_at}
					<p class="text-xs text-muted-foreground" data-opened-on>Opened {dayWords(l.last_opened_at)}</p>
				{/if}
			{/if}
			{#if contact.length}
				<p class="text-xs text-muted-foreground">
					{#each contact as part, i}<span class="block sm:inline">{#if i > 0}<span class="hidden sm:inline">{' · '}</span>{/if}{part}</span>{/each}
				</p>
			{/if}
		</div>

		<!-- Words, not icons: these act on a real meeting or a real guest's link. -->
		{#if hasBooking}
			<div class="flex shrink-0 gap-2">
				{#if moving}
					<!-- Backing out of a move is an X, never "Cancel": that word is for a booking or a link. -->
					<Button variant="outline" size="icon" aria-label="Close" title="Close" onclick={() => onclosemove?.()}>
						<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>
					</Button>
				{:else}
					<Button variant="outline" size="sm" onclick={() => onmove?.()}>Move</Button>
					<Button variant="outline" size="sm" onclick={() => oncancelbooking?.()}>Cancel</Button>
				{/if}
			</div>
		{:else if l.active}
			<div class="flex shrink-0 gap-2">
				<Button variant="outline" size="sm" onclick={() => oncopy?.()}>Copy link</Button>
				<Button variant="outline" size="sm" onclick={() => oncancellink?.()}>Cancel link</Button>
			</div>
		{/if}
	</div>
</div>
