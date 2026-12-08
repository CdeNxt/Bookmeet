<!-- Modified by BookMeet, a fork of Calnode (Apache-2.0). See MODIFICATIONS.md. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { api, type Booking } from '$lib/api';
	import { Button } from '$lib/components/ui/button';
	import { Input } from '$lib/components/ui/input';
	import { DatePicker } from '$lib/components/ui/date-picker';
	import * as Select from '$lib/components/ui/select';
	import BookingCard from '$lib/components/bookings/BookingCard.svelte';
	import BookingReschedule from '$lib/components/bookings/BookingReschedule.svelte';
	import BookingCancelDialog from '$lib/components/bookings/BookingCancelDialog.svelte';
	import { toast } from 'svelte-sonner';
	import {
		ALL_GROUPS, BOOKING_GROUPS, DATE_RANGES, cleanCounts, cleanView, datesOn, hiddenMatches, isAll, listQuery,
		moneyWords, rangeLabel, toggleGroup, viewWords,
		type BookingGroup, type DateRange, type GroupCounts
	} from '$lib/bookings';
	import { whenWords } from '$lib/personal-links';

	// A person's own bookings: the ones they host. Nobody's role shows anyone else's.
	let items: Booking[] = $state([]);
	let loading = $state(true);
	let error = $state('');

	// The chips the person chose. Theirs, saved on the server, so it is the same on their
	// phone and their laptop. Until the first answer arrives the server is asked for the
	// saved choice itself.
	let view = $state<BookingGroup[]>(cleanView(null));
	let viewKnown = false;
	// Their one tap to look in every group when the chosen ones hold no match. It lasts for
	// that search only: a new chip, or clearing the search and dates, puts the chips back.
	let everywhere = $state(false);

	// Searching, the dates and paging all happen on the server: the list is paged, so a
	// search in the browser would only ever search the page on screen.
	let search = $state('');
	let range = $state<DateRange>('');
	let from = $state('');
	let to = $state('');

	const PAGE_SIZE = 25;
	let offset = $state(0);
	let total = $state(0);
	let counts = $state<GroupCounts>(cleanCounts(null));

	const narrowed = $derived(search.trim() !== '' || datesOn({ range, from, to }));
	const shown = $derived(everywhere && narrowed ? ALL_GROUPS : view);
	const pageStart = $derived(total === 0 ? 0 : offset + 1);
	const pageEnd = $derived(Math.min(offset + items.length, total));
	const noneAnywhere = $derived(counts.upcoming + counts.past + counts.cancelled === 0);

	// Moving and cancelling are shared with the Personal links page
	// ($lib/components/bookings): one implementation, so the two cannot drift.
	let reschedulingId = $state<string | null>(null);

	type AnswerItem = { label: string; type: string; value: string };
	let expandedId = $state<string | null>(null);
	let answersCache: Record<string, AnswerItem[]> = $state({});
	let answersLoading: Record<string, boolean> = $state({});

	async function toggleExpand(id: string) {
		if (expandedId === id) { expandedId = null; return; }
		expandedId = id;
		if (answersCache[id] === undefined) {
			answersLoading[id] = true;
			try {
				const res = await api.get<{ items: AnswerItem[] }>(`/v1/bookings/${id}/answers`);
				answersCache[id] = res.items ?? [];
			} catch {
				answersCache[id] = [];
			}
			answersLoading[id] = false;
		}
	}

	// A change to what is asked for can outrun its answer: type a word, then tap a chip a
	// moment later, and the slower first reply would otherwise land last and overwrite the
	// newer one. Only the most recent request is allowed to apply.
	let loadSeq = 0;

	async function load() {
		const seq = ++loadSeq;
		try {
			const res = await api.get<{
				items: Booking[];
				total: number;
				counts: unknown;
				view?: unknown;
			}>(`/v1/bookings?${listQuery({ show: viewKnown ? shown : null, search, range, from, to, limit: PAGE_SIZE, offset })}`);
			if (seq !== loadSeq) return;
			items = res.items ?? [];
			total = res.total ?? 0;
			counts = cleanCounts(res.counts);
			if (!viewKnown) {
				view = cleanView(res.view);
				viewKnown = true;
			}
			error = '';

			// The current page can fall off the end of the list: cancel the only booking
			// on the last page and offset now points past it. Step back to the last real
			// page instead. offset > 0 bounds the recursion.
			if (items.length === 0 && offset > 0 && total > 0) {
				offset = Math.max(0, (Math.ceil(total / PAGE_SIZE) - 1) * PAGE_SIZE);
				await load();
				return;
			}
		} catch (e: any) {
			if (seq !== loadSeq) return;
			error = e.message;
		} finally {
			if (seq === loadSeq) loading = false;
		}
	}

	// Any change to what is being asked for starts again at the first page.
	async function reload() {
		offset = 0;
		reschedulingId = null;
		await load();
	}

	async function chooseView(next: BookingGroup[]) {
		view = next;
		viewKnown = true;
		everywhere = false;
		const listed = reload();
		try {
			await api.put('/v1/bookings/view', { view: next });
		} catch {
			// The choice still holds on this screen; it is only not remembered. A support
			// session is refused here on purpose: it looks, it does not rearrange.
		}
		await listed;
	}

	// Typing asks the server once the person pauses, not on every letter.
	let searchTimer: ReturnType<typeof setTimeout> | undefined;
	function searchChanged() {
		clearTimeout(searchTimer);
		searchTimer = setTimeout(filtersChanged, 250);
	}

	function filtersChanged() {
		if (!narrowed) everywhere = false;
		reload();
	}

	function chooseRange(next: string) {
		range = (next as DateRange) ?? '';
		if (range !== 'custom') from = to = '';
		filtersChanged();
	}

	// The two day pickers are bound; ask again when either changes.
	let askedDays = '|';
	$effect(() => {
		const days = `${from}|${to}`;
		if (range === 'custom' && days !== askedDays) {
			askedDays = days;
			filtersChanged();
		} else if (range !== 'custom') {
			askedDays = '|';
		}
	});

	function clearFilters() {
		clearTimeout(searchTimer);
		search = '';
		range = '';
		from = to = '';
		everywhere = false;
		reload();
	}

	function searchAll() {
		everywhere = true;
		reload();
	}

	async function goTo(newOffset: number) {
		offset = Math.max(0, newOffset);
		await load();
	}

	// Refresh re-fetches in place (no full-page "Loading…" flash) and just spins the button.
	let refreshing = $state(false);
	async function refresh() {
		if (refreshing) return;
		refreshing = true;
		error = '';
		await load();
		refreshing = false;
	}

	onMount(() => {
		load();
		return () => clearTimeout(searchTimer);
	});

	let confirmOpen = $state(false);
	let pendingCancelId = $state<string | null>(null);

	function requestCancel(id: string) {
		pendingCancelId = id;
		confirmOpen = true;
	}

	async function changed(message: string) {
		reschedulingId = null;
		toast.success(message);
		await load();
	}

	const payLabel: Record<string, string> = { paid: 'Paid', refunded: 'Refunded', pending: 'Not paid yet' };
