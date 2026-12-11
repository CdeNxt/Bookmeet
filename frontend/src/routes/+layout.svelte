<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { page } from '$app/stores';
	import { afterNavigate, goto } from '$app/navigation';
	import { base } from '$app/paths';
	import '../app.css';
	import { api, type User } from '$lib/api';
	import { currentUser, authStatus, type AuthStatus } from '$lib/stores';
	import { prefs, prefsFromUser } from '$lib/prefs';
	import { Toaster } from '$lib/components/ui/sonner';
	import { Button, buttonVariants } from '$lib/components/ui/button';
	import * as Dialog from '$lib/components/ui/dialog';
	import * as Sheet from '$lib/components/ui/sheet';
	import DemoBanner from '$lib/components/demo-banner.svelte';
	import SupportBanner from '$lib/components/support-banner.svelte';
	import BookingLinkBar from '$lib/components/booking-link-bar.svelte';
	import { consoleDoor } from '$lib/console-door';
	import { type ConsoleMe, consoleMe, can } from '$lib/console';
	import type { Snippet } from 'svelte';

	let { children }: { children: Snippet } = $props();

	let checking = $state(true);
	let reportOpen = $state(false);
	// The phone-width navigation drawer. Below `md` the sidebar is not in the page at all;
	// the same contents open in a Sheet from the top bar's menu button.
	let navOpen = $state(false);
	afterNavigate(() => (navOpen = false));
	let recordingsConfigured = $state(false);
	let assistantOn = $state(false);
	let version = $state('');
	// On the operator console's own listener (over Tailscale) there is no customer app:
	// no sign-in, no navigation, only the console page. Who is asking comes from Tailscale.
	const consoleLogin = $derived($consoleMe?.login ?? '');
	let consoleVia = $state('Tailscale');
	// Set to the person's name once a "Sign in as" session is ended from its banner.
	let supportClosed = $state('');

	const ISSUES_URL = 'https://github.com/CdeNxt/Bookmeet/issues';
	const NEW_ISSUE_URL = 'https://github.com/CdeNxt/Bookmeet/issues/new/choose';
	const RELEASES_URL = 'https://github.com/CdeNxt/Bookmeet/commits/bookmeet';

	const isLogin = $derived($page.route.id === '/login');
	// The console's pages: its list, and one page per customer.
	const onConsolePage = $derived(($page.route.id ?? '').startsWith('/console'));
	const isPublicRoute = $derived(
		$page.route.id === '/login' ||
		$page.route.id === '/claim' ||
		$page.route.id === '/forgot-password' ||
		$page.route.id === '/reset-password' ||
		$page.route.id === '/invite/[token]'
	);

	const navItems = [
		{
			section: 'Scheduling',
			href: `${base}/`,
			label: 'Home',
			adminOnly: false,
			exact: true,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 9l9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/></svg>`
		},
		{
			section: 'Scheduling',
			href: `${base}/event-types`,
			label: 'Event Types',
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="18" rx="2" ry="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/></svg>`
		},
		{
			section: 'Scheduling',
			href: `${base}/availability`,
			label: 'Availability',
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><polyline points="12 6 12 12 16 14"/></svg>`
		},
		{
			section: 'Scheduling',
			href: `${base}/bookings`,
			label: 'Bookings',
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><line x1="8" y1="6" x2="21" y2="6"/><line x1="8" y1="12" x2="21" y2="12"/><line x1="8" y1="18" x2="21" y2="18"/><line x1="3" y1="6" x2="3.01" y2="6"/><line x1="3" y1="12" x2="3.01" y2="12"/><line x1="3" y1="18" x2="3.01" y2="18"/></svg>`
		},
		{
			section: 'Scheduling',
			// Lives in Settings since step 5b; kept here until Jason decides (step 7).
			href: `${base}/settings/calendars`,
			label: 'Calendar',
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="4" width="18" height="18" rx="2" ry="2"/><line x1="16" y1="2" x2="16" y2="6"/><line x1="8" y1="2" x2="8" y2="6"/><line x1="3" y1="10" x2="21" y2="10"/><rect x="8" y="14" width="2" height="2"/><rect x="13" y="14" width="2" height="2"/></svg>`
		},
		{
			section: 'Scheduling',
			href: `${base}/personal-links`,
			label: 'Personal links',
			adminOnly: false,
			requiresFeature: 'assistant',
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/></svg>`
		},
		{
			section: 'Team',
			href: `${base}/recordings`,
			label: 'Recordings',
			adminOnly: true,
			requiresFeature: 'recordings',
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="23 7 16 12 23 17 23 7"/><rect x="1" y="5" width="15" height="14" rx="2" ry="2"/></svg>`
		},
		{
			section: 'Team',
			href: `${base}/members`,
			label: 'Members',
			notHosted: true,
			adminOnly: true,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17 21v-2a4 4 0 0 0-4-4H5a4 4 0 0 0-4 4v2"/><circle cx="9" cy="7" r="4"/><path d="M23 21v-2a4 4 0 0 0-3-3.87"/><path d="M16 3.13a4 4 0 0 1 0 7.75"/></svg>`
		},
		{
			section: 'Team',
			href: `${base}/teams`,
			label: 'Teams',
			notHosted: true,
			adminOnly: true,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14 19a6 6 0 0 0-12 0"/><circle cx="8" cy="9" r="4"/><path d="M22 19a6 6 0 0 0-6-6 4 4 0 1 0-3-7"/></svg>`
		},
		{
			section: 'Developer',
			href: `${base}/api-keys`,
			label: 'API Keys',
			notHosted: true,
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 2l-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 7.777-7.777zm0 0L15.5 7.5m0 0l3 3L22 7l-3-3m-3.5 3.5L19 4"/></svg>`
		},
		{
			section: 'Developer',
			href: `${base}/settings/apps`,
			label: 'Connected apps',
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/></svg>`
		},
		{
			section: 'Developer',
			href: `${base}/webhooks`,
			label: 'Webhooks',
			notHosted: true,
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.73 21a2 2 0 0 1-3.46 0"/></svg>`
		},
		{
			section: null,
			href: `${base}/settings`,
			label: 'Settings',
			adminOnly: false,
			icon: `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.68 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.68a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>`
		}
	];

	const visibleNavItems = $derived(
		navItems.filter(
			(item) =>
				(!item.adminOnly || $currentUser?.is_admin) &&
				// A hosted account sees Scheduling, Connected apps and its own settings (the server
				// refuses the rest on its own).
				(!item.notHosted || !$currentUser?.hosted_account) &&
				!($authStatus.demo_mode && item.label === 'Calendar') &&
				(item.requiresFeature !== 'recordings' || recordingsConfigured) &&
				(item.requiresFeature !== 'assistant' || assistantOn)
		)
	);

	onMount(async () => {
		if (consoleDoor) {
			try {
				const who = await api.get<ConsoleMe>('/v1/console/whoami');
				consoleMe.set(who);
				consoleVia = who.door === 'cloudflare' ? 'Cloudflare' : 'Tailscale';
			} catch {
				// The page says "not found" on its own when the server refuses.
			}
			if (!onConsolePage) await goto(`${base}/console`, { replaceState: true });
			checking = false;
			return;
		}
		if (isPublicRoute) {
			checking = false;
			return;
		}
		try {
			const me = await api.get<User>('/v1/users/me');
			currentUser.set(me);
			prefs.set(prefsFromUser(me));
			if (me.is_admin && !me.hosted_account) {
				try {
					const lk = await api.get<{ configured: boolean }>('/v1/settings/livekit');
					recordingsConfigured = lk.configured;
				} catch {
					// Non-critical — Recordings just stays hidden from nav.
				}
			}
		} catch {
			window.location.href = '/admin/login';
			return;
		}
		try {
			assistantOn = (await api.get<{ enabled: boolean }>('/v1/settings/assistant')).enabled;
		} catch {
			// Non-critical — Personal links just stays hidden from nav.
		}
		try {
			authStatus.set(await api.get<AuthStatus>('/v1/auth/status'));
		} catch {
			// Non-critical — the demo banner and calendar/Zoom hiding just won't show.
		}
		try {
			const v = await api.get<{ version: string }>('/version');
			version = v.version;
		} catch {
			// Non-critical - the sidebar version link just won't show.
		}
		checking = false;
	});

	async function logout() {
		await fetch('/v1/auth/logout', { method: 'POST', credentials: 'same-origin' });
		window.location.href = '/admin/login';
	}

	function initials(name: string) {
		return name
			.split(' ')
			.map((p) => p[0])
			.join('')
			.toUpperCase()
			.slice(0, 2);
	}
