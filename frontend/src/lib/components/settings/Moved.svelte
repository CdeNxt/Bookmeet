<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<!-- An old settings address (spec step 5b): sends people to where the page lives now,
     keeping the query, so a sign-in return like ?connected=true or ?zoom=connected lands. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';

	let { to }: { to: string } = $props();

	onMount(() => {
		goto(`${base}${to}${window.location.search}${window.location.hash}`, { replaceState: true });
	});
</script>

<p class="py-8 text-sm text-muted-foreground">This page has moved. <a class="underline" href="{base}{to}">Open it</a>.</p>
