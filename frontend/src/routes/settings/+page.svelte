<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { onMount } from 'svelte';
	import { currentUser } from '$lib/stores';
	import { visibleSettings, type SettingsState } from '$lib/settings-nav';
	import { loadAssistant, loadSettingsValues, stateFrom } from '$lib/settings-values';
	import SettingsList from '$lib/components/settings/SettingsList.svelte';

	let listState = $state<SettingsState>({});
	let values = $state<Record<string, string>>({});

	// On a laptop the side column is the list, so /settings opens Profile as it always did.
	// On a phone this page is the list (spec steps 5a and 5b), each row with its value.
	onMount(async () => {
		if (window.matchMedia('(min-width: 768px)').matches) {
			goto(`${base}/settings/profile`, { replaceState: true });
			return;
		}
		const assistant = await loadAssistant();
		listState = stateFrom(assistant);
		values = await loadSettingsValues(visibleSettings($currentUser, listState), $currentUser, assistant);
	});
</script>

<div class="md:hidden">
	<SettingsList who={$currentUser} {base} navState={listState} {values} />
</div>
