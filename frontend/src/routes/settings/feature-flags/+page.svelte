<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { base } from '$app/paths';
	import { api, type FeatureFlagsPage, type FeatureFlagState } from '$lib/api';
	import { currentUser } from '$lib/stores';
	import { Badge } from '$lib/components/ui/badge';
	import { Button } from '$lib/components/ui/button';
	import { Switch } from '$lib/components/ui/switch';
	import * as Select from '$lib/components/ui/select';
	import { toast } from 'svelte-sonner';
	import { createAsyncFlag } from '$lib/async-action.svelte';

	const loadingFlag = createAsyncFlag(true);
	const savingFlag = createAsyncFlag();
	let data = $state<FeatureFlagsPage | null>(null);

	onMount(() => {
		if ($currentUser && !$currentUser.is_owner) {
			void goto(`${base}/settings/profile`);
			return;
		}
		void loadingFlag.run(async () => {
			data = await api.get<FeatureFlagsPage>('/v1/feature-flags');
		}, 'Could not load feature flags');
	});

	// The "everyone" switch as one choice. "default" clears it.
	type EveryoneChoice = 'default' | FeatureFlagState;
	const everyoneLabels: Record<EveryoneChoice, string> = {
		default: 'Default',
		on: 'On for everyone',
		off: 'Off for everyone',
		forced_off: 'Off for everyone, even beta testers'
	};

	function everyoneChoice(key: string): EveryoneChoice {
		return data?.everyone[key] ?? 'default';
	}

	function defaultWords(isDefaultOn: boolean): string {
		return isDefaultOn ? 'Default: on for everyone' : 'Default: on for you only';
	}

	async function set(key: string, userId: string, state: EveryoneChoice, done: string) {
		await savingFlag.run(async () => {
			data = await api.put<FeatureFlagsPage>(`/v1/feature-flags/${encodeURIComponent(key)}`, {
				user_id: userId,
				state
			});
			toast.success(done);
		}, 'Could not change the flag');
	}
</script>

{#if loadingFlag.active}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if data}
	<div class="max-w-2xl space-y-4">
		<div class="rounded-lg border bg-card p-4 sm:p-6">
			<h2 class="mb-1 text-sm font-semibold">Feature flags</h2>
			<p class="text-xs text-muted-foreground">
				Switch major features on or off for each person, without a release. A new feature starts
				on for you only; turn it on for the people you want to try it. Booking pages and the
				booking tools are never switched off here.
			</p>
		</div>

		{#each data.flags as flag (flag.key)}
			{@const killed = data.everyone[flag.key] === 'forced_off'}
			<div class="rounded-lg border bg-card p-4 sm:p-6" data-flag={flag.key}>
				<div class="mb-4 flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
					<div class="min-w-0">
						<div class="flex flex-wrap items-center gap-2">
							<h3 class="text-sm font-semibold">{flag.name}</h3>
							{#if flag.uses_bookmeet_ai}
								<Badge variant="secondary">Uses BookMeet's AI key</Badge>
							{/if}
						</div>
						<p class="mt-1 text-xs text-muted-foreground">{flag.description}</p>
						<p class="mt-1 text-xs text-muted-foreground">{defaultWords(flag.default)}</p>
					</div>
					<Select.Root
						type="single"
						value={everyoneChoice(flag.key)}
						onValueChange={(v) => {
							if (v && v !== everyoneChoice(flag.key)) {
								void set(flag.key, '', v as EveryoneChoice, `${flag.name}: ${everyoneLabels[v as EveryoneChoice].toLowerCase()}`);
							}
						}}
					>
						<Select.Trigger class="w-full sm:w-64" aria-label={`${flag.name} for everyone`} disabled={savingFlag.active}>
							{everyoneLabels[everyoneChoice(flag.key)]}
						</Select.Trigger>
						<Select.Content>
							{#each Object.entries(everyoneLabels) as [value, label]}
								<Select.Item {value} {label}>{label}</Select.Item>
							{/each}
						</Select.Content>
					</Select.Root>
				</div>

				{#if killed}
					<p class="mb-3 text-xs font-medium text-destructive">
						Off for everyone. Personal switches are kept and come back when this is lifted.
					</p>
				{/if}

				<ul class="divide-y">
					{#each data.people as person (person.id)}
						{@const own = person.set[flag.key]}
						<li class="flex items-center justify-between gap-4 py-2.5">
							<div class="min-w-0">
								<p class="truncate text-sm font-medium">
									{person.name}{person.is_owner ? ' (you)' : ''}
								</p>
								<p class="truncate text-xs text-muted-foreground">
									{person.email} · {own ? 'set for them' : 'follows everyone'}
								</p>
							</div>
							<div class="flex shrink-0 items-center gap-2">
								{#if own}
									<Button
										variant="ghost"
										size="sm"
										disabled={savingFlag.active}
										onclick={() => set(flag.key, person.id, 'default', `${flag.name}: ${person.name} follows everyone again`)}
									>
										Reset
									</Button>
								{/if}
								<Switch
									checked={person.on[flag.key]}
									disabled={savingFlag.active || killed}
									aria-label={`${flag.name} for ${person.name}`}
									onCheckedChange={(v) =>
										set(flag.key, person.id, v ? 'on' : 'off', `${flag.name} ${v ? 'on' : 'off'} for ${person.name}`)}
								/>
							</div>
						</li>
					{/each}
				</ul>
			</div>
		{/each}
	</div>
{/if}
