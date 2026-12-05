<script lang="ts">
	// Cancelling a booking, as the owner. One dialog and one request, used wherever a
	// booking can be cancelled (the Bookings page, a booked row on the Personal links page).
	// The server tells the guest and frees the time.
	import { api } from '$lib/api';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';

	let {
		open = $bindable(false),
		bookingId,
		ondone,
		onerror
	}: {
		open?: boolean;
		bookingId: string | null;
		/** The booking was cancelled. */
		ondone?: () => void;
		onerror?: (message: string) => void;
	} = $props();

	async function cancel() {
		const id = bookingId;
		if (!id) return;
		try {
			await api.post(`/v1/bookings/${id}/cancel`, {});
			ondone?.();
		} catch (e: any) {
			onerror?.(e.message);
		}
	}
</script>

<ConfirmDialog
	bind:open
	title="Cancel this booking?"
	description="The attendee will be notified and the slot will free up. This can't be undone."
	confirmText="Cancel booking"
	cancelText="Keep booking"
	destructive
	onConfirm={cancel}
/>
