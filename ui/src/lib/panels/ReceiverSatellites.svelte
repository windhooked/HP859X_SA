<script lang="ts">
	import { api } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { Label } from '#lib/components/ui/label';
	import { Switch } from '#lib/components/ui/switch';
	import { lab } from '#lib/lab.svelte';
	import { compass, follow, formatAge, formatDegrees, formatSpan, parseDegrees, reaches, receives } from '#lib/sa/satellites';
	import type { ReceiverState, SatelliteList, Station } from '#lib/sa/types';
	import { formatHz } from '#lib/sa/units';
	import { createQuery, useQueryClient } from '@tanstack/svelte-query';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import Field from './Field.svelte';
	import Section from './Section.svelte';

	let { receiver: r }: { receiver: ReceiverState } = $props();

	const OLD_MS = 3 * 24 * 3_600_000;
	const CLOCK_MS = 5000;
	const radio = lab.radio;
	const client = useQueryClient();
	const list = createQuery(() => ({ queryKey: ['satellites'], queryFn: api.satellites }));
	const chosen = $derived(radio.satellite ?? (r.track || null));
	const satellite = $derived(list.data?.satellites.find((s) => s.number === chosen));
	const next = createQuery(() => ({
		queryKey: ['satellites', 'pass', chosen], queryFn: () => api.nextPass(chosen!), enabled: !!list.data?.station && chosen !== null, refetchInterval: 30_000
	}));
	const tracked = $derived(r.on ? radio.heard?.tracked : undefined);

	let now = $state(Date.now());
	$effect(() => {
		const timer = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(timer);
	});
	const wrongClock = $derived(radio.heard ? Date.now() - radio.heard.t : 0);
	const when = $derived.by(() => {
		const p = next.data;
		if (!p) return next.isSuccess ? 'Does not rise in the next 24 hours' : '';
		return now < p.rise.t ? `Rises in ${formatSpan(p.rise.t - now)}, in the ${compass(p.rise.azimuth)}` : now < p.set.t ? `Sets in ${formatSpan(p.set.t - now)}, in the ${compass(p.set.azimuth)}` : 'Has set';
	});

	let draft = $state<Partial<Station>>({}); // until the position is complete
	const place = $derived<Partial<Station>>(list.data?.station ?? draft);
	const save = (change: Partial<SatelliteList>) =>
		lab.try(async () => {
			const { station, minElevation } = { ...list.data!, ...change };
			await api.post('satellites/settings', { station, minElevation });
			await client.invalidateQueries({ queryKey: ['satellites'] });
		});
	function move(change: Partial<Station>) {
		const { lat, lon, heightM = 0 } = { ...place, ...change };
		if (lat === undefined || lon === undefined) draft = { ...draft, ...change };
		else void save({ station: { lat, lon, heightM } });
	}
	const plain = (unit: string) => (text: string) => {
		const m = /^\s*([+\-−]?\d+(?:\.\d+)?)\s*(\D*)$/.exec(text.replace(',', '.'));
		return m && (m[2].trim() === '' || m[2].trim() === unit) ? Number(m[1].replace('−', '-')) : null;
	};

	let updating = $state(false);
	async function update() {
		updating = true;
		await lab.try(async () => {
			await api.post('satellites/update');
			await client.invalidateQueries({ queryKey: ['satellites'] });
		});
		updating = false;
	}
</script>

