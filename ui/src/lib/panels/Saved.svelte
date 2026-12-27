<script lang="ts" generics="T">
	import { api, type SavedKind } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { lab } from '#lib/lab.svelte';
	import { createQuery, useQueryClient } from '@tanstack/svelte-query';
	import Delete from './Delete.svelte';

	let {
		kind, what, item, open
	}: {
		kind: SavedKind;
		/** what one of them is called */
		what: string;
		/** what Save would store, or null when there is nothing */
		item: () => unknown | null;
		open: (name: string, item: T) => void;
	} = $props();

	let name = $state('');
	const client = useQueryClient();
	const files = createQuery(() => ({ queryKey: ['files', kind], queryFn: () => api.list(kind) }));
	const refresh = () => client.invalidateQueries({ queryKey: ['files', kind] });
	const exists = $derived(files.data?.some((f) => f.name === name.trim()));

	const save = () =>
		lab.try(async () => {
			const v = item();
			if (v === null) throw new Error(`There is no ${what} to save yet`);
			await api.save(kind, name.trim(), v);
			name = '';
			await refresh();
		});
</script>

<form class="flex gap-1.5" onsubmit={(e) => (e.preventDefault(), save())}>
	<Input class="h-7 px-2 text-xs md:text-xs" placeholder="Name" aria-label="Name for the {what}" bind:value={name} maxlength={80} />
	<Button size="sm" variant="outline" type="submit" disabled={!name.trim()}>{exists ? 'Replace' : 'Save'}</Button>
</form>
{#if files.error}
	<p class="text-xs text-destructive">{files.error.message}</p>
{:else if files.data?.length}
	<ul class="max-h-44 overflow-y-auto text-xs">
		{#each files.data as f (f.name)}
			<li class="flex items-center justify-between gap-2">
				<button class="truncate text-left underline-offset-4 hover:underline" title="Open {f.name}"
					onclick={() => lab.try(async () => open(f.name, await api.load<T>(kind, f.name)))}>{f.name}</button>
				<Delete name={f.name} act={() => lab.try(async () => (await api.remove(kind, f.name), await refresh()))} />
			</li>
		{/each}
	</ul>
{/if}
