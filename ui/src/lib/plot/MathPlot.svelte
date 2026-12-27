<script lang="ts">
	import { lab } from '#lib/lab.svelte';
	import { TRACE_COLOURS } from '#lib/sa/colours';
	import { indexAt, type Spectrum } from '#lib/sa/spectrum';
	import { formatLevel, ticks } from '#lib/sa/units';
	import Canvas from './Canvas.svelte';
	import { clipped, drawCrosshair, drawTrace, drawXAxis, drawYAxis, LEFT, RIGHT, visible, type Frame } from './plot';

	let { result }: { result: Spectrum } = $props();

	const reading = $derived(lab.hover === null ? null : result.levels[indexAt(result, lab.hover)]);

	/** Returns a round range that holds all values on display. */
	function range([from, to]: [number, number]): [number, number] {
		let lo = Infinity;
		let hi = -Infinity;
		for (let i = indexAt(result, from); i <= indexAt(result, to); i++) {
			if (!Number.isFinite(result.levels[i])) continue;
			lo = Math.min(lo, result.levels[i]);
			hi = Math.max(hi, result.levels[i]);
		}
		if (lo > hi) return [-10, 10];
		if (hi - lo < 2) [lo, hi] = [(lo + hi) / 2 - 1, (lo + hi) / 2 + 1];
		const { step } = ticks(lo, hi, 3);
		return [Math.floor(lo / step) * step, Math.ceil(hi / step) * step];
	}

	function draw(c: CanvasRenderingContext2D, width: number, height: number) {
		const x = visible(result, lab.view);
		const f: Frame = { left: LEFT, right: width - RIGHT, top: 8, bottom: height - 8, x, y: range(x) };
		drawXAxis(c, f, result, false);
		drawYAxis(c, f, ticks(f.y[0], f.y[1], 3).at, '');
		clipped(c, f, () => drawTrace(c, f, result, result.levels, TRACE_COLOURS.math));
		drawCrosshair(c, f, lab.hover);
	}
</script>

<div class="flex h-36 shrink-0 flex-col border-t">
	<div class="flex items-center gap-2 px-3 pt-1.5 text-xs">
		<span class="h-0.5 w-3 rounded-full" style:background={TRACE_COLOURS.math}></span>
		<span>Math: {lab.formulaText}, dB</span>
		{#if reading !== null}<span class="font-medium">{formatLevel(reading, 'dB')}</span>{/if}
	</div>
	<Canvas {draw} aria-label="Result of the formula" role="img" />
</div>
