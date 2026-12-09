<script lang="ts">
	import { onMount } from 'svelte';
	import { base } from '$app/paths';
	import { api } from '$lib/api';
	import { Button, buttonVariants } from '$lib/components/ui/button';
	import { ConfirmDialog } from '$lib/components/ui/confirm-dialog';
	import { Input } from '$lib/components/ui/input';
	import { Label } from '$lib/components/ui/label';
	import * as Select from '$lib/components/ui/select';
	import PermissionGrid from '$lib/components/permission-grid.svelte';
	import { toast } from 'svelte-sonner';
	import { consoleDoor } from '$lib/console-door';
	import {
		type StaffPage,
		type StaffMember,
		type StaffGroup,
		type StaffLogEntry,
		type ConsoleMe,
		consoleMe,
		when,
		permWords
	} from '$lib/console';

	// Who may use the console, and what each may do. Everything here is checked again by the
	// server on every request; what is greyed or left out is only a courtesy.

	let loading = $state(consoleDoor);
	let data = $state<StaffPage | null>(null);
	let refused = $state(false);

	const holds = (p: string) => data?.you.permissions.includes(p) ?? false;
	const mayGive = (p: string) => data?.you.grantable.includes(p) ?? false;

	onMount(async () => {
		if (!consoleDoor) return;
		try {
			data = await api.get<StaffPage>('/v1/console/staff');
		} catch (e: any) {
			refused = e.status === 403;
		} finally {
			loading = false;
		}
	});

	// ── the one editor open at a time: a person or a group ──
	type Editor = {
		kind: 'person' | 'group';
		id: number; // 0: a new one
		email: string;
		name: string;
		group: number; // a person's group, 0 for none
		own: Record<string, boolean>; // a person's differences from their group
		ticks: string[]; // a group's boxes
		had: string[]; // what was in force when it opened
		copy: string;
		note: string;
	};
	let editor = $state<Editor | null>(null);
	let saving = $state(false);

	const groupOf = (id: number) => data?.groups.find((g) => g.id === id);
	const groupPerms = (id: number) => groupOf(id)?.permissions ?? [];

	function openPerson(p: StaffMember | null) {
		editor = {
			kind: 'person',
			id: p?.id ?? 0,
			email: p?.email ?? '',
			name: '',
			group: p?.group_id ?? 0,
			own: { ...(p?.overrides ?? {}) },
			ticks: [],
			had: p?.permissions ?? [],
			copy: '',
			note: ''
		};
	}

	function openGroup(g: StaffGroup | null) {
		editor = {
			kind: 'group',
			id: g?.id ?? 0,
			email: '',
			name: g?.name ?? '',
			group: 0,
			own: {},
			ticks: [...(g?.permissions ?? [])],
			had: g?.permissions ?? [],
			copy: '',
			note: ''
		};
	}

	function ticked(perm: string): boolean {
		if (!editor) return false;
		if (editor.kind === 'group') return editor.ticks.includes(perm);
		return editor.own[perm] ?? groupPerms(editor.group).includes(perm);
	}

	const locked = (perm: string) => !mayGive(perm) && !(editor?.had.includes(perm) ?? false);

	function toggle(perm: string, on: boolean) {
		if (!editor) return;
		if (editor.kind === 'group') {
			editor.ticks = on ? [...editor.ticks, perm] : editor.ticks.filter((p) => p !== perm);
			return;
		}
		const own = { ...editor.own };
		if (on === groupPerms(editor.group).includes(perm)) delete own[perm];
		else own[perm] = on;
		editor.own = own;
	}

	// "Copy from" a person or a group, as a starting point. A box this viewer cannot give is
	// left unticked, and the note says so.
	function copyFrom(value: string) {
		if (!editor || !data) return;
		const [kind, raw] = value.split(':');
		const id = Number(raw);
		const person = kind === 'person' ? data.staff.find((p) => p.id === id) : undefined;
		const source = person ? person.permissions : groupPerms(id);
		const allowed = source.filter((p) => !locked(p));
		editor.copy = value;
		editor.note = allowed.length < source.length ? 'Some boxes were not copied: you cannot give them.' : '';
		if (editor.kind === 'group') {
			editor.ticks = [...allowed];
			return;
		}
		if (person) editor.group = person.group_id;
		const fromGroup = groupPerms(editor.group);
		const own: Record<string, boolean> = {};
		for (const p of data.areas.flatMap((a) => a.actions.map((action) => `${a.key}.${action}`))) {
			if (allowed.includes(p) !== fromGroup.includes(p)) own[p] = allowed.includes(p);
		}
		editor.own = own;
	}

	function chooseGroup(v: string) {
		if (!editor) return;
		editor.group = Number(v);
		editor.own = {}; // start from the group, then tick or untick for this person
		editor.copy = '';
		editor.note = '';
	}

	const copyLabel = $derived.by(() => {
		const value = editor?.copy ?? '';
		const [kind, raw] = value.split(':');
		if (kind === 'person') return data?.staff.find((p) => p.id === Number(raw))?.email ?? 'Copy from…';
		if (kind === 'group') return groupOf(Number(raw))?.name ?? 'Copy from…';
		return 'Copy from…';
	});

	// What a change answered: the screen as it now is, or, after giving up your own access
	// to it, nothing.
	async function took(answer: StaffPage | { done: boolean }) {
		data = 'staff' in answer ? answer : null;
		refused = !data;
		consoleMe.set(await api.get<ConsoleMe>('/v1/console/whoami').catch(() => null));
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!editor) return;
		saving = true;
		try {
			const ed = editor;
			if (ed.kind === 'person') {
				const body = { email: ed.email, group_id: ed.group, overrides: ed.own };
				await took(ed.id ? await api.put(`/v1/console/staff/${ed.id}`, body) : await api.post('/v1/console/staff', body));
			} else {
				const body = { name: ed.name, permissions: ed.ticks };
				await took(ed.id ? await api.put(`/v1/console/groups/${ed.id}`, body) : await api.post('/v1/console/groups', body));
			}
			editor = null;
			toast.success('Saved');
		} catch (e: any) {
			toast.error(e.message ?? 'Could not save that');
		} finally {
			saving = false;
		}
	}

	// ── removing ──
	let removeOpen = $state(false);
	let removing = $state<{ kind: 'person' | 'group'; id: number; label: string } | null>(null);

	async function remove() {
		if (!removing) return;
		const path = removing.kind === 'person' ? 'staff' : 'groups';
		try {
			await took(await api.del<StaffPage>(`/v1/console/${path}/${removing.id}`));
			editor = null;
		} catch (e: any) {
			toast.error(e.message ?? 'Could not remove that');
		}
	}

	function summary(p: StaffMember): string {
		if (p.owner) return 'Owner · every permission, now and later';
		const group = p.group_id ? (groupOf(p.group_id)?.name ?? 'a group') : 'No group';
		const count = Object.keys(p.overrides).length;
		const differs = p.group_id && count ? ` · differs from the group in ${count} ${count === 1 ? 'box' : 'boxes'}` : '';
		return `${group}${differs}`;
	}

	const holding = (list: string[]) => (list.length ? list.map((p) => permWords(data?.areas ?? [], p)).join(', ') : 'nothing');

	// ── the record ──
	const actionLabel: Record<StaffLogEntry['action'], string> = {
		owner_created: 'Owner recorded',
		staff_added: 'Person added',
		staff_changed: 'Person changed',
		staff_removed: 'Person removed',
		group_created: 'Group made',
		group_changed: 'Group changed',
		group_deleted: 'Group deleted'
	};

	function changeLines(e: StaffLogEntry): string[] {
		const before = e.before;
		const after = e.after;
		if (e.action === 'owner_created') return ['Every permission'];
		if (!before) return [...(after?.group ? [`Group: ${after.group}`] : []), `Has: ${holding(after?.permissions ?? [])}`];
		if (!after) return [`Had: ${holding(before.permissions)}`, ...(before.members?.length ? [`Members: ${before.members.join(', ')}`] : [])];
		const lines: string[] = [];
		if (before.name && before.name !== after.name) lines.push(`Name: ${before.name} → ${after.name}`);
		if ((before.group ?? '') !== (after.group ?? '')) lines.push(`Group: ${before.group || 'none'} → ${after.group || 'none'}`);
		const gave = after.permissions.filter((p) => !before.permissions.includes(p));
		const took = before.permissions.filter((p) => !after.permissions.includes(p));
		if (gave.length) lines.push(`Gave: ${holding(gave)}`);
		if (took.length) lines.push(`Took away: ${holding(took)}`);
		if (after.members?.length) lines.push(`Members: ${after.members.join(', ')}`);
		return lines.length ? lines : ['Same permissions, set differently'];
	}
