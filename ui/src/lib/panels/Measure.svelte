<script lang="ts">
	import { lab } from '#lib/lab.svelte';
	import { bandwidthAt, channelPower, distortion, harmonics, occupiedBand, type Band } from '#lib/sa/measure';
	import { highest } from '#lib/sa/peaks';
	import { indexAt, xAt } from '#lib/sa/spectrum';
	import { formatHz, formatLevel, parseDB, parseHz } from '#lib/sa/units';
	import DataTable from './DataTable.svelte';
	import Field from './Field.svelte';
	import Pick from './Pick.svelte';
	import Section from './Section.svelte';

	let { active }: { active: boolean } = $props();

	type Kind = 'channel' | 'occupied' | 'width' | 'harmonics';
	const KINDS: [Kind, string][] = [
		['channel', 'Channel power'],
		['occupied', 'Occupied bandwidth'],
		['width', 'Signal bandwidth'],
		['harmonics', 'Harmonics']
	];
	let kind = $state<Kind>('channel');
	let widthHz = $state(1e6);
	let spacingHz = $state(1e6);
	let percent = $state(99);
	let down = $state(3);

	const s = $derived(lab.measured?.kind === 'frequency' ? lab.measured : null);
	const marker = $derived(lab.markerReadings.find((m) => Number.isFinite(m.level)));
	/** the point that measurements are about */
	const at = $derived(!s ? 0 : marker ? marker.at : highest(s.levels));
	const hz = $derived(s ? xAt(s, at) : 0);
	const f = (v: number) => (s ? formatHz(v, s.dx / 10) : '');

	const channel = $derived.by(() => {
		if (!s) return null;
		const around = (center: number) => channelPower(s, center - widthHz / 2, center + widthHz / 2);
		const [main, below, above] = [around(hz), around(hz - spacingHz), around(hz + spacingHz)];
		return { main, below: below - main, above: above - main };
	});
	const occupied = $derived(s && occupiedBand(s, percent / 100));
	const width = $derived(s && bandwidthAt(s, at, down));
	const list = $derived(s ? harmonics(s, hz, 10) : []);
	const thd = $derived(distortion(list));

	const band = $derived.by((): Band | null => {
		if (!s) return null;
		if (kind === 'channel') return { fromHz: hz - widthHz / 2, toHz: hz + widthHz / 2 };
		return kind === 'occupied' ? occupied : kind === 'width' ? width : null;
	});
	$effect(() => {
		lab.highlight = active && band ? { from: band.fromHz, to: band.toHz } : null;
		return () => (lab.highlight = null);
	});
	const coarse = $derived(s !== null && s.dx > s.settings.rbwHz);
	const positive = (parse: (t: string) => number | null) => (t: string) => {
		const v = parse(t);
		return v !== null && v > 0 ? v : null;
	};
</script>

{#snippet result(value: string, what: string)}
	<div class="flex items-baseline justify-between gap-2"><dt class="text-xs text-muted-foreground">{what}</dt><dd class="font-medium">{value}</dd></div>
{/snippet}

<Section title="Measurement">
	<Pick label="Measure" value={kind} options={KINDS} set={(v) => (kind = v)} />
	{#if !s}
		<p class="text-xs text-muted-foreground">Measurements need a spectrum. The span is zero now.</p>
	{:else}
		<p class="text-xs text-muted-foreground">
			{kind === 'occupied' ? 'Over the whole range on display.' : `About ${marker ? `marker ${marker.number}` : 'the highest peak'}, ${f(hz)}.`}
		</p>
		{#if kind === 'channel' && channel}
			<Field label="Width" value={widthHz} show={formatHz} parse={positive(parseHz)} set={(v) => (widthHz = v)} />
			<Field label="Spacing" value={spacingHz} show={formatHz} parse={positive(parseHz)} set={(v) => (spacingHz = v)} hint="To the next channel" />
			<dl class="space-y-1">
				{@render result(formatLevel(channel.main), 'Power')}
				{@render result(formatLevel(channel.main - 10 * Math.log10(widthHz), 'dBm/Hz'), 'Density')}
				{@render result(formatLevel(channel.below, 'dBc'), 'Channel below')}
				{@render result(formatLevel(channel.above, 'dBc'), 'Channel above')}
			</dl>
			{#if Number.isNaN(channel.main)}<p class="text-xs text-muted-foreground">The channel is not wholly in the range.</p>{/if}
			{#if s.settings.detector !== 'SMP'}
				<p class="text-xs text-muted-foreground">Noise and modulated signals read too high with the peak detector. Use the sample detector.</p>
			{/if}
			{#if coarse}<p class="text-xs text-muted-foreground">The points are further apart than the resolution bandwidth. Use a narrower span or a wider bandwidth.</p>{/if}
		{:else if kind === 'occupied'}
			<Field label="Power inside" value={percent} show={(v) => `${v} %`} set={(v) => (percent = v)}
				parse={(t) => { const v = parseFloat(t); return v > 0 && v < 100 ? v : null; }} />
			{#if occupied}
				<dl class="space-y-1">
					{@render result(f(occupied.toHz - occupied.fromHz), 'Bandwidth')}
					{@render result(f((occupied.toHz + occupied.fromHz) / 2), 'Middle')}
					{@render result(f(occupied.fromHz), 'From')}
					{@render result(f(occupied.toHz), 'To')}
				</dl>
			{/if}
		{:else if kind === 'width'}
			<Field label="Below peak" value={down} show={(v) => `${v} dB`} parse={positive(parseDB)} set={(v) => (down = v)} step={(v, up) => Math.max(1, v + (up ? 1 : -1))} />
			<dl class="space-y-1">
				{@render result(width ? f(width.toHz - width.fromHz) : '—', 'Bandwidth')}
				{@render result(formatLevel(s.levels[at]), 'Peak')}
			</dl>
			{#if width && width.toHz - width.fromHz < 1.5 * s.settings.rbwHz}
				<p class="text-xs text-muted-foreground">This is about the resolution bandwidth itself, so the signal may be narrower.</p>
			{/if}
		{:else if kind === 'harmonics'}
			<DataTable label="Harmonics" rows={list}
				columns={[
					{ id: 'n', header: 'No.', value: (h) => h.number },
					{ id: 'hz', header: 'Frequency', value: (h) => h.hz, show: (h) => f(h.hz) },
					{ id: 'dBm', header: 'Level', value: (h) => h.dBm ?? -999, show: (h) => (h.dBm === null ? 'not in range' : formatLevel(h.dBm)) },
					{ id: 'dBc', header: 'dBc', value: (h) => h.dBm ?? -999, show: (h) => (h.dBm === null || list[0].dBm === null ? '' : formatLevel(h.dBm - list[0].dBm, '')) }
				]} />
			<dl>{@render result(thd === null ? '—' : `${thd.toPrecision(3)} %`, 'Total harmonic distortion')}</dl>
			<p class="text-xs text-muted-foreground">
				Harmonics below the noise read as the noise, so the true distortion may be less. A wide scan covers more of them.
			</p>
		{/if}
	{/if}
</Section>
