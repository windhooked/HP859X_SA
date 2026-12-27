<script lang="ts">
	import { lab } from '#lib/lab.svelte';
	import { INK, TRACE_COLOURS } from '#lib/sa/colours';
	import { inUse, roundTo, tuningStep, type Use } from '#lib/sa/reception';
	import { indexAt, xAt } from '#lib/sa/spectrum';
	import type { ReceiverState } from '#lib/sa/types';
	import { formatHz, formatLevel } from '#lib/sa/units';
	import Canvas from './Canvas.svelte';
	import { clipped, drawCrosshair, drawTrace, drawXAxis, drawYAxis, fromX, LEFT, RIGHT, toX, visible, type Frame } from './plot';

	let { receiver, use }: { receiver: ReceiverState; use: Use } = $props();

	const [BOTTOM_DB, TOP_DB, STEP] = [-110, 0, 10];
	let width = $state(0);
	let height = $state(0);
	const radio = lab.radio;
	const newest = $derived(radio.history.at(-1));
	const step = $derived(tuningStep(receiver, use));

	const frame = $derived.by((): Frame | null => {
		if (!newest || width === 0) return null;
		return { left: LEFT, right: width - RIGHT, top: 26, bottom: height - 26, x: visible(newest, null), y: [BOTTOM_DB, TOP_DB] };
	});

	function draw(c: CanvasRenderingContext2D) {
		const f = frame;
		if (!f || !newest) return;
		drawXAxis(c, f, newest, true);
		drawYAxis(c, f, Array.from({ length: (TOP_DB - BOTTOM_DB) / STEP + 1 }, (_, i) => BOTTOM_DB + i * STEP), '');
		c.textAlign = 'left';
		c.textBaseline = 'middle';
		c.fillStyle = INK.secondary;
		c.fillText('dB, 0 is full scale', 6, 10);
		clipped(c, f, () => {
			const used = inUse(receiver, use);
			if (used) {
				const [a, b] = used.map((hz) => toX(f, hz));
				c.fillStyle = 'rgb(255 255 255 / 0.12)';
				c.fillRect(a, f.top, Math.max(b - a, 1), f.bottom - f.top);
				c.fillStyle = INK.text;
				c.fillRect(Math.round(toX(f, receiver.listenHz)), f.top, 1, f.bottom - f.top);
			}
			drawTrace(c, f, newest, newest.levels, TRACE_COLOURS.live);
		});
		drawCrosshair(c, f, radio.hover);
	}

	const under = (e: PointerEvent) => fromX(frame!, Math.min(Math.max(e.offsetX, frame!.left), frame!.right));
	const tune = (hz: number) => lab.receive({ listenHz: roundTo(hz, step) });

	function key(e: KeyboardEvent) {
		const by = { ArrowLeft: -step, ArrowRight: step }[e.key];
		if (!by) return;
		e.preventDefault();
		void lab.receive({ listenHz: receiver.listenHz + by * (e.shiftKey ? 10 : 1) });
	}

	const readout = $derived.by(() => {
		if (!newest || !frame || radio.hover === null) return null;
		const i = indexAt(newest, radio.hover);
		return { hz: formatHz(xAt(newest, i), newest.dx / 10), px: toX(frame, radio.hover), level: formatLevel(newest.levels[i], 'dB') };
	});
</script>

<div class="relative flex min-h-0 flex-1">
	<Canvas
		{draw} bind:width bind:height
		tabindex={0}
		role="application"
		aria-label="Received band. Click to listen to a frequency. Left and right arrow keys tune."
		class="absolute inset-0 size-full cursor-crosshair outline-none focus-visible:ring-1 focus-visible:ring-ring"
		onpointermove={(e) => frame && (radio.hover = under(e))}
		onpointerleave={() => (radio.hover = null)}
		onclick={(e) => frame && tune(under(e as unknown as PointerEvent))}
		onkeydown={key}
	/>
	{#if readout}
		<div
			class="pointer-events-none absolute top-8 z-10 rounded-md border bg-popover/95 px-2.5 py-2 text-xs shadow-lg"
			style:left={readout.px < width / 2 ? `${readout.px + 14}px` : undefined}
			style:right={readout.px < width / 2 ? undefined : `${width - readout.px + 14}px`}
		>
			<div class="font-medium">{readout.hz}</div>
			<div>{readout.level}</div>
			<div class="text-muted-foreground">Click to tune here</div>
		</div>
	{/if}
</div>
