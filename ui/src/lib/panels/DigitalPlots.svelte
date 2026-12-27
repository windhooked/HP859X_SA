<script lang="ts">
	import Constellation from '#lib/plot/Constellation.svelte';
	import EyeDiagram from '#lib/plot/EyeDiagram.svelte';
	import { idealLevels } from '#lib/sa/digital';
	import type { DigitalResult } from '#lib/sa/types';
	import { formatHz } from '#lib/sa/units';

	let { result: d }: { result: DigitalResult | undefined } = $props();
	const levels = $derived(d ? idealLevels(d.modulation) : []);
	const label = $derived.by(() => {
		if (d?.modulation === 'OOK') return (v: number) => (v > 0 ? 'On' : 'Off');
		const deviation = d?.deviationHz ?? 0;
		return (v: number) => `${v > 0 ? '+' : '−'}${formatHz(Math.abs(v * deviation), 100)}`;
	});
</script>

{#if !d}
	<div class="grid flex-1 place-items-center text-muted-foreground">Measuring</div>
{:else}
	<div class="flex min-w-0 flex-1 gap-2">
		{#if d.points}
			<Constellation result={d} />
			<EyeDiagram title="Eye diagram, I" traces={d.eye} {levels} />
			<EyeDiagram title="Eye diagram, Q" traces={d.eyeQ ?? []} {levels} />
		{:else}
			<EyeDiagram title={d.modulation === 'OOK' ? 'Eye diagram, level' : 'Eye diagram, frequency'} traces={d.eye} {levels} {label} />
		{/if}
	</div>
{/if}
