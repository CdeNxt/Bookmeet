<script lang="ts">
	import type { Booking } from '$lib/api';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';
	import { GROUP_LABEL, bookingGroup, canChange, moneyWords, type BookingGroup } from '$lib/bookings';
	import { timeSpanWords } from '$lib/personal-links';

	// One booking, to be read in two seconds: who, which meeting, when in words, one status
	// pill always in the same place, and its actions as words. The page decides what the
	// buttons do; Move and Cancel are the shared panel and dialog, mounted by the page.
	let {
		booking: b,
		moving = false,
		detailsOpen = false,
		onmove,
		onclosemove,
		oncancel,
		ondetails
	}: {
		booking: Booking;
		/** The reschedule panel for this booking is open under the card. */
		moving?: boolean;
		detailsOpen?: boolean;
		onmove?: () => void;
		onclosemove?: () => void;
		/** Cancel the booking (the page asks first). */
		oncancel?: () => void;
		ondetails?: () => void;
	} = $props();

	const pillStyle: Record<BookingGroup, string> = {
		upcoming: 'bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-100',
		past: 'bg-muted text-muted-foreground',
		cancelled: 'bg-red-100 text-red-800 dark:bg-red-950 dark:text-red-200'
	};

	const group = $derived(bookingGroup(b));
	const guest = $derived(b.attendees?.[0]);
	const meeting = $derived(b.event_type_name || 'Meeting');
	const detailsId = $derived(`booking-details-${b.id}`);
</script>

<div class="p-4" data-booking-row={b.id} data-booking-group={group}>
	<!-- Line 1: who; the status, always here and nowhere else. -->
	<div class="flex items-start justify-between gap-3">
		<p class="min-w-0 font-medium break-words" data-guest>{guest?.name || 'Guest'}</p>
		<p class="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
			Status:
			<Badge variant="secondary" class={pillStyle[group]} data-status-pill>{GROUP_LABEL[group]}</Badge>
		</p>
	</div>
	<p class="mt-0.5 text-sm break-words text-muted-foreground">
		<span data-meeting-name>{meeting}</span>{#if guest?.email}<span class="break-all">{' · '}{guest.email}</span>{/if}
	</p>

	<div class="mt-3 flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between sm:gap-4">
		<div class="min-w-0 space-y-1.5 break-words">
			<p class="text-sm {group === 'cancelled' ? 'text-muted-foreground line-through' : ''}" data-when>
				<span class="font-medium">When:</span>
				{timeSpanWords(b.start_at, b.end_at)}
			</p>
			<div class="flex flex-wrap items-center gap-1.5 empty:hidden">
				{#if b.payment_status === 'paid'}
					<Badge variant="secondary" class="bg-emerald-100 text-emerald-800 dark:bg-emerald-900 dark:text-emerald-100">Paid {moneyWords(b.amount_paid_cents, b.amount_paid_currency)}</Badge>
				{:else if b.payment_status === 'refunded'}
					<Badge variant="secondary" class="text-muted-foreground">Refunded</Badge>
				{:else if b.payment_status === 'pending'}
					<Badge variant="secondary" class="bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-100">Not paid yet</Badge>
				{/if}
				{#if group === 'upcoming' && b.rsvp_status === 'accepted'}
					<Badge variant="secondary" class="bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-100">Guest accepted</Badge>
				{:else if group === 'upcoming' && b.rsvp_status === 'tentative'}
					<Badge variant="secondary" class="bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-100">Guest said maybe</Badge>
				{:else if group === 'upcoming' && b.rsvp_status === 'declined'}
					<Badge variant="secondary" class="bg-red-100 text-red-800 dark:bg-red-950 dark:text-red-200">Guest declined</Badge>
				{/if}
			</div>
		</div>

		<!-- Words, not icons: these act on a real meeting. An X only ever closes. -->
		<div class="flex shrink-0 flex-wrap gap-2">
			<Button
				variant="ghost"
				size="sm"
				aria-expanded={detailsOpen}
				aria-controls={detailsId}
				onclick={() => ondetails?.()}
				data-details-toggle
			>Details <span aria-hidden="true">{detailsOpen ? '▾' : '▸'}</span></Button>
			{#if canChange(b)}
				{#if moving}
					<!-- Backing out of a move is an X, never "Cancel": that word is for a booking or a link. -->
					<Button variant="outline" size="icon" aria-label="Close" title="Close" onclick={() => onclosemove?.()}>
						<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>
					</Button>
				{:else}
					<Button variant="outline" size="sm" onclick={() => onmove?.()}>Move</Button>
					<Button variant="outline" size="sm" onclick={() => oncancel?.()}>Cancel</Button>
				{/if}
			{/if}
		</div>
	</div>
</div>
