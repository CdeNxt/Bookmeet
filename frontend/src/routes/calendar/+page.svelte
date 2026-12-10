<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { api, type CalendarStatus, type ZoomStatus, type CalendarPick, type CalendarConnection } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import { Checkbox } from '$lib/components/ui/checkbox';
	import ChevronDownIcon from '@lucide/svelte/icons/chevron-down';
	import CircleIcon from '@lucide/svelte/icons/circle';
	import CircleCheckIcon from '@lucide/svelte/icons/circle-check';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { authStatus, currentUser } from '$lib/stores';
	import { base } from '$app/paths';
	import { type BillingView, canUpgrade } from '$lib/billing';

	// Display names for known calendar providers.
	const PROVIDER_LABELS: Record<string, string> = {
		google: 'Google Calendar',
		microsoft: 'Microsoft 365 (Outlook)',
		caldav: 'CalDAV (Apple iCloud, Fastmail, Nextcloud)'
	};

	// Where to send an admin for each provider Bookmeet supports but this instance hasn't
	// been given credentials for. Google is self-serve (a settings page); Microsoft is
	// currently env-var-only, so it points at the docs instead of a form.
	const UNCONFIGURED_SETUP: Record<string, { text: string; href: string; external?: boolean }> = {
		google: { text: 'Set up in Settings → Google OAuth', href: '/admin/settings/google' },
		microsoft: {
			text: 'See setup docs',
			href: 'https://github.com/CdeNxt/Bookmeet/blob/bookmeet/.env.example',
			external: true
		}
	};

	// CalDAV is credential-based (no OAuth redirect): an inline form collects a server + an
	// app-specific password and POSTs to the dedicated connect endpoint.
	let caldavOpen = $state(false);
	let caldavPreset = $state('icloud');
	let caldavServer = $state('');
	let caldavUser = $state('');
	let caldavPass = $state('');
	let caldavBusy = $state(false);
	let caldavErr = $state('');

	const appPwHelp: Record<string, { label: string; href: string }> = {
		icloud: { label: 'Create an app-specific password at appleid.apple.com', href: 'https://support.apple.com/102654' },
		fastmail: { label: 'Create an app password in Fastmail settings', href: 'https://www.fastmail.help/hc/en-us/articles/360058752854' }
	};

	async function connectCaldav() {
		caldavErr = '';
		if (caldavPreset === 'custom' && !caldavServer.trim()) {
			caldavErr = 'Enter your CalDAV server URL.';
			return;
		}
		if (!caldavUser.trim() || !caldavPass) {
			caldavErr = 'Username and app password are both required.';
			return;
		}
		caldavBusy = true;
		try {
			await api.post('/v1/calendar/caldav/connect', {
				preset: caldavPreset === 'custom' ? '' : caldavPreset,
				server_url: caldavPreset === 'custom' ? caldavServer.trim() : '',
				username: caldavUser.trim(),
				app_password: caldavPass
			});
			caldavOpen = false;
			caldavPass = '';
			caldavUser = '';
			justConnected = true;
			await load();
		} catch (e: any) {
			caldavErr = e.message || 'Could not connect. Check the server, username and app password.';
		} finally {
			caldavBusy = false;
		}
	}
	const label = (p?: string) => (p ? PROVIDER_LABELS[p] ?? p : 'calendar');

	let status = $state<CalendarStatus | null>(null);
	let loading = $state(true);
	let error = $state('');
	let busy = $state(false);
	let justConnected = $state(false);
	// Set when a connect attempt came back refused by the plan (?limit=calendars).
	let limitRefused = $state(false);
	let upgradable = $state(false);
	let disconnectOpen = $state(false);
	// The connection object, not its id: the id is recreated on every OAuth token refresh
	// (which opening the calendar picker can trigger), so a stale one strands the request.
	// Both endpoints key on provider + account_email instead.
	let pendingDisconnect = $state<CalendarConnection | null>(null);

	const providers = $derived(status?.providers ?? []);
	const connections = $derived(status?.connections ?? []);

	// Zoom is a separate, per-host meeting-link connection (not a calendar).
	let zoom = $state<ZoomStatus | null>(null);
	let zoomJustConnected = $state(false);
	let zoomDisconnecting = $state(false);
	let zoomDisconnectOpen = $state(false);

	async function load() {
		try {
			status = await api.get<CalendarStatus>('/v1/calendar/status');
		} catch (e: any) {
			error = e.message;
		} finally {
			loading = false;
		}
	}

	async function loadZoom() {
		try {
			zoom = await api.get<ZoomStatus>('/v1/zoom/status');
		} catch {
			zoom = null;
		}
	}

	onMount(() => {
		justConnected = $page.url.searchParams.get('connected') === 'true';
		zoomJustConnected = $page.url.searchParams.get('zoom') === 'connected';
		limitRefused = $page.url.searchParams.get('limit') === 'calendars';
		load();
		// The Upgrade button beside the limit sentence (spec step 3): only where upgrading is offered.
		api.get<BillingView>('/v1/billing').then((v) => (upgradable = canUpgrade(v))).catch(() => {});
		loadZoom();
	});

	// Per-account calendar picker: which of an account's calendars are checked for conflicts.
	// Loaded lazily when a connection's "Manage calendars" section is expanded.
	let pickerConnId = $state<string | null>(null);
	let pickerCals = $state<CalendarPick[]>([]);
	let pickerLoading = $state(false);
	let pickerSaving = $state(false);
	let pickerErr = $state('');
	// Connection ids whose provider reported a dead OAuth grant (409) — flagged for reconnect.
	let reauthNeeded = $state<Set<string>>(new Set());

	// The picker is keyed on account identity (provider + account_email), not the connection id —
	// listing calendars can refresh the OAuth token, which recreates the connection row under a
	// new id and would strand a stale id on save.
	async function togglePicker(c: CalendarConnection) {
		if (pickerConnId === c.id) {
			pickerConnId = null;
			return;
		}
		pickerConnId = c.id;
		pickerCals = [];
		pickerErr = '';
		pickerLoading = true;
		try {
			const q = new URLSearchParams({ provider: c.provider, account: c.account_email ?? '' });
			const res = await api.get<{ calendars: CalendarPick[] }>(
				`/v1/calendar/connections/${c.id}/calendars?${q}`
			);
			pickerCals = res.calendars ?? [];
			if (reauthNeeded.has(c.id)) {
				const s = new Set(reauthNeeded);
				s.delete(c.id);
				reauthNeeded = s; // recovered after a reconnect
			}
		} catch (e: any) {
			if (e?.status === 409) reauthNeeded = new Set(reauthNeeded).add(c.id);
			pickerErr = e.message || 'Could not load calendars for this account.';
		} finally {
			pickerLoading = false;
		}
	}

	// Exclusive within this account's list, but clearable: selecting the current
	// destination again removes it (plain radios can't express "none", and the
	// backend accepts a save with no destination — writes then fall back to the
	// account's bound calendar). The backend clears the flag across every other
	// account when it saves, so the UI only has to keep this list consistent.
	function pickDestination(chosen: CalendarPick) {
		pickerCals = pickerCals.map((c) => ({ ...c, is_destination: c.id === chosen.id }));
	}

	function toggleDestination(chosen: CalendarPick) {
		if (chosen.is_destination) {
			pickerCals = pickerCals.map((c) => ({ ...c, is_destination: false }));
		} else {
			pickDestination(chosen);
		}
	}

	async function savePicker(c: CalendarConnection) {
		pickerSaving = true;
		pickerErr = '';
		try {
			await api.put(`/v1/calendar/connections/${c.id}/calendars`, {
				provider: c.provider,
				account_email: c.account_email ?? '',
				calendars: pickerCals
			});
			pickerConnId = null;
			await load();
		} catch (e: any) {
			pickerErr = e.message || 'Could not save calendar selection.';
		} finally {
			pickerSaving = false;
		}
	}

	async function setDestination(c: CalendarConnection) {
		busy = true;
		error = '';
		try {
			await api.post(`/v1/calendar/connections/${c.id}/destination`, {
				provider: c.provider,
				account_email: c.account_email ?? ''
			});
			await load();
		} catch (e: any) {
			error = e.message;
		} finally {
			busy = false;
		}
	}

	function askDisconnect(c: CalendarConnection) {
		pendingDisconnect = c;
		disconnectOpen = true;
	}

	async function doDisconnect() {
		if (!pendingDisconnect) return;
		const c = pendingDisconnect;
		busy = true;
		try {
			const q = new URLSearchParams({ provider: c.provider, account: c.account_email ?? '' });
			await api.del(`/v1/calendar/connections/${c.id}?${q}`);
			await load();
		} catch (e: any) {
			error = e.message;
		} finally {
			busy = false;
			pendingDisconnect = null;
		}
	}

	async function doZoomDisconnect() {
		zoomDisconnecting = true;
		try {
			await api.del('/v1/zoom');
			await loadZoom();
		} catch (e: any) {
			error = e.message;
		} finally {
			zoomDisconnecting = false;
		}
	}
