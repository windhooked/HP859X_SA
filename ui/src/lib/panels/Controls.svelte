<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { lab } from '#lib/lab.svelte';
	import { highest } from '#lib/sa/peaks';
	import { xAt } from '#lib/sa/spectrum';
	import { formatHz, formatSeconds, parseDB, parseHz, parseSeconds, step125, step13 } from '#lib/sa/units';
	import Field from './Field.svelte';
	import Pick from './Pick.svelte';
	import Section from './Section.svelte';

	const AUTO = -1;
	const s = $derived(lab.server?.settings);
	const off = $derived(!lab.ready);
	const minAtten = $derived(lab.server?.minAttenDb ?? 10);

	const level = (v: number) => `${Number(v.toFixed(2)).toString().replace('-', '−')} dBm`;

	function peakToCenter() {
		const c = lab.current;
		if (c?.kind === 'frequency') lab.set({ centerHz: Math.round(xAt(c, highest(c.levels))) });
	}
</script>

<Section title="Frequency">
	<Field label="Center" value={s?.centerHz} show={formatHz} parse={parseHz} disabled={off} hint="A number alone is in MHz"
		set={(v) => lab.set({ centerHz: v })}
		step={(v, up) => Math.max(0, v + ((up ? 1 : -1) * Math.max(s!.spanHz, 1000)) / 10)} />
	<Field label="Span" value={s?.spanHz} show={formatHz} parse={parseHz} disabled={off} hint="0 shows the level over time"
		set={(v) => lab.set({ spanHz: v })} step={(v, up) => step125(Math.max(v, 100), up)} />
	<Field label="Start" value={s?.startHz} show={formatHz} parse={parseHz} disabled={off} set={(v) => lab.set({ startHz: v })} />
	<Field label="Stop" value={s?.stopHz} show={formatHz} parse={parseHz} disabled={off} set={(v) => lab.set({ stopHz: v })} />
	<Button size="sm" variant="outline" class="w-full" disabled={off || lab.source !== 'live' || lab.current?.kind !== 'frequency'} onclick={peakToCenter}>
		Center on the highest peak
	</Button>
	{#if lab.server?.receiver && s}
		<Button size="sm" variant="outline" class="w-full" disabled={off} title="Stops the sweep there and tunes the radio receiver to it"
			onclick={() => {
				lab.showing = 'receiver';
				lab.receive({ on: true, path: 'if', centerHz: s.centerHz, listenHz: s.centerHz });
			}}>
			Receive at the center
		</Button>
	{/if}
</Section>

<Section title="Level">
	<Field label="Reference" value={s?.refLevel} show={level} parse={parseDB} disabled={off} hint="The top of the display"
		set={(v) => lab.set({ refLevel: v })} step={(v, up) => v + (up ? 10 : -10)} />
	<Pick label="Scale" disabled={off} value={s && String(s.dbPerDiv)}
		options={[['10', '10 dB per division'], ['5', '5 dB per division'], ['2', '2 dB per division'], ['1', '1 dB per division'], ['0', 'Linear']]}
		set={(v) => lab.set({ dbPerDiv: Number(v) })} />
	<Field label="Attenuator" value={s?.attenDb} show={(v) => `${v} dB`} parse={parseDB} disabled={off}
		hint="{minAtten} to 70 dB in steps of 10"
		set={(v) => lab.set({ attenDb: v })}
		step={(v, up) => Math.min(Math.max(v + (up ? 10 : -10), minAtten), 70)}
		auto={() => lab.set({ attenDb: AUTO })} />
</Section>

<Section title="Bandwidth and sweep">
	<Field label="Resolution" value={s?.rbwHz} show={formatHz} parse={parseHz} disabled={off} hint="Resolution bandwidth"
		set={(v) => lab.set({ rbwHz: v })} step={step13} auto={() => lab.set({ rbwHz: AUTO })} />
	<Field label="Video" value={s?.vbwHz} show={formatHz} parse={parseHz} disabled={off} hint="Video bandwidth"
		set={(v) => lab.set({ vbwHz: v })} step={step13} auto={() => lab.set({ vbwHz: AUTO })} />
	<Field label="Sweep time" value={s?.sweepS} show={formatSeconds} parse={parseSeconds} disabled={off} hint="A number alone is in ms"
		set={(v) => lab.set({ sweepS: v })} step={step125} auto={() => lab.set({ sweepS: AUTO })} />
	<Pick label="Detector" disabled={off} value={s?.detector}
		options={[['POS', 'Positive peak'], ['SMP', 'Sample'], ['NEG', 'Negative peak']]}
		set={(v) => lab.set({ detector: v })} />
</Section>

<div class="px-3 py-3">
	<Button size="sm" variant="outline" class="w-full" disabled={off} onclick={() => lab.set({ preset: true })}>Preset</Button>
</div>
