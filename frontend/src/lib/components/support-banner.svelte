<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { api } from '$lib/api';
	import { Button } from '$lib/components/ui/button';

	// Shown on every page while the service operator is signed in as someone ("Sign in as").
	let { user, organisation }: { user: string; organisation: string } = $props();
	let leaving = $state(false);

	async function goBack() {
		leaving = true;
		try {
			await api.post('/v1/console/support/end');
			window.location.href = '/admin/console';
		} catch (e: any) {
			toast.error(e.message ?? 'Could not return to your account');
			leaving = false;
		}
	}
</script>

<div
	role="status"
	class="flex flex-wrap items-center justify-between gap-x-3 gap-y-2 border-b border-amber-300 bg-amber-100 px-4 py-2 text-sm text-amber-950"
>
	<p>
		Signed in as <span class="font-semibold">{user}</span> ({organisation}) by BookMeet support
	</p>
	<Button
		variant="outline"
		size="sm"
		class="shrink-0 border-amber-400 bg-white text-amber-950 hover:bg-amber-50"
		onclick={goBack}
		disabled={leaving}
	>
		{leaving ? 'Returning…' : 'Return to my account'}
	</Button>
</div>
