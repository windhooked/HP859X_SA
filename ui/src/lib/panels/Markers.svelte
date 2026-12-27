<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { lab } from '#lib/lab.svelte';
	import { noiseDensity } from '#lib/sa/measure';
	import { xAt } from '#lib/sa/spectrum';
	import { formatLevel, formatX, parseDB } from '#lib/sa/units';
	import X from '@lucide/svelte/icons/x';
	import DataTable from './DataTable.svelte';
	import Field from './Field.svelte';
	import Section from './Section.svelte';

	const s = $derived(lab.measured);
	const base = $derived(lab.markerReadings.find((m) => m.id === lab.deltaFrom));
	const x = (v: number) => (s ? formatX(s.kind, v, s.dx / 10) : '');
	const signed = (text: string) => (/^[−-]/.test(text) ? text : `+${text}`);
	const peaks = $derived(s ? lab.peaks.map((i) => ({ x: xAt(s, i), level: s.levels[i] })) : []);
	const wide = $derived(s !== null && s.kind === 'frequency' && s.dx > s.settings.rbwHz);
	const dB = (v: number) => `${v} dB`.replace('-', '−');
</script>

<Section title="Markers">
	{#snippet aside()}
		<Button size="xs" variant="outline" onclick={() => lab.addMarker(0, true)} disabled={lab.markers.some((m) => m.tracks)}>Follow the peak</Button>
	{/snippet}
	{#if lab.markerReadings.length === 0}
		<p class="text-xs text-muted-foreground">Click on the spectrum to set a marker. Drag a marker to move it.</p>
	{/if}
	<ul class="space-y-2">
		{#each lab.markerReadings as m (m.id)}
			<li class="grid grid-cols-[1.25rem_1fr_auto] items-start gap-x-1 text-xs">
				<span class="font-semibold">{m.number}</span>
				<div>
					<div class="flex flex-wrap gap-x-3"><span class="font-medium">{formatLevel(m.level)}</span><span>{x(m.x)}</span></div>
					{#if base && base.id !== m.id}
						<div class="text-muted-foreground">
							From {base.number}: {signed(formatLevel(m.level - base.level, 'dB'))}, {signed(x(m.x - base.x).replace('-', '−'))}
						</div>
					{/if}
					{#if s}
						<div class="text-muted-foreground">
							{m.tracks ? 'Follows the peak. ' : ''}As noise: {formatLevel(noiseDensity(m.level, s.settings.rbwHz), 'dBm/Hz')}
						</div>
					{/if}
				</div>
				<div class="flex">
					<Button size="xs" variant={lab.deltaFrom === m.id ? 'secondary' : 'ghost'} aria-pressed={lab.deltaFrom === m.id}
						title="Measure the other markers from this one"
						onclick={() => (lab.deltaFrom = lab.deltaFrom === m.id ? null : m.id)}>Δ from</Button>
					<Button size="icon-xs" variant="ghost" aria-label="Remove marker {m.number}" onclick={() => lab.removeMarker(m.id)}><X /></Button>
				</div>
			</li>
		{/each}
	</ul>
</Section>

<Section title="Peaks">
	<Field label="Above" value={lab.threshold} show={(v) => `${v} dBm`.replace('-', '−')} parse={parseDB} set={(v) => (lab.threshold = v)} step={(v, up) => v + (up ? 5 : -5)} />
	<Field label="Standing out" value={lab.excursion} show={dB} parse={(t) => { const v = parseDB(t); return v !== null && v > 0 ? v : null; }}
		set={(v) => (lab.excursion = v)} step={(v, up) => Math.max(1, v + (up ? 1 : -1))} hint="How far the level must rise and fall around a peak" />
	{#if peaks.length === 0}
		<p class="text-xs text-muted-foreground">No peaks this high.</p>
	{:else}
		<DataTable label="Peaks" rows={peaks}
			columns={[
				{ id: 'x', header: s?.kind === 'time' ? 'Time' : 'Frequency', value: (p) => p.x, show: (p) => x(p.x) },
				{ id: 'level', header: 'Level', value: (p) => p.level, show: (p) => formatLevel(p.level) }
			]}
			pick={{ do: (p) => lab.addMarker(p.x), hint: (p) => `Set a marker at ${x(p.x)}` }} />
	{/if}
	{#if wide}
		<p class="text-xs text-muted-foreground">
			The points are {x(s!.dx)} apart, so frequencies are only that exact. A narrower span or a wide scan shows more.
		</p>
	{/if}
</Section>
