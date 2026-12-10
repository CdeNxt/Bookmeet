<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { onMount } from 'svelte';
	import { currentUser } from '$lib/stores';
	import SettingsList from '$lib/components/settings/SettingsList.svelte';

	// On a laptop the side column is the list, so /settings opens Profile as it always did.
	// On a phone this page is the list (spec step 5a).
	onMount(() => {
		if (window.matchMedia('(min-width: 768px)').matches) {
			goto(`${base}/settings/profile`, { replaceState: true });
		}
	});
</script>

<div class="md:hidden">
	<SettingsList who={$currentUser} {base} />
</div>