</script>

<svelte:head><title>{consoleDoor ? 'Staff — BookMeet console' : 'Page not found — BookMeet'}</title></svelte:head>

{#snippet form()}
	{#if editor && data}
		<form class="space-y-4 rounded-lg border-2 border-primary bg-card p-4" onsubmit={save} aria-label={editor.kind === 'person' ? 'Person' : 'Group'}>
			<p class="break-words font-medium">
				{#if editor.kind === 'person'}
					{editor.id ? editor.email : 'Add a person'}
				{:else}
					{editor.id ? `Group: ${groupOf(editor.id)?.name ?? ''}` : 'New group'}
				{/if}
			</p>
			<div class="grid gap-4 sm:grid-cols-2">
				{#if editor.kind === 'person' && !editor.id}
					<div class="space-y-1.5 sm:col-span-2">
						<Label for="staff-email">Email address</Label>
						<Input id="staff-email" type="email" bind:value={editor.email} required autocomplete="off" />
					</div>
				{/if}
				{#if editor.kind === 'group'}
					<div class="space-y-1.5">
						<Label for="group-name">Group name</Label>
						<Input id="group-name" bind:value={editor.name} required maxlength={60} autocomplete="off" />
					</div>
				{:else}
					<div class="space-y-1.5">
						<Label for="staff-group">Group</Label>
						<Select.Root type="single" value={String(editor.group)} onValueChange={chooseGroup}>
							<Select.Trigger id="staff-group" class="w-full">{groupOf(editor.group)?.name ?? 'No group'}</Select.Trigger>
							<Select.Content>
								<Select.Item value="0" label="No group">No group</Select.Item>
								{#each data.groups as g (g.id)}
									<Select.Item value={String(g.id)} label={g.name}>{g.name}</Select.Item>
								{/each}
							</Select.Content>
						</Select.Root>
					</div>
				{/if}
				<div class="space-y-1.5">
					<Label for="copy-from">Start from someone else's boxes</Label>
					<Select.Root type="single" value={editor.copy} onValueChange={copyFrom}>
						<Select.Trigger id="copy-from" class="w-full">{copyLabel}</Select.Trigger>
						<Select.Content>
							{#each data.staff as p (p.id)}
								{#if !(editor.kind === 'person' && p.id === editor.id)}
									<Select.Item value={`person:${p.id}`} label={p.email}>{p.email}</Select.Item>
								{/if}
							{/each}
							{#each data.groups as g (g.id)}
								<Select.Item value={`group:${g.id}`} label={g.name}>Group: {g.name}</Select.Item>
							{/each}
						</Select.Content>
					</Select.Root>
				</div>
			</div>
			{#if editor.note}
				<p class="text-xs text-muted-foreground" role="status">{editor.note}</p>
			{/if}
			{#if editor.kind === 'group' && editor.id && (groupOf(editor.id)?.members ?? 0) > 0}
				<p class="text-xs text-muted-foreground">
					Saving changes what its {groupOf(editor.id)?.members} {groupOf(editor.id)?.members === 1 ? 'member has' : 'members have'}, from their next click.
				</p>
			{/if}
			<PermissionGrid
				areas={data.areas}
				{ticked}
				{locked}
				onToggle={toggle}
				idPrefix="perm"
				group={editor.kind === 'person' && editor.group ? groupPerms(editor.group) : null}
			/>
			{#if !data.you.owner}
				<p class="text-xs text-muted-foreground">You can only give what you have yourself. Only the owner can give Staff and groups.</p>
			{/if}
			<div class="flex flex-wrap gap-2">
				<Button type="submit" disabled={saving}>{saving ? 'Saving…' : 'Save'}</Button>
				<Button type="button" variant="outline" onclick={() => (editor = null)}>Back</Button>
			</div>
		</form>
	{/if}
{/snippet}

{#if loading}
	<p class="py-8 text-sm text-muted-foreground">Loading…</p>
{:else if !data}
	<div class="rounded-lg border bg-card p-8 text-center">
		<p class="text-sm font-medium">{refused ? 'Not allowed' : 'Page not found'}</p>
		{#if consoleDoor}
			<a href={`${base}/console`} class={buttonVariants({ variant: 'outline', size: 'sm' }) + ' mt-4'}>Back to the console</a>
		{/if}
	</div>
{:else}
	<div class="mb-6">
		<h1 class="text-2xl font-semibold tracking-tight">Staff</h1>
		<p class="mt-1 text-sm text-muted-foreground">
			Who can use this console, and what each person can do. A change takes effect on their next click.
		</p>
	</div>

	<div class="mb-3 flex flex-wrap items-center justify-between gap-2">
		<h2 class="text-sm font-semibold uppercase tracking-wide text-muted-foreground">People</h2>
		{#if holds('staff.add') && !(editor?.kind === 'person' && !editor.id)}
			<Button size="sm" onclick={() => openPerson(null)}>Add a person</Button>
		{/if}
	</div>
	{#if editor?.kind === 'person' && !editor.id}
		<div class="mb-4">{@render form()}</div>
	{/if}
	<ul class="space-y-2" aria-label="People">
		{#each data.staff as p (p.id)}
			<li>
				{#if editor?.kind === 'person' && editor.id === p.id}
					{@render form()}
				{:else}
					<div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-lg border bg-card px-4 py-3">
						<div class="min-w-0">
							<p class="break-words text-sm font-medium">{p.email}{p.email === data.you.login ? ' (you)' : ''}</p>
							<p class="break-words text-xs text-muted-foreground">{summary(p)}</p>
							{#if !p.owner}
								<p class="mt-0.5 break-words text-xs text-muted-foreground">Can: {holding(p.permissions)}</p>
							{/if}
						</div>
						{#if !p.owner}
							<div class="flex flex-wrap gap-2">
								{#if holds('staff.edit')}
									<Button variant="outline" size="sm" onclick={() => openPerson(p)}>Edit</Button>
								{/if}
								{#if holds('staff.remove')}
									<Button
										variant="outline"
										size="sm"
										onclick={() => {
											removing = { kind: 'person', id: p.id, label: p.email };
											removeOpen = true;
										}}>Remove</Button
									>
								{/if}
							</div>
						{/if}
					</div>
				{/if}
			</li>
		{/each}
	</ul>

	<div class="mb-1 mt-10 flex flex-wrap items-center justify-between gap-2">
		<h2 class="text-sm font-semibold uppercase tracking-wide text-muted-foreground">Groups</h2>
		{#if holds('staff.edit') && !(editor?.kind === 'group' && !editor.id)}
			<Button size="sm" onclick={() => openGroup(null)}>New group</Button>
		{/if}
	</div>
	<p class="mb-3 text-sm text-muted-foreground">
		A group is a saved set of boxes. Changing it changes every member, except where a person is set differently. A group can be
		deleted once nobody is in it.
	</p>
	{#if editor?.kind === 'group' && !editor.id}
		<div class="mb-4">{@render form()}</div>
	{/if}
	{#if data.groups.length === 0}
		<div class="rounded-lg border bg-card p-6 text-center">
			<p class="text-sm text-muted-foreground">No groups yet.</p>
		</div>
	{:else}
		<ul class="space-y-2" aria-label="Groups">
			{#each data.groups as g (g.id)}
				<li>
					{#if editor?.kind === 'group' && editor.id === g.id}
						{@render form()}
					{:else}
						<div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 rounded-lg border bg-card px-4 py-3">
							<div class="min-w-0">
								<p class="break-words text-sm font-medium">{g.name}</p>
								<p class="break-words text-xs text-muted-foreground">
									{g.members} {g.members === 1 ? 'person' : 'people'} · {holding(g.permissions)}
								</p>
							</div>
							{#if holds('staff.edit')}
								<div class="flex flex-wrap gap-2">
									<Button variant="outline" size="sm" onclick={() => openGroup(g)}>Edit</Button>
									<Button
										variant="outline"
										size="sm"
										disabled={g.members > 0}
										aria-describedby={g.members > 0 ? `group-${g.id}-held` : undefined}
										onclick={() => {
											removing = { kind: 'group', id: g.id, label: g.name };
											removeOpen = true;
										}}>Delete</Button
									>
								</div>
								{#if g.members > 0}
									<p id={`group-${g.id}-held`} class="w-full text-xs text-muted-foreground">
										To delete it, first move its {g.members === 1 ? 'member' : 'members'} to another group or to no group.
									</p>
								{/if}
							{/if}
						</div>
					{/if}
				</li>
			{/each}
		</ul>
	{/if}

	<h2 class="mb-3 mt-10 text-sm font-semibold uppercase tracking-wide text-muted-foreground">Changes to staff and groups</h2>
	<div class="divide-y rounded-lg border bg-card">
		{#each data.log as e}
			<div class="p-4">
				<p class="break-words text-sm">
					<span class="font-medium">{actionLabel[e.action] ?? e.action}</span>
					<span class="text-muted-foreground">· {e.target}</span>
				</p>
				{#each changeLines(e) as line}
					<p class="mt-0.5 break-words text-xs">{line}</p>
				{/each}
				<p class="mt-0.5 break-words text-xs text-muted-foreground">
					Done: {when(e.at)} · by {e.actor === 'server' ? 'the server, at start' : e.actor}
				</p>
			</div>
		{/each}
	</div>
{/if}

<ConfirmDialog
	bind:open={removeOpen}
	title={removing?.kind === 'group' ? `Delete the group ${removing.label}?` : `Remove ${removing?.label ?? 'this person'}?`}
	description={removing?.kind === 'group'
		? 'Nobody is in it, so nobody’s access changes.'
		: 'The console stops answering them from their next click, and any "Sign in as" they have open ends. To bring them back, add them again.'}
	confirmText={removing?.kind === 'group' ? 'Delete group' : 'Remove'}
	cancelText={removing?.kind === 'group' ? 'Keep it' : 'Keep them'}
	destructive
	onConfirm={remove}
/>