</script>

<Toaster position="bottom-right" />

<!-- The sidebar's contents, drawn twice: in the fixed column on wide screens and in the
     slide-in drawer on a phone (`drawer`: larger tap targets, room for the close button). -->
{#snippet sidebarBody(drawer: boolean)}
	<!-- User section -->
	<a href="{base}/settings/profile" onclick={() => (navOpen = false)} class="flex items-center gap-3 border-b border-sidebar-border px-4 py-3 hover:bg-sidebar-accent/60 transition-colors {drawer ? 'pr-14' : ''}">
		<!-- Fixed-size clip container: the image fills it and is clipped by the
		     parent's overflow-hidden (not its own border-radius). A rounded,
		     object-cover image on its own composited layer gets mis-painted by
		     Chrome — a smeared tile over the sidebar — when the main panel
		     repaints on scroll; clipping via the parent box prevents that. -->
		<span class="flex h-7 w-7 shrink-0 items-center justify-center overflow-hidden rounded-full bg-primary text-xs font-semibold text-primary-foreground">
			{#if $currentUser?.avatar_url}
				<img src={$currentUser.avatar_url} alt={$currentUser.name} class="h-full w-full object-cover" />
			{:else}
				{initials($currentUser?.name ?? 'U')}
			{/if}
		</span>
		<div class="min-w-0 flex-1">
			<p class="truncate text-sm font-medium text-sidebar-foreground">{$currentUser?.name ?? ''}</p>
		</div>
	</a>

	<!-- Nav -->
	<nav class="min-h-0 flex-1 space-y-0.5 overflow-y-auto p-2">
		{#each visibleNavItems as item, i}
			{#if item.section && item.section !== visibleNavItems[i - 1]?.section}
				<p class="mb-1 px-2.5 text-xs font-semibold uppercase tracking-wide text-sidebar-foreground/40 first:mt-0 mt-4">
					{item.section}
				</p>
			{:else if !item.section && visibleNavItems[i - 1]?.section}
				<div class="my-2 border-t border-sidebar-border"></div>
			{/if}
			<!-- The longest matching address wins, so Calendar and Connected apps (inside
			     Settings since step 5b) light up alone, not with Settings too. -->
			{@const active = item.exact
				? $page.url.pathname === item.href || $page.url.pathname === base
				: $page.url.pathname.startsWith(item.href) &&
					!visibleNavItems.some((o) => o !== item && o.href.length > item.href.length && o.href.startsWith(item.href) && $page.url.pathname.startsWith(o.href))}
			<a
				href={item.href}
				onclick={() => (navOpen = false)}
				class="flex items-center gap-2.5 rounded-md px-2.5 text-sm font-medium transition-colors {drawer ? 'py-2.5' : 'py-2'}
					{active
						? 'bg-sidebar-accent text-sidebar-accent-foreground'
						: 'text-sidebar-foreground/70 hover:bg-sidebar-accent/60 hover:text-sidebar-accent-foreground'}"
			>
				<span class="shrink-0 {active ? 'opacity-100' : 'opacity-60'}">{@html item.icon}</span>
				{item.label}
			</a>
		{/each}
	</nav>

	<!-- Footer -->
	<div class="border-t border-sidebar-border p-2">
		<button
			onclick={() => { navOpen = false; reportOpen = true; }}
			class="flex w-full items-center gap-2.5 rounded-md px-2.5 text-xs font-medium text-sidebar-foreground/45 {drawer ? 'py-2.5' : 'py-1.5'} transition-colors hover:bg-sidebar-accent/60 hover:text-sidebar-foreground/70"
		>
			<svg xmlns="http://www.w3.org/2000/svg" width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0">
				<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>
			</svg>
			Report an issue
		</button>
		<button
			onclick={logout}
			class="flex w-full items-center gap-2.5 rounded-md px-2.5 text-sm font-medium text-sidebar-foreground/60 {drawer ? 'py-2.5' : 'py-2'} transition-colors hover:bg-sidebar-accent/60 hover:text-sidebar-accent-foreground"
		>
			<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="shrink-0">
				<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/>
				<polyline points="16 17 21 12 16 7"/>
				<line x1="21" y1="12" x2="9" y2="12"/>
			</svg>
			Sign out
		</button>
		{#if version}
			<a
				href={RELEASES_URL}
				target="_blank"
				rel="noopener noreferrer"
				class="mt-1 block px-2.5 py-1 text-xs text-sidebar-foreground/35 transition-colors hover:text-sidebar-foreground/60"
			>
				{version}
			</a>
		{/if}
	</div>
{/snippet}

{#if consoleDoor}
	<div class="flex h-full flex-col">
		<header class="border-b border-border bg-background">
			<div class="mx-auto flex max-w-4xl flex-wrap items-center justify-between gap-x-3 gap-y-1 px-4 py-3 md:px-8">
				<div class="flex items-center gap-3">
					<a href={`${base}/console`} class="text-sm font-semibold">BookMeet console</a>
					{#if can($consoleMe, 'staff.view')}
						<a href={`${base}/console/staff`} class={buttonVariants({ variant: 'outline', size: 'sm' })}>Staff</a>
					{/if}
				</div>
				{#if consoleLogin}
					<p class="min-w-0 truncate text-xs text-muted-foreground">Over {consoleVia} as {consoleLogin}</p>
				{/if}
			</div>
		</header>
		<main class="min-w-0 flex-1 overflow-y-auto bg-background">
			<div class="mx-auto max-w-4xl px-4 pb-8 pt-6 md:px-8">
				{#if !checking && onConsolePage}
					{#if $consoleMe?.owner_setting_differs}
						<div class="mb-6 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900 dark:border-amber-700 dark:bg-amber-950 dark:text-amber-100" role="status">
							<p class="font-medium">The server's owner setting names someone else</p>
							<p class="mt-1">
								BOOKMEET_OPERATOR_EMAIL does not match the owner on record. You are still the owner, and
								that address gets no owner access. Correct the setting on the server.
							</p>
						</div>
					{/if}
					{@render children()}
				{/if}
			</div>
		</main>
	</div>
{:else if supportClosed}
	<!-- "End support session" was pressed: this tab is signed out and has nowhere to go
	     back to. The operator's console is another site, over Tailscale. -->
	<div class="flex h-full items-center justify-center p-6">
		<div class="max-w-sm rounded-lg border bg-card p-6 text-center" role="status">
			<p class="font-medium">Support session ended</p>
			<p class="mt-2 text-sm text-muted-foreground">
				You are no longer signed in as {supportClosed}. The end is in the console's log. You can close
				this tab.
			</p>
			<a href="/admin/login" class={buttonVariants({ variant: 'outline', size: 'sm' }) + ' mt-4'}>Go to sign-in</a>
		</div>
	</div>
{:else if isPublicRoute}
	{@render children()}
{:else if checking}
	<div class="flex h-full items-center justify-center text-sm text-muted-foreground">
		Loading…
	</div>
{:else}
	<div class="flex h-full flex-col">
	{#if $authStatus.demo_mode}
		<DemoBanner />
	{/if}
	{#if $currentUser?.support}
		<SupportBanner
			user={$currentUser.name}
			organisation={$currentUser.support.organisation}
			onEnded={(name) => (supportClosed = name)}
		/>
	{/if}
	<div class="flex flex-1 overflow-hidden">
		<!-- Sidebar: a fixed column from `md` up; on a phone it is the drawer below. -->
		<aside class="hidden w-56 shrink-0 flex-col border-r border-sidebar-border bg-sidebar md:flex">
			{@render sidebarBody(false)}
		</aside>

		<!-- Main content -->
		<main class="min-w-0 flex-1 overflow-y-auto bg-background">
			<!-- On a phone this row is the top bar: it stays put while the page scrolls and
			     holds the menu button. From `md` up it is only the booking link, as before. -->
			<div data-topbar class="sticky top-0 z-30 border-b border-border bg-background/90 backdrop-blur md:static md:z-auto md:border-0 md:bg-transparent md:backdrop-blur-none">
				<div class="mx-auto flex max-w-4xl items-center justify-between gap-3 px-3 py-2 md:justify-end md:px-8 md:pb-0 md:pt-4">
					<Button
						variant="ghost"
						size="icon-lg"
						class="size-10 md:hidden"
						aria-label="Open menu"
						aria-expanded={navOpen}
						onclick={() => (navOpen = true)}
					>
						<svg class="size-5" xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><line x1="4" y1="6" x2="20" y2="6"/><line x1="4" y1="12" x2="20" y2="12"/><line x1="4" y1="18" x2="20" y2="18"/></svg>
					</Button>
					<BookingLinkBar />
				</div>
			</div>
			<div class="mx-auto max-w-4xl px-4 pb-8 pt-4 md:px-8 md:pt-3">
				{@render children()}
			</div>
		</main>
	</div>
	</div>

	<Sheet.Root bind:open={navOpen}>
		<Sheet.Content side="left" class="w-72 max-w-[85vw] border-sidebar-border bg-sidebar" aria-describedby={undefined}>
			<Sheet.Title class="sr-only">Menu</Sheet.Title>
			{@render sidebarBody(true)}
		</Sheet.Content>
	</Sheet.Root>

	<Dialog.Root bind:open={reportOpen}>
		<Dialog.Content class="max-w-md">
			<Dialog.Header>
				<Dialog.Title>Report an issue</Dialog.Title>
				<Dialog.Description>
					Please <strong>search the existing issues first</strong> — it may already be reported or being
					worked on. The tracker is for <strong>reproducible bugs</strong> in Bookmeet; for setup help or
					“how do I…” questions, please use Discussions instead.
				</Dialog.Description>
			</Dialog.Header>
			<Dialog.Footer class="gap-2 sm:justify-between">
				<a
					href={ISSUES_URL}
					target="_blank"
					rel="noopener noreferrer"
					onclick={() => (reportOpen = false)}
					class={buttonVariants({ variant: 'outline' })}
				>
					Search existing issues
				</a>
				<a
					href={NEW_ISSUE_URL}
					target="_blank"
					rel="noopener noreferrer"
					onclick={() => (reportOpen = false)}
					class={buttonVariants()}
				>
					Report a bug
				</a>
			</Dialog.Footer>
		</Dialog.Content>
	</Dialog.Root>
{/if}