<Section title={satellite?.name ?? 'Follow a satellite'}>
	{#if !satellite}
		<p class="text-xs text-muted-foreground">Choose one in the list of passes, then one of its signals. The motion of the satellite moves its frequency; following it moves it back.</p>
	{:else}
		<p class="text-xs">{when}</p>
		{#if r.track === chosen}
			{#if tracked}
				<dl class="grid grid-cols-[4.75rem_1fr] gap-x-2 gap-y-1 text-xs">
					<dt class="text-muted-foreground">Height</dt><dd>{tracked.elevation.toFixed(1).replace('-', '−')}°{tracked.elevation < 0 ? ', below the horizon' : ''}</dd>
					<dt class="text-muted-foreground">Direction</dt><dd>{tracked.azimuth.toFixed(1)}° {compass(tracked.azimuth)}</dd>
					<dt class="text-muted-foreground">Distance</dt><dd>{tracked.rangeKm.toFixed(0)} km</dd>
					<dt class="text-muted-foreground">Correction</dt><dd>{tracked.dopplerHz > 0 ? '−' : '+'}{formatHz(Math.abs(tracked.dopplerHz))}</dd>
				</dl>
			{/if}
			<div class="flex items-center gap-2">
				<Switch size="sm" id="recordPass" checked={r.recordPass} onCheckedChange={(recordPass) => lab.receive({ recordPass })} />
				<Label for="recordPass" class="text-xs font-normal">{r.recordPass && r.recording ? 'Recording until it sets' : 'Record this pass'}</Label>
			</div>
			<Button size="sm" variant="secondary" class="w-full" onclick={() => lab.receive({ track: 0 })}>Stop following</Button>
		{/if}
		{#if r.trackError}
			<p class="flex items-start gap-1.5 text-xs" role="alert"><TriangleAlert class="mt-0.5 size-3.5 shrink-0 text-warning" />{r.trackError[0].toUpperCase() + r.trackError.slice(1)}</p>
		{/if}
		{#if !r.on}<p class="text-xs text-muted-foreground">Switch the receiver on to follow it.</p>{/if}
		<ul class="max-h-64 space-y-1 overflow-y-auto" aria-label="Signals">
			{#each satellite.transmitters as t, i (i)}
				<li>
					<Button size="sm" variant={receives(r, satellite.number, t) ? 'default' : 'outline'} class="h-auto w-full flex-col items-start gap-0 py-1 text-left text-xs whitespace-normal"
						disabled={!r.on || !reaches(r.path, t.hz)} title={reaches(r.path, t.hz) ? 'Follow and receive this' : 'Out of reach of the receiver on an antenna'}
						onclick={() => lab.receive(follow(satellite.number, t))}>
						<span class="font-medium">{formatHz(t.hz)}{t.mode ? `, ${t.mode}` : ''}{t.baud ? `, ${t.baud} baud` : ''}</span>
						{#if t.text}<span class="font-normal opacity-80 wrap-anywhere">{t.text}</span>{/if}
					</Button>
				</li>
			{/each}
		</ul>
	{/if}
</Section>

<Section title="Position of the antenna">
	<Field label="Latitude" value={place.lat} show={(v) => formatDegrees(v, 'NS')} parse={(t) => parseDegrees(t, 'NS')} hint="Such as 48.1 N or −22.5" set={(lat) => move({ lat })} />
	<Field label="Longitude" value={place.lon} show={(v) => formatDegrees(v, 'EW')} parse={(t) => parseDegrees(t, 'EW')} hint="Such as 11.6 E or −74" set={(lon) => move({ lon })} />
	<Field label="Height" value={place.heightM ?? 0} show={(v) => `${v} m`.replace('-', '−')} parse={plain('m')} hint="Above the sea" set={(heightM) => move({ heightM })} />
	<Field label="Passes from" value={list.data?.minElevation} show={(v) => `${v}° high`} parse={plain('°')} hint="Passes that stay lower are not listed" disabled={!list.data}
		set={(minElevation) => save({ minElevation })} step={(v, up) => Math.min(Math.max(v + (up ? 5 : -5), 0), 90)} />
	{#if lab.server?.emulator && place.lat === 0 && place.lon === 0}
		<p class="text-xs text-muted-foreground">The emulator's own satellites, TEST-1 to TEST-8, are received at 0°, 0° only.</p>
	{/if}
	{#if Math.abs(wrongClock) > CLOCK_MS}
		<p class="flex items-start gap-1.5 text-xs" role="alert">
			<TriangleAlert class="mt-0.5 size-3.5 shrink-0 text-warning" />The clocks of this computer and the one that runs saweb differ by {formatSpan(Math.abs(wrongClock))}. If saweb's is wrong, so are the passes.
		</p>
	{/if}
</Section>

<Section title="Orbits and frequencies">
	<p class="flex items-start gap-1.5 text-xs">
		{#if list.data?.updated && now - list.data.updated > OLD_MS}<TriangleAlert class="mt-0.5 size-3.5 shrink-0 text-warning" />{/if}
		{#if !list.data?.updated}None yet{:else}Fetched {formatAge(now - list.data.updated)} ago{now - list.data.updated > OLD_MS ? '. Get new ones, as orbits change' : ''}{/if}
	</p>
	<Button size="sm" variant={list.data?.updated ? 'outline' : 'default'} class="w-full" disabled={updating} onclick={update}>{updating ? 'Getting them' : list.data?.updated ? 'Get new ones' : 'Get them'}</Button>
	<p class="text-xs text-muted-foreground">
		From <a class="underline" href="https://celestrak.org" target="_blank" rel="noreferrer">CelesTrak</a> and <a class="underline" href="https://db.satnogs.org" target="_blank" rel="noreferrer">SatNOGS DB</a> (CC BY-SA 4.0). Your position is not sent.
	</p>
</Section>
