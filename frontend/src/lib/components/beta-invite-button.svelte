<script lang="ts">
	import { Button } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';

	// Invite on a beta signup (console, routes/console/beta). Never invited: Invite. A link
	// that expired or was withdrawn: New link, at once. A link still waiting, which they may
	// already have in their inbox: a quiet New link that asks first, because making a new one
	// withdraws it.
	let {
		name,
		invitation,
		busy = false,
		oninvite
	}: {
		name: string;
		invitation?: { status: string } | null;
		busy?: boolean;
		oninvite: () => void;
	} = $props();

	let confirming = $state(false);
	const waiting = $derived(invitation?.status === 'waiting');
</script>

{#if waiting}
	<Button size="sm" variant="outline" disabled={busy} onclick={() => (confirming = true)}>New link</Button>
	<ConfirmDialog
		bind:open={confirming}
		title={`Make a new link for ${name}?`}
		description="The link you already sent will stop working."
		confirmText="Make new link"
		cancelText="Keep it"
		onConfirm={oninvite}
	/>
{:else}
	<Button size="sm" disabled={busy} onclick={oninvite}>{invitation ? 'New link' : 'Invite'}</Button>
{/if}
