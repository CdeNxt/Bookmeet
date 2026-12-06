<script lang="ts">
	// Moving a booking to a new time, as the owner. One implementation, used wherever a
	// booking can be moved (the Bookings page, a booked row on the Personal links page): a
	// date, the times the meeting type has free on it, Confirm. The server does the checking
	// and sends the guest's email; nothing here decides what is allowed.
	import { api } from '$lib/api';
	import { prefs, fmtTime } from '$lib/prefs';
	import { Button } from '$lib/components/ui/button';
	import { DatePicker } from '$lib/components/ui/date-picker';

	let {
		bookingId,
		eventTypeSlug,
		attendeeName = '',
		ondone,
		oncancel
	}: {
		bookingId: string;
		eventTypeSlug: string;
		attendeeName?: string;
		/** The booking was moved. */
		ondone?: () => void;
		/** The owner backed out. */
		oncancel?: () => void;
	} = $props();

	let rescheduleDate = $state('');
	let slots: { start: string; end: string }[] = $state([]);
	let slotsLoading = $state(false);
	let slotsError = $state('');
	let selectedSlot = $state('');
	let rescheduling = $state(false);
	let rescheduleError = $state('');

	$effect(() => {
		if (rescheduleDate) loadSlots();
	});

	async function loadSlots() {
		if (!rescheduleDate) return;
		slotsLoading = true;
		slotsError = '';
		slots = [];
		selectedSlot = '';
		try {
			const tz = $prefs.timezone || Intl.DateTimeFormat().resolvedOptions().timeZone;
			const res = await api.get<{ slots: { start: string; end: string }[] }>(
				`/v1/event-types/${eventTypeSlug}/slots?from=${rescheduleDate}&to=${rescheduleDate}&tz=${encodeURIComponent(tz)}`
			);
			slots = res.slots ?? [];
		} catch (e: any) {
			slotsError = e.message;
		} finally {
			slotsLoading = false;
		}
	}

	async function confirmReschedule() {
		if (!selectedSlot) return;
		rescheduling = true;
		rescheduleError = '';
		try {
			await api.patch(`/v1/bookings/${bookingId}/reschedule`, { start_at: selectedSlot });
			ondone?.();
		} catch (e: any) {
			rescheduleError = e.message;
		} finally {
			rescheduling = false;
		}
	}

	function fmtSlotTime(iso: string) {
		return fmtTime(iso, $prefs);
	}
</script>

<div class="border-t bg-muted/30 px-4 py-4" data-booking-reschedule={bookingId}>
	<p class="mb-3 text-sm font-medium">Reschedule — {attendeeName || 'attendee'}</p>

	<div class="flex flex-wrap items-end gap-3">
		<div class="space-y-1.5">
			<p class="text-sm font-medium">New date</p>
			<DatePicker bind:value={rescheduleDate} placeholder="Pick a date" minToday class="w-[180px]" />
		</div>

		{#if slotsLoading}
			<p class="pb-1 text-sm text-muted-foreground">Loading slots…</p>
		{:else if slotsError}
			<p class="rounded-md bg-destructive/10 px-3 py-1.5 text-sm text-destructive">{slotsError}</p>
		{:else if rescheduleDate && slots.length === 0}
			<p class="pb-1 text-sm text-muted-foreground">No available slots on this date.</p>
		{/if}
	</div>

	{#if slots.length > 0}
		<div class="mt-3 flex flex-wrap gap-2">
			{#each slots as slot}
				<button
					onclick={() => (selectedSlot = slot.start)}
					class="inline-flex items-center justify-center rounded-md px-3 py-1.5 text-xs font-medium transition-colors {selectedSlot === slot.start ? 'bg-primary text-primary-foreground hover:bg-primary/90' : 'border bg-background hover:bg-accent hover:text-accent-foreground'}"
				>
					{fmtSlotTime(slot.start)}
				</button>
			{/each}
		</div>
	{/if}

	{#if rescheduleError}
		<p class="mt-3 rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{rescheduleError}</p>
	{/if}

	{#if selectedSlot}
		<div class="mt-4 flex gap-2">
			<Button onclick={confirmReschedule} disabled={rescheduling}>
				{rescheduling ? 'Rescheduling…' : `Confirm — ${fmtSlotTime(selectedSlot)}`}
			</Button>
			<!-- Backing out is never "Cancel": that word is for cancelling a booking or a link. -->
			<Button variant="outline" onclick={() => oncancel?.()}>Keep it as is</Button>
		</div>
	{/if}
</div>
