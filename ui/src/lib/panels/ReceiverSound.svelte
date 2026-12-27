<script lang="ts">
	import { api } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { Label } from '#lib/components/ui/label';
	import { lab } from '#lib/lab.svelte';
	import { TRACE_COLOURS } from '#lib/sa/colours';
	import { MODES, SQUELCH_OFF } from '#lib/sa/reception';
	import type { Mode, ReceiverState } from '#lib/sa/types';
	import { formatHz, formatLevel, parseDB, parseHz } from '#lib/sa/units';
	import { createQuery, useQueryClient } from '@tanstack/svelte-query';
	import Download from '@lucide/svelte/icons/download';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import Volume from '@lucide/svelte/icons/volume-2';
	import VolumeOff from '@lucide/svelte/icons/volume-x';
	import DataTable from './DataTable.svelte';
	import Delete from './Delete.svelte';
	import Field from './Field.svelte';
	import Pick from './Pick.svelte';
	import Section from './Section.svelte';

	let { receiver: r }: { receiver: ReceiverState } = $props();

	const radio = lab.radio;
	const heard = $derived(r.connected ? radio.heard : null);
	const mode = $derived(MODES[r.mode]);
	const squelched = $derived(r.squelchDb > SQUELCH_OFF);
	/** a level's place on the meter, in percent */
	const along = (dB: number) => Math.min(Math.max(((dB + 110) / 110) * 100, 0), 100);

	let label = $state('');
	const client = useQueryClient();
	const files = createQuery(() => ({ queryKey: ['files', 'iq', r.recording?.name], queryFn: () => api.list('iq') }));
	const size = (bytes: number) => (bytes < 1e9 ? `${(bytes / 1e6).toFixed(1)} MB` : `${(bytes / 1e9).toFixed(2)} GB`);
	const remove = (name: string) =>
		lab.try(async () => {
			await api.remove('iq', name);
			await client.invalidateQueries({ queryKey: ['files', 'iq'] });
		});
</script>

<Section title="Sound">
	<Button size="sm" class="w-full" variant={radio.playing ? 'secondary' : 'default'} disabled={!r.on && !radio.playing}
		onclick={() => (radio.playing ? radio.pause() : radio.play())}>
		{#if radio.playing}<VolumeOff />Stop listening{:else}<Volume />Listen{/if}
	</Button>
	<div class="grid grid-cols-[4.75rem_1fr] items-center gap-x-2">
		<Label for="volume" class="text-xs text-muted-foreground">Volume</Label>
		<input id="volume" type="range" min="0" max="1" step="0.01" value={radio.volume} class="accent-[#338ced]"
			oninput={(e) => radio.setVolume(e.currentTarget.valueAsNumber)} />
	</div>
	<Pick label="Mode" value={r.mode} options={Object.entries(MODES).map(([k, m]) => [k as Mode, m.name])} set={(mode) => lab.receive({ mode })} />
	<Field label="Bandwidth" value={r.bandwidthHz} show={formatHz} parse={parseHz} hint="{formatHz(mode.min)} to {formatHz(mode.max)}"
		set={(v) => lab.receive({ bandwidthHz: v })}
		step={(v, up) => Math.min(Math.max(v + ((up ? 1 : -1) * (mode.max - mode.min)) / 20, mode.min), mode.max)} />
	<Field label="Squelch" value={r.squelchDb} show={(v) => (v <= SQUELCH_OFF ? 'Off' : formatLevel(v, 'dB'))} parse={parseDB}
		hint="Silence while the level is lower than this"
		set={(v) => lab.receive({ squelchDb: v })}
		step={(v, up) => (squelched ? v + (up ? 2 : -2) : Math.round((heard?.levelDb ?? -60) + 6))}
		auto={() => lab.receive({ squelchDb: SQUELCH_OFF })} autoText="Off" autoHint="Always let the sound through" />
	<div class="space-y-1 pt-1">
		<div class="relative h-2 overflow-hidden rounded-sm bg-muted" role="meter" aria-label="Level in the channel" aria-valuemin={-110} aria-valuemax={0} aria-valuenow={heard?.levelDb ?? -110}>
			<div class="h-full" style:width="{along(heard?.levelDb ?? -110)}%" style:background={TRACE_COLOURS.live}></div>
			{#if squelched}<div class="absolute top-0 h-full w-0.5 bg-foreground" style:left="{along(r.squelchDb)}%"></div>{/if}
		</div>
		<div class="flex justify-between text-xs text-muted-foreground">
			<span>{heard ? formatLevel(heard.levelDb, 'dB') : '—'}</span>
			<span>{!heard ? '' : heard.open ? 'Sound on' : 'Squelched'}</span>
		</div>
		{#if heard?.overload}
			<p class="flex items-center gap-1.5 text-xs"><TriangleAlert class="size-3.5 shrink-0 text-warning" />Too strong for the receiver. Lower the gain.</p>
		{/if}
	</div>
</Section>

<Section title="Record the signal">
	{#if r.recording}
		<p class="text-xs">{Math.floor(r.recording.seconds)} s, {size(r.recording.bytes)} in <span class="font-medium break-all">{r.recording.name}</span></p>
		<Button size="sm" variant="outline" class="w-full" onclick={() => lab.try(() => api.delete('receiver/recording'))}>Stop recording</Button>
	{:else}
		<form class="flex gap-1.5" onsubmit={(e) => (e.preventDefault(), lab.try(() => api.post('receiver/recording', label)).then((ok) => ok && (label = '')))}>
			<Input class="h-7 px-2 text-xs md:text-xs" placeholder="Label (optional)" aria-label="Label" bind:value={label} maxlength={40} />
			<Button size="sm" type="submit" disabled={!r.connected}>Record</Button>
		</form>
		<p class="text-xs text-muted-foreground">
			Keeps the whole band, not only the sound: {size(2 * 60 * r.rateHz)} a minute, at most 3 GB. Other radio programs can open it (SigMF).
		</p>
	{/if}
	{#if files.error}<p class="text-xs text-destructive">{files.error.message}</p>
	{:else if files.data?.length}
		<DataTable label="Signal recordings" rows={files.data.filter((f) => f.name !== r.recording?.name)}
			columns={[
				{ id: 'name', header: 'Name', value: (f) => f.name },
				{ id: 'bytes', header: 'Size', value: (f) => f.bytes, show: (f) => size(f.bytes) }
			]}>
			{#snippet actions(f)}
				<span class="flex justify-end">
					<Button size="icon-xs" variant="ghost" href={api.iqURL(f.name)} download="{f.name}.sigmf" aria-label="Download {f.name}"><Download /></Button>
					<Delete name={f.name} act={() => remove(f.name)} />
				</span>
			{/snippet}
		</DataTable>
	{/if}
</Section>