</script>

{#snippet calendarIcon(extra: string)}
	<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 {extra}" aria-hidden="true">
		<rect x="3" y="4" width="18" height="18" rx="2" ry="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/>
	</svg>
{/snippet}

<!-- "Add bookings here": one look for the account-level choice and for each calendar in the
     list, so selected and not selected read the same everywhere on the page. -->
{#snippet bookingsHere(selected: boolean, role: 'radio' | 'checkbox', disabled: boolean, label: string, onpick: () => void, extra: string)}
	<Button
		variant="outline"
		{role}
		aria-checked={selected}
		aria-label={label}
		{disabled}
		onclick={onpick}
		data-selected={selected}
		class="justify-start gap-2 {selected ? 'border-foreground font-semibold text-foreground ring-1 ring-foreground dark:border-foreground' : 'text-muted-foreground'} {extra}"
	>
		{#if selected}
			<CircleCheckIcon class="fill-primary text-primary-foreground" />
		{:else}
			<CircleIcon />
		{/if}
		<span>Add bookings here</span>
		<span class="ml-auto pl-2 text-xs {selected ? 'font-medium text-foreground' : 'font-normal text-muted-foreground'}">{selected ? 'Selected' : 'Not selected'}</span>
	</Button>
{/snippet}

<ConfirmDialog
	bind:open={disconnectOpen}
	title="Disconnect this calendar?"
	description="Bookmeet will stop checking it for conflicts. If it was your booking calendar, another connected calendar is promoted automatically."
	confirmText="Disconnect"
	cancelText="Keep it connected"
	destructive
	onConfirm={doDisconnect}
/>

<ConfirmDialog
	bind:open={zoomDisconnectOpen}
	title="Disconnect Zoom?"
	description="New Zoom-located bookings assigned to you won't get an auto-generated meeting link."
	confirmText="Disconnect"
	cancelText="Keep it connected"
	destructive
	onConfirm={doZoomDisconnect}
/>

<svelte:head><title>Calendar — Bookmeet</title></svelte:head>

<div class="mb-6">
	<h1 class="text-2xl font-semibold tracking-tight">Calendar</h1>
	<p class="mt-1 text-sm text-muted-foreground">Bookmeet checks your calendars for conflicts and adds new bookings to one of them.</p>
</div>

{#if error}
	<p class="mb-4 rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{error}</p>
{/if}
{#if limitRefused}
	<p data-testid="calendar-limit" class="mb-4 max-w-2xl rounded-md bg-amber-50 px-3 py-2 text-sm text-amber-800 ring-1 ring-inset ring-amber-200 dark:bg-amber-950 dark:text-amber-200 dark:ring-amber-900">
		{status?.limit_reached || 'Your plan connects one calendar account, and one is already connected. To use a different one, disconnect the current one first.'}
		{#if upgradable}
			<a href="{base}/settings/plan" data-testid="upgrade-button" class="ml-1 inline-flex items-center rounded-md bg-foreground px-2.5 py-1 text-xs font-medium text-background">Upgrade to Pro</a>
		{/if}
	</p>
{/if}
{#if justConnected && status?.connected}
	<p class="mb-4 rounded-md bg-green-50 px-3 py-2 text-sm text-green-700 dark:bg-green-950 dark:text-green-200">Calendar connected successfully.</p>
{/if}

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if status?.configured === false}
	<div class="max-w-md rounded-md bg-amber-50 px-3 py-2.5 text-sm text-amber-800 ring-1 ring-inset ring-amber-200 dark:bg-amber-950 dark:text-amber-200 dark:ring-amber-900">
		<p class="font-medium">No calendar provider configured</p>
		<p class="mt-1 text-amber-700 dark:text-amber-300">
			Add Google OAuth credentials in <a href="/admin/settings/google" class="font-medium underline">Settings → Google OAuth</a>,
			or set the Microsoft (Outlook) credentials via environment variables, then restart the server.
		</p>
	</div>
{:else}
	<div class="max-w-xl space-y-6">
		{#if connections.length > 0}
			<!-- Connected accounts, one stacked card each: address, what it is, where bookings go,
			     its calendars, and disconnect last. Exactly one account is the write destination. -->
			<div class="space-y-3" role="radiogroup" aria-label="Account that new bookings are added to">
				{#each connections as c (c.id)}
					{@const open = pickerConnId === c.id}
					<div class="rounded-lg border bg-card p-4" data-calendar-account>
						<div class="flex items-start gap-3">
							{@render calendarIcon('mt-0.5 text-muted-foreground')}
							<div class="min-w-0 flex-1">
								<p class="font-medium wrap-anywhere" data-account-address>{c.account_email || label(c.provider)}</p>
								<p class="mt-0.5 text-xs text-muted-foreground">
									{label(c.provider)} · {c.check_conflicts === false ? 'not checked for conflicts' : 'checked for conflicts'}
								</p>
								{#if reauthNeeded.has(c.id)}
									<p class="mt-0.5 text-xs font-medium text-destructive">Reconnect needed — disconnect and connect again.</p>
								{/if}
							</div>
						</div>

						<div class="mt-4 grid gap-2 sm:grid-cols-2">
							{@render bookingsHere(
								c.is_destination,
								'radio',
								busy,
								`Add bookings to ${c.account_email || label(c.provider)}`,
								() => { if (!c.is_destination) setDestination(c); },
								'h-10 w-full px-3'
							)}
							<Button
								variant="outline"
								class="h-10 w-full justify-between px-3"
								aria-expanded={open}
								aria-controls="calendars-{c.id}"
								onclick={() => togglePicker(c)}
								data-manage-calendars
							>
								Manage calendars
								<ChevronDownIcon class="transition-transform duration-200 {open ? 'rotate-180' : ''}" />
							</Button>
						</div>

						{#if open}
							<div id="calendars-{c.id}" class="mt-2 space-y-3 rounded-md border bg-muted/30 p-3">
								{#if pickerLoading}
									<p class="text-xs text-muted-foreground">Loading calendars…</p>
								{:else if pickerErr}
									<p class="text-xs text-destructive">{pickerErr}</p>
								{:else if pickerCals.length === 0}
									<p class="text-xs text-muted-foreground">No calendars found for this account.</p>
								{:else}
									<p class="text-xs text-muted-foreground">
										Tick the calendars to check for conflicts. Bookings go into one calendar; choose it again to clear it.
									</p>
									<ul class="divide-y">
										{#each pickerCals as cal (cal.id)}
											<li class="flex flex-col gap-2 py-2.5 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between sm:gap-3">
												<div class="flex min-w-0 items-start gap-2.5">
													<Checkbox
														id="cal-{c.id}-{cal.id}"
														class="mt-0.5"
														bind:checked={cal.check_conflicts}
														disabled={pickerSaving}
													/>
													<Label for="cal-{c.id}-{cal.id}" class="block min-w-0 text-sm leading-5 font-normal wrap-anywhere">
														<span class="sr-only">Check for conflicts: </span>{cal.name}
														{#if cal.primary}<span class="ml-1 text-xs text-muted-foreground">(primary)</span>{/if}
														{#if !cal.writable}<span class="ml-1 text-xs text-muted-foreground">(read-only)</span>{/if}
													</Label>
												</div>
												<!-- One destination per account in the UI; the API enforces one per user
												     across all accounts and moves the account-level destination to match.
												     A checkbox role (not a radio) so the choice can be cleared again. -->
												{#if cal.writable}
													{@render bookingsHere(
														cal.is_destination,
														'checkbox',
														pickerSaving,
														`Write bookings into ${cal.name} (select again to clear)`,
														() => toggleDestination(cal),
														'ml-6.5 sm:ml-0 sm:w-[17rem] sm:shrink-0'
													)}
												{/if}
											</li>
										{/each}
									</ul>
									<div class="flex flex-wrap items-center gap-2 pt-1">
										<Button onclick={() => savePicker(c)} disabled={pickerSaving}>
											{pickerSaving ? 'Saving…' : 'Save'}
										</Button>
										<Button variant="ghost" onclick={() => (pickerConnId = null)} disabled={pickerSaving}>Keep it as is</Button>
									</div>
								{/if}
							</div>
						{/if}

						<div class="mt-3 border-t pt-2">
							<Button variant="ghost" size="sm" class="-ml-2.5 border-0 text-muted-foreground" onclick={() => askDisconnect(c)} disabled={busy}>Disconnect</Button>
						</div>
					</div>
				{/each}
			</div>
		{/if}

		<!-- Connect (another) calendar -->
		{#if $authStatus.demo_mode}
			<p class="text-sm text-muted-foreground">Calendar connect is disabled in the demo.</p>
		{:else}
		<div class="space-y-2">
			<p class="text-sm font-medium">{connections.length > 0 ? 'Connect another calendar' : 'Connect a calendar'}</p>
			{#if status?.limit_reached && !limitRefused}
				<p data-testid="calendar-limit-note" class="max-w-2xl text-xs text-muted-foreground">
					{status.limit_reached}
					{#if upgradable}<a href="{base}/settings/plan" data-testid="upgrade-link" class="ml-1 font-medium text-primary underline underline-offset-2">Upgrade to Pro</a>{/if}
				</p>
			{/if}
			{#each providers as p}
				{#if p === 'caldav'}
					<div class="rounded-lg border bg-card p-4">
						<div class="flex items-center justify-between">
							<div class="flex items-center gap-3">
								<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 text-muted-foreground">
									<rect x="3" y="4" width="18" height="18" rx="2" ry="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/>
								</svg>
								<p class="font-medium">{label('caldav')}</p>
							</div>
							<Button variant={connections.length > 0 ? 'outline' : 'default'} onclick={() => (caldavOpen = !caldavOpen)}>
								{caldavOpen ? 'Close' : 'Connect'}
							</Button>
						</div>
						{#if caldavOpen}
							<form class="mt-4 space-y-3 border-t pt-4" onsubmit={(e) => { e.preventDefault(); connectCaldav(); }}>
								<div class="space-y-1.5">
									<Label for="caldav-preset">Provider</Label>
									<select id="caldav-preset" bind:value={caldavPreset}
										class="flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-sm">
										<option value="icloud">Apple iCloud</option>
										<option value="fastmail">Fastmail</option>
										<option value="custom">Nextcloud / other (custom URL)</option>
									</select>
								</div>
								{#if caldavPreset === 'custom'}
									<div class="space-y-1.5">
										<Label for="caldav-server">Server URL</Label>
										<Input id="caldav-server" type="url" placeholder="https://cloud.example.com/remote.php/dav" bind:value={caldavServer} />
									</div>
								{/if}
								<div class="space-y-1.5">
									<Label for="caldav-user">Username / email</Label>
									<Input id="caldav-user" type="text" autocomplete="username" placeholder="you@icloud.com" bind:value={caldavUser} />
								</div>
								<div class="space-y-1.5">
									<Label for="caldav-pass">App-specific password</Label>
									<Input id="caldav-pass" type="password" autocomplete="off" bind:value={caldavPass} />
									{#if appPwHelp[caldavPreset]}
										<p class="text-xs text-muted-foreground">
											<a class="underline" href={appPwHelp[caldavPreset].href} target="_blank" rel="noopener noreferrer">{appPwHelp[caldavPreset].label}</a> — your normal password won't work.
										</p>
									{:else}
										<p class="text-xs text-muted-foreground">Use an app password from your provider, not your login password.</p>
									{/if}
								</div>
								{#if caldavErr}
									<p class="rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{caldavErr}</p>
								{/if}
								<Button type="submit" disabled={caldavBusy}>{caldavBusy ? 'Connecting…' : 'Connect calendar'}</Button>
							</form>
						{/if}
					</div>
				{:else}
					<div class="flex items-center justify-between rounded-lg border bg-card p-4">
						<div class="flex items-center gap-3">
							<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 text-muted-foreground">
								<rect x="3" y="4" width="18" height="18" rx="2" ry="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/>
							</svg>
							<p class="font-medium">{label(p)}</p>
						</div>
						<Button variant={connections.length > 0 ? 'outline' : 'default'} onclick={() => (window.location.href = `/v1/calendar/connect?provider=${p}`)}>Connect</Button>
					</div>
				{/if}
			{/each}
			{#each status?.unconfigured_providers ?? [] as p}
				<div class="flex items-center justify-between rounded-lg border border-dashed bg-muted/20 p-4">
					<div class="flex items-center gap-3">
						<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 text-muted-foreground/60">
							<rect x="3" y="4" width="18" height="18" rx="2" ry="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/>
						</svg>
						<div>
							<p class="font-medium text-muted-foreground">{label(p)}</p>
							<p class="text-xs text-muted-foreground">{$currentUser?.hosted_account ? 'Not available yet' : 'Not set up on this instance'}</p>
						</div>
					</div>
					{#if UNCONFIGURED_SETUP[p] && !$currentUser?.hosted_account}
						<a href={UNCONFIGURED_SETUP[p].href}
							class="text-sm font-medium text-primary underline-offset-2 hover:underline"
							target={UNCONFIGURED_SETUP[p].external ? '_blank' : undefined}
							rel={UNCONFIGURED_SETUP[p].external ? 'noopener noreferrer' : undefined}>
							{UNCONFIGURED_SETUP[p].text}
						</a>
					{/if}
				</div>
			{/each}
			{#if connections.length > 0}
				<p class="text-xs text-muted-foreground">Connect a personal + work calendar (or both providers) so nothing double-books.</p>
			{/if}
		</div>
		{/if}
	</div>
{/if}

<!-- Zoom — per-host meeting links (independent of the calendar) -->
{#if zoom?.configured && !$authStatus.demo_mode}
	<div class="mt-10">
		<h2 class="text-lg font-semibold tracking-tight">Zoom</h2>
		<p class="mt-1 text-sm text-muted-foreground">
			Connect your Zoom account. Bookings with a Zoom location get a Zoom link from your account.
		</p>
		{#if zoomJustConnected && zoom.connected}
			<p class="mt-3 max-w-md rounded-md bg-green-50 px-3 py-2 text-sm text-green-700">Zoom connected successfully.</p>
		{/if}
		<div class="mt-3 max-w-md">
			{#if zoom.connected}
				<div class="flex items-center justify-between rounded-lg border bg-card p-5">
					<div class="flex items-center gap-3">
						<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 text-muted-foreground"><path d="m22 8-6 4 6 4V8Z"/><rect x="2" y="6" width="14" height="12" rx="2"/></svg>
						<div>
							<p class="font-medium">Zoom</p>
							<p class="mt-0.5 inline-flex items-center gap-1.5 text-sm text-green-700">
								<svg xmlns="http://www.w3.org/2000/svg" width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><polyline points="20 6 9 17 4 12"/></svg>
								Connected
							</p>
						</div>
					</div>
					<Button variant="outline" onclick={() => (zoomDisconnectOpen = true)} disabled={zoomDisconnecting}>
						{zoomDisconnecting ? 'Disconnecting…' : 'Disconnect'}
					</Button>
				</div>
			{:else}
				<div class="flex items-center justify-between rounded-lg border bg-card p-5">
					<div class="flex items-center gap-3">
						<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0 text-muted-foreground"><path d="m22 8-6 4 6 4V8Z"/><rect x="2" y="6" width="14" height="12" rx="2"/></svg>
						<p class="font-medium">Zoom</p>
					</div>
					<Button onclick={() => (window.location.href = '/v1/zoom/connect')}>Connect</Button>
				</div>
			{/if}
		</div>
	</div>
{/if}
