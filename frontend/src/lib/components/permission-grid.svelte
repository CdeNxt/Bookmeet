<script lang="ts">
	// The console's checkboxes: one row per area of the server's permission list, one box
	// per action. Rows stack, so it works on a phone. It only draws and reports ticks; the
	// server decides what may be given.
	import { Checkbox } from '$lib/components/ui/checkbox';
	import { type PermissionArea, actionWord, permKey } from '$lib/console';

	let {
		areas,
		ticked,
		group = null,
		locked,
		onToggle,
		idPrefix
	}: {
		areas: PermissionArea[];
		ticked: (perm: string) => boolean;
		/** The chosen group's boxes. A box that differs from them is marked. */
		group?: string[] | null;
		/** True for a box this viewer cannot tick. */
		locked: (perm: string) => boolean;
		onToggle: (perm: string, on: boolean) => void;
		idPrefix: string;
	} = $props();

	const differs = (perm: string) => group !== null && ticked(perm) !== group.includes(perm);
</script>

<div class="divide-y rounded-lg border">
	{#each areas as area (area.key)}
		<fieldset class="px-3 py-2.5 sm:flex sm:items-start sm:justify-between sm:gap-4">
			<legend class="sr-only">{area.label}</legend>
			<p class="text-sm font-medium sm:pt-1" aria-hidden="true">{area.label}</p>
			<div class="mt-1 flex flex-wrap gap-x-4 gap-y-1 sm:mt-0 sm:justify-end">
				{#each area.actions as action (action)}
					{@const perm = permKey(area.key, action)}
					{@const id = `${idPrefix}-${area.key}-${action}`}
					<div
						class={differs(perm)
							? 'flex min-h-8 items-center gap-2 rounded-md bg-amber-100 px-2 text-amber-950 dark:bg-amber-950 dark:text-amber-100'
							: 'flex min-h-8 items-center gap-2 px-2'}
					>
						<Checkbox
							{id}
							checked={ticked(perm)}
							disabled={!ticked(perm) && locked(perm)}
							aria-label={`${area.label}: ${actionWord(action)}`}
							onCheckedChange={(v) => onToggle(perm, v === true)}
						/>
						<label for={id} class={!ticked(perm) && locked(perm) ? 'text-sm text-muted-foreground' : 'text-sm'}>
							{actionWord(action)}
							{#if differs(perm)}
								<span class="text-xs">({ticked(perm) ? 'added for them' : 'removed for them'})</span>
							{/if}
						</label>
					</div>
				{/each}
			</div>
		</fieldset>
	{/each}
</div>
