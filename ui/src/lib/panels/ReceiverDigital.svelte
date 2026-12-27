<script lang="ts">
	import { api } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { Label } from '#lib/components/ui/label';
	import { Switch } from '#lib/components/ui/switch';
	import { lab } from '#lib/lab.svelte';
	import { average, formatRate, MODULATIONS, parseRate } from '#lib/sa/digital';
	import type { Modulation, ReceiverState } from '#lib/sa/types';
	import { formatHz, formatLevel, parseHz } from '#lib/sa/units';
	import Field from './Field.svelte';
	import Pick from './Pick.svelte';
	import Section from './Section.svelte';

	let { receiver: r }: { receiver: ReceiverState } = $props();

	const radio = lab.radio;
	const linear = $derived(!!MODULATIONS[r.modulation].points);
	const got = $derived(r.analyse ? average(radio.digital) : null);
	let identifying = $state(false);

	async function identify() {
		identifying = true;
		await lab.try(() => api.post('receiver/identify', {}));
		identifying = false;
	}
	const parseRollOff = (text: string) => {
		const v = Number(text);
		return text.trim() !== '' && Number.isFinite(v) ? v : null;
	};
	const pct = (v: number) => `${v.toFixed(v < 10 ? 2 : 1)} %`;
	const signed = (hz: number) => (Math.abs(hz) < 0.5 ? '0 Hz' : `${hz < 0 ? '−' : '+'}${formatHz(Math.abs(hz), 1)}`);
	const rows = $derived.by((): [string, string][] => {
		if (!got) return [];
		const error = linear ? 'Error vector' : 'Error';
		const list: [string, string][] = [
			[`${error}, rms`, linear ? `${pct(got.errorPct)} (${formatLevel(got.errorDb, 'dB')})` : pct(got.errorPct)],
			[`${error}, peak`, pct(got.peakPct)],
			['Symbol rate', formatRate(got.symbolRate)]
		];
		if (r.modulation !== 'OOK') list.push(['Frequency offset', signed(got.offsetHz)]);
		if (r.modulation === '2FSK' || r.modulation === '4FSK') list.push(['Deviation', `±${formatHz(got.deviationHz, 1)}`]);
		if (r.modulation === 'OOK') list.push(['On against off', formatLevel(got.depthDb, 'dB')]);
		return list;
	});
</script>

<Section title="Digital signal">
	<Button size="sm" class="w-full" disabled={!r.connected || identifying} onclick={identify}>{identifying ? 'Identifying' : 'Identify'}</Button>
	<p class="text-xs text-muted-foreground">Tune to a signal first. This finds its modulation and symbol rate, and starts measuring.</p>
	<div class="flex items-center gap-2 pt-1">
		<Switch size="sm" id="analyse" checked={r.analyse} onCheckedChange={(analyse) => lab.receive({ analyse })} />
		<Label for="analyse" class="text-xs font-normal">Measure the signal</Label>
	</div>
	<Pick label="Modulation" value={r.modulation} options={Object.entries(MODULATIONS).map(([k, m]) => [k as Modulation, m.name])}
		set={(modulation) => lab.receive({ modulation })} />
	<Field label="Symbol rate" value={r.symbolRate} show={formatRate} parse={parseRate} hint="Symbols each second, such as 9600 or 72k"
		set={(v) => lab.receive({ symbolRate: v })} />
	{#if linear}
		<Field label="Roll-off" value={r.rollOff} show={(v) => String(Number(v.toFixed(2)))} parse={parseRollOff} hint="0.1 to 1, the same as in the transmitter's filter"
			set={(v) => lab.receive({ rollOff: v })} step={(v, up) => Math.min(Math.max(v + (up ? 0.05 : -0.05), 0.1), 1)} />
	{:else}
		<Field label="Width" value={r.widthHz} show={formatHz} parse={parseHz} hint="The filter around the signal"
			set={(v) => lab.receive({ widthHz: v })} step={(v, up) => v * (up ? 1.25 : 0.8)} />
	{/if}
</Section>

{#if r.analyse && r.on}
	<Section title="Measurements">
		{#if got}
			<table class="w-full text-xs">
				<tbody>
					{#each rows as [name, value] (name)}
						<tr class="border-b last:border-b-0"><th scope="row" class="py-1.5 text-left font-normal text-muted-foreground">{name}</th><td class="py-1.5 text-right tabular-nums">{value}</td></tr>
					{/each}
				</tbody>
			</table>
			{#if r.modulation !== 'OOK'}
				<Button size="xs" variant="outline" disabled={Math.abs(got.offsetHz) < 1} onclick={() => lab.receive({ listenHz: Math.round(r.listenHz + got.offsetHz) })}>Tune to its center</Button>
			{/if}
			<p class="text-xs text-muted-foreground">Average of the last second. The analyzer and the receiver add errors of their own.</p>
		{:else}
			<p class="text-xs text-muted-foreground">
				{radio.digital.length ? 'No match: the modulation, symbol rate or frequency is wrong, or the signal is too weak.' : 'Measuring'}
			</p>
		{/if}
	</Section>
{/if}
