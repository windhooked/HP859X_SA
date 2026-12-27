<script lang="ts">
	import { api } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { lab } from '#lib/lab.svelte';
	import { createQuery, useQueryClient } from '@tanstack/svelte-query';
	import Download from '@lucide/svelte/icons/download';
	import DataTable from './DataTable.svelte';
	import Delete from './Delete.svelte';
	import Section from './Section.svelte';

	let label = $state('');
	const client = useQueryClient();
	const active = $derived(lab.server?.recording);
	const files = createQuery(() => ({ queryKey: ['files', 'recordings', active?.name], queryFn: () => api.list('recordings') }));
	const size = (bytes: number) => (bytes < 1e6 ? `${Math.ceil(bytes / 1e3)} kB` : `${(bytes / 1e6).toFixed(1)} MB`);
	const remove = (name: string) =>
		lab.try(async () => {
			await api.remove('recordings', name);
			if (lab.recording?.name === name) lab.showLive();
			await client.invalidateQueries({ queryKey: ['files', 'recordings'] });
		});
</script>

<Section title="Record">
	{#if active}
		<p class="text-xs">{active.sweeps} sweeps in <span class="font-medium break-all">{active.name}</span></p>
		<Button size="sm" variant="outline" class="w-full" onclick={() => lab.try(() => api.delete('recording'))}>Stop recording</Button>
	{:else}
		<form class="flex gap-1.5" onsubmit={(e) => (e.preventDefault(), lab.try(() => api.post('recording', label)).then((ok) => ok && (label = '')))}>
			<Input class="h-7 px-2 text-xs md:text-xs" placeholder="Label (optional)" aria-label="Label" bind:value={label} maxlength={40} />
			<Button size="sm" type="submit" disabled={!lab.connected}>Record</Button>
		</form>
		<p class="text-xs text-muted-foreground">Keeps every sweep, also while this page is closed.</p>
	{/if}
</Section>

<Section title="Recordings">
	{#if files.error}<p class="text-xs text-destructive">{files.error.message}</p>
	{:else if !files.data?.length}<p class="text-xs text-muted-foreground">None yet.</p>
	{:else}
		{#if lab.loading}<p class="text-xs text-muted-foreground">Loading…</p>{/if}
		<DataTable label="Recordings" rows={files.data.filter((f) => f.name !== active?.name)}
			columns={[
				{ id: 'name', header: 'Name', value: (f) => f.name },
				{ id: 'bytes', header: 'Size', value: (f) => f.bytes, show: (f) => size(f.bytes) }
			]}
			pick={{ do: (f) => lab.openRecording(f.name), hint: (f) => `Play ${f.name}` }}>
			{#snippet actions(f)}
				<span class="flex justify-end">
					<Button size="icon-xs" variant="ghost" href={api.recordingURL(f.name)} download="{f.name}.jsonl" aria-label="Download {f.name}"><Download /></Button>
					<Delete name={f.name} act={() => remove(f.name)} />
				</span>
			{/snippet}
		</DataTable>
	{/if}
</Section>
