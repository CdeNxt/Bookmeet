<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { Button } from '$lib/components/ui/button';

	// Shown on every page while BookMeet support is signed in as someone ("Sign in as").
	// The session was started from the operator's console, which is another site: there is
	// no account of the operator's own in this tab to go back to. Ending it signs this tab
	// out; the server deletes the session and writes the end to the console's log.
	let {
		user,
		organisation,
		onEnded
	}: { user: string; organisation: string; onEnded: (user: string) => void } = $props();
	let leaving = $state(false);

	async function end() {
		leaving = true;
		try {
			// Not through api.ts: a 401 there would send the tab to the sign-in page.
			const res = await fetch('/v1/auth/logout', { method: 'POST', credentials: 'same-origin' });
			if (!res.ok && res.status !== 401) throw new Error('Could not end the support session');
			onEnded(user);
		} catch (e: any) {
			toast.error(e.message ?? 'Could not end the support session');
			leaving = false;
		}
	}
</script>

<div
	role="status"
	class="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 border-b border-amber-300 bg-amber-100 px-4 py-2 text-sm text-amber-950"
>
	<p class="min-w-0 break-words">
		Signed in as <span class="font-semibold">{user}</span> ({organisation}) by BookMeet support
	</p>
	<Button
		variant="outline"
		size="sm"
		class="shrink-0 border-amber-400 bg-white text-amber-950 hover:bg-amber-50"
		onclick={end}
		disabled={leaving}
	>
		{leaving ? 'Ending…' : 'End support session'}
	</Button>
</div>