</script>

<svelte:head><title>Bookings — Bookmeet</title></svelte:head>

<div class="mb-6 flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-4 md:mb-8">
	<div>
		<h1 class="text-2xl font-semibold tracking-tight">Bookings</h1>
		<p class="mt-1 text-sm text-muted-foreground">Meetings you are hosting: what is coming, what has been, and what was cancelled.</p>
	</div>
	<div class="flex shrink-0 flex-wrap items-center gap-2">
		<Button variant="outline" size="sm" onclick={refresh} disabled={refreshing}>
			<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class={refreshing ? 'animate-spin' : ''} aria-hidden="true"><path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M3 21v-5h5"/></svg>
			Refresh
		</Button>
	</div>
</div>

{#if error}<p class="mb-4 rounded-md bg-destructive/10 px-3 py-2 text-sm text-destructive">{error}</p>{/if}

<!-- "No bookings yet" is a claim about every booking the person has, so it must not be
     shown when the request failed, or when a search or dates are what emptied the list. -->
{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if noneAnywhere && !narrowed && !error}
	<div class="rounded-lg border border-dashed bg-card p-8 text-center sm:p-12">
		<p class="text-sm font-medium">No bookings yet</p>
		<p class="mt-1 text-sm text-muted-foreground">Bookings will appear here once guests schedule time with you.</p>
	</div>
{:else}
	<div class="mb-4 flex flex-col gap-3">
		<!-- One tap each, and more than one can be on. The number is what the chip holds
		     for the search and dates in force. -->
		<div class="flex flex-wrap gap-2" role="group" aria-label="Show bookings that are" data-booking-chips>
			{#each BOOKING_GROUPS as g (g.key)}
				<Button
					size="sm"
					variant={view.includes(g.key) ? 'default' : 'outline'}
					class="rounded-full"
					aria-pressed={view.includes(g.key)}
					onclick={() => chooseView(toggleGroup(view, g.key))}
					data-chip={g.key}
				>{g.label} <span class="tabular-nums opacity-80">({counts[g.key]})</span></Button>
			{/each}
		</div>
		<div class="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
			<Input
				type="search"
				placeholder="Search by guest, email or meeting…"
				aria-label="Search bookings by guest, email or meeting"
				bind:value={search}
				oninput={searchChanged}
				class="sm:max-w-xs"
			/>
			<Select.Root type="single" value={range} onValueChange={chooseRange}>
				<Select.Trigger class="h-9 w-full sm:w-[160px]" aria-label="Dates">{rangeLabel(range)}</Select.Trigger>
				<Select.Content>
					{#each DATE_RANGES as r (r.key)}
						<Select.Item value={r.key} label={r.label}>{r.label}</Select.Item>
					{/each}
				</Select.Content>
			</Select.Root>
			{#if range === 'custom'}
				<div class="flex flex-wrap items-center gap-2" data-pick-dates>
					<span class="text-sm text-muted-foreground">From</span>
					<DatePicker bind:value={from} placeholder="First day" class="w-[150px]" />
					<span class="text-sm text-muted-foreground">to</span>
					<DatePicker bind:value={to} placeholder="Last day" class="w-[150px]" />
				</div>
			{/if}
			{#if narrowed}
				<Button variant="ghost" size="sm" onclick={clearFilters}>Clear</Button>
			{/if}
		</div>
	</div>

	{#if items.length === 0}
		<div class="rounded-lg border bg-card p-8 text-center" data-bookings-empty>
			{#if narrowed}
				<p class="text-sm text-muted-foreground">No matches in {viewWords(shown)}.</p>
				{#if !isAll(shown) && hiddenMatches(counts, shown) > 0}
					<Button variant="outline" size="sm" class="mt-3" onclick={searchAll}>Search all</Button>
				{:else}
					<Button variant="outline" size="sm" class="mt-3" onclick={clearFilters}>Clear search and dates</Button>
				{/if}
			{:else}
				<p class="text-sm text-muted-foreground">No bookings in {viewWords(shown)}.</p>
				<Button variant="outline" size="sm" class="mt-3" onclick={() => chooseView([...ALL_GROUPS])}>Show all</Button>
			{/if}
		</div>
	{:else}
		<div class="divide-y rounded-lg border bg-card" data-bookings-list>
			{#each items as b (b.id)}
				<BookingCard
					booking={b}
					moving={reschedulingId === b.id}
					detailsOpen={expandedId === b.id}
					onmove={() => (reschedulingId = b.id)}
					onclosemove={() => (reschedulingId = null)}
					oncancel={() => requestCancel(b.id)}
					ondetails={() => toggleExpand(b.id)}
				/>

				{#if expandedId === b.id}
					<div class="bg-muted/20 px-4 py-3" id="booking-details-{b.id}" data-booking-details>
						<p class="mb-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">Details</p>
						<dl class="mb-3 space-y-1.5 text-sm">
							<div class="flex flex-col gap-0.5 sm:flex-row sm:gap-4">
								<dt class="shrink-0 font-medium text-foreground sm:w-48">Booked on</dt>
								<dd class="text-muted-foreground">{whenWords(b.created_at)}</dd>
							</div>
							{#if b.payment_status}
								<div class="flex flex-col gap-0.5 sm:flex-row sm:gap-4">
									<dt class="shrink-0 font-medium text-foreground sm:w-48">Payment</dt>
									<dd class="text-muted-foreground">
										{payLabel[b.payment_status] ?? b.payment_status}{#if b.amount_paid_cents} · {moneyWords(b.amount_paid_cents, b.amount_paid_currency)}{/if}
									</dd>
								</div>
							{/if}
							{#if b.physical_location || b.location_value}
								<div class="flex flex-col gap-0.5 sm:flex-row sm:gap-4">
									<dt class="shrink-0 font-medium text-foreground sm:w-48">Location</dt>
									<dd class="break-all text-muted-foreground">
										{#if b.physical_location}<div class="break-words">{b.physical_location}</div>{/if}
										{#if b.location_value && b.location_value !== b.physical_location && /^https?:/.test(b.location_value)}
											<a href={b.location_value} target="_blank" rel="noopener noreferrer" class="text-primary underline">{b.location_value}</a>
										{:else if b.location_value !== b.physical_location}{b.location_value}{/if}
									</dd>
								</div>
							{/if}
						</dl>
						<p class="mb-2 text-xs font-semibold uppercase tracking-wider text-muted-foreground">Intake responses</p>
						{#if answersLoading[b.id]}
							<p class="text-sm text-muted-foreground">Loading…</p>
						{:else if !answersCache[b.id] || answersCache[b.id].length === 0}
							<p class="text-sm text-muted-foreground">No intake responses for this booking.</p>
						{:else}
							<dl class="space-y-2">
								{#each answersCache[b.id] as a}
									<div class="flex flex-col gap-0.5 text-sm sm:flex-row sm:gap-4">
										<dt class="shrink-0 font-medium text-foreground sm:w-48">{a.label}</dt>
										<dd class="break-words text-muted-foreground {a.type !== 'checkbox' ? 'whitespace-pre-wrap' : ''}">
											{#if a.type === 'checkbox'}
												<!-- Liberal comparison on purpose. Checkbox answers are canonicalised to
												     "yes"/"no" on the way in now, but rows created before that landed hold
												     whatever the surface sent - the embed widget sent "Yes". A strict
												     === 'yes' renders those as "No", i.e. the opposite of what the guest
												     ticked, which matters when the question is a consent checkbox. -->
												{['yes', 'true', '1', 'on', 'checked'].includes(String(a.value).trim().toLowerCase()) ? 'Yes' : 'No'}
											{:else}
												{a.value || '—'}
											{/if}
										</dd>
									</div>
								{/each}
							</dl>
						{/if}
					</div>
				{/if}

				{#if reschedulingId === b.id}
					<BookingReschedule
						bookingId={b.id}
						eventTypeSlug={b.event_type_slug ?? ''}
						attendeeName={b.attendees?.[0]?.name ?? ''}
						ondone={() => changed('Booking moved')}
						oncancel={() => (reschedulingId = null)}
					/>
				{/if}
			{/each}
		</div>
		{#if total > PAGE_SIZE}
			<div class="mt-4 flex items-center justify-between gap-4">
				<p class="text-sm text-muted-foreground">Showing {pageStart}–{pageEnd} of {total}</p>
				<div class="flex items-center gap-2">
					<Button variant="outline" size="sm" disabled={offset === 0} onclick={() => goTo(offset - PAGE_SIZE)}>
						Previous
					</Button>
					<Button variant="outline" size="sm" disabled={pageEnd >= total} onclick={() => goTo(offset + PAGE_SIZE)}>
						Next
					</Button>
				</div>
			</div>
		{/if}
	{/if}
{/if}

<BookingCancelDialog
	bind:open={confirmOpen}
	bookingId={pendingCancelId}
	ondone={() => changed('Booking cancelled')}
	onerror={(m) => toast.error(m || 'Could not cancel the booking')}
/>
