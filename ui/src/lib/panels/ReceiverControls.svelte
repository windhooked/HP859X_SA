<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { Switch } from '#lib/components/ui/switch';
	import { Label } from '#lib/components/ui/label';
	import { lab } from '#lib/lab.svelte';
	import { tuningStep, type Use } from '#lib/sa/reception';
	import type { ReceiverState } from '#lib/sa/types';
	import { formatHz, parseDB, parseHz } from '#lib/sa/units';
	import Field from './Field.svelte';
	import Pick from './Pick.svelte';
	import Section from './Section.svelte';

	let { receiver: r, use }: { receiver: ReceiverState; use: Use } = $props();

	const viaIF = $derived(r.path === 'if');
	const s = $derived(lab.server?.settings);
	const step = $derived(tuningStep(r, use));
	const dB = (v: number) => `${v} dB`.replace('-', '−');
	const dBm = (v: number) => `${Number(v.toFixed(2))} dBm`.replace('-', '−');
	const parsePPM = (text: string) => {
		const v = Number(text.replace('−', '-').replace(/ppm/i, ''));
		return text.trim() !== '' && Number.isFinite(v) ? Math.round(v) : null;
	};
</script>

<Section title="Receiver">
	<Button size="sm" class="w-full" variant={r.on ? 'secondary' : 'default'} disabled={!r.on && viaIF && !lab.ready}
		onclick={() => lab.receive({ on: !r.on })}>
		{r.on ? 'Switch off' : 'Switch on'}
	</Button>
	<Pick label="Input" value={r.path} options={[['if', 'Analyzer, IF output'], ['antenna', 'Antenna']]} set={(path) => lab.receive({ path })} />
	<p class="text-xs text-muted-foreground">
		{viaIF
			? 'The analyzer stops sweeping and brings any frequency to the receiver. Its settings come back when you switch off.'
			: 'The receiver works by itself, from 0.5 to 1766 MHz. The analyzer keeps sweeping.'}
		The cable must match this choice.
	</p>
</Section>

<Section title="Frequency">
	<Field label="Listen to" value={r.listenHz} show={formatHz} parse={parseHz} hint="A number alone is in MHz"
		set={(v) => lab.receive({ listenHz: v })} step={(v, up) => v + (up ? step : -step)} />
	<Field label="Center" value={r.centerHz} show={formatHz} parse={parseHz} hint="The middle of the band on display"
		set={(v) => lab.receive({ centerHz: v })} step={(v, up) => Math.max(0, v + ((up ? 1 : -1) * r.rateHz) / 4)} />
	<Pick label="Width" value={String(r.rateHz)} disabled={!!r.recording}
		options={[['2400000', '2.4 MHz'], ['960000', '960 kHz'], ['240000', '240 kHz']]} set={(v) => lab.receive({ rateHz: Number(v) })} />
	{#if viaIF}
		<div class="flex items-center gap-2">
			<Switch size="sm" id="mirrored" checked={r.mirrored} onCheckedChange={(mirrored) => lab.receive({ mirrored })} />
			<Label for="mirrored" class="text-xs font-normal">Turn the band around</Label>
		</div>
		<p class="text-xs text-muted-foreground">The analyzer's IF is the mirror image of its input. If signals move the wrong way when you tune, change this.</p>
	{/if}
</Section>

<Section title="Level">
	{#if viaIF}
		<Field label="Reference" value={s?.refLevel} show={dBm} parse={parseDB} disabled={!lab.ready} hint="The analyzer's reference level: set it just above the signal"
			set={(v) => lab.set({ refLevel: v })} step={(v, up) => v + (up ? 10 : -10)} />
	{/if}
	<Field label="Gain" value={r.gainDb} show={(v) => (r.autoGain ? 'Automatic' : dB(v))} parse={parseDB} hint="0 to 49.6 dB; the receiver takes the nearest it has"
		set={(v) => lab.receive({ gainDb: v, autoGain: false })} step={(v, up) => Math.min(Math.max(v + (up ? 3 : -3), 0), 49.6)}
		auto={() => lab.receive({ autoGain: true })} autoHint="Let the receiver choose" />
	<Field label="Correction" value={r.ppm} show={(v) => `${v} ppm`.replace('-', '−')} parse={parsePPM} hint="If all frequencies are off by the same part"
		set={(v) => lab.receive({ ppm: v })} step={(v, up) => v + (up ? 1 : -1)} />
</Section>
