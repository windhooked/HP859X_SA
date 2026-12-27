<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { lab, TRACE_LABELS, type TraceName } from '#lib/lab.svelte';
	import { INK, TRACE_COLOURS } from '#lib/sa/colours';
	import { limitAt } from '#lib/sa/limits';
	import { indexAt, xAt } from '#lib/sa/spectrum';
	import { formatLevel, formatX } from '#lib/sa/units';
	import Canvas from './Canvas.svelte';
	import { clipped, drawCrosshair, drawTrace, drawXAxis, drawYAxis, FONT, fromX, LEFT, RIGHT, toX, toY, visible, type Frame } from './plot';

	let { canvas = $bindable(null) }: { canvas?: HTMLCanvasElement | null } = $props();

	const DIVISIONS = 8;
	const NEAR = 12; // pixels, to take hold of a marker
	// The live trace is drawn last, on top of the others.
	const ORDER: TraceName[] = ['reference', 'min', 'max', 'average', 'live'];

	let width = $state(0);
	let height = $state(0);
	let drag = $state<{ from: number; to: number } | null>(null);
	let held: number | null = null; // the marker being moved
	let pressed: number | null = null;

	const frame = $derived.by((): Frame | null => {
		const s = lab.current;
		if (!s || width === 0) return null;
		const top = s.settings.refLevel;
		const range = (s.settings.dbPerDiv || 10) * DIVISIONS;
		return {
			left: LEFT, right: width - RIGHT, top: 26, bottom: height - 26,
			x: visible(s, lab.view), y: [top - range, top]
		};
	});

	const colour = (name: TraceName) => TRACE_COLOURS[name];

	function draw(c: CanvasRenderingContext2D) {
		const s = lab.current;
		const f = frame;
		if (!s || !f) return;
		const step = (f.y[1] - f.y[0]) / DIVISIONS;
		drawXAxis(c, f, s, true);
		drawYAxis(c, f, Array.from({ length: DIVISIONS + 1 }, (_, i) => f.y[0] + i * step), '');
		c.textAlign = 'left';
		c.textBaseline = 'middle';
		c.fillStyle = INK.secondary;
		c.fillText('dBm', 6, 10);

		if (lab.showBands && s.kind === 'frequency') bands(c, f);
		clipped(c, f, () => {
			if (lab.highlight) {
				const [a, b] = [toX(f, lab.highlight.from), toX(f, lab.highlight.to)];
				c.fillStyle = 'rgb(255 255 255 / 0.08)';
				c.fillRect(a, f.top, Math.max(b - a, 1), f.bottom - f.top);
			}
			limits(c, f);
			for (const name of ORDER) {
				const levels = lab.traces[name];
				if (levels) drawTrace(c, f, s, levels, colour(name));
			}
			failures(c, f);
		});
		markers(c, f);
		if (drag) {
			c.fillStyle = 'rgb(255 255 255 / 0.12)';
			c.fillRect(Math.min(drag.from, drag.to), f.top, Math.abs(drag.to - drag.from), f.bottom - f.top);
		} else drawCrosshair(c, f, lab.hover);
	}

	function bands(c: CanvasRenderingContext2D, f: Frame) {
		c.font = FONT;
		c.textAlign = 'left';
		c.textBaseline = 'middle';
		for (const b of lab.bands) {
			if (b.toHz < f.x[0] || b.fromHz > f.x[1]) continue;
			const a = Math.max(toX(f, b.fromHz), f.left);
			const w = Math.min(toX(f, b.toHz), f.right) - a;
			c.fillStyle = '#333333';
			c.fillRect(a, 4, Math.max(w - 1, 1), 16);
			if (c.measureText(b.name).width + 10 > w) continue;
			c.fillStyle = INK.text;
			c.fillText(b.name, a + 5, 12.5);
		}
	}

	function limits(c: CanvasRenderingContext2D, f: Frame) {
		for (const line of lab.limits?.lines ?? []) {
			if (line.points.length === 0) continue;
			c.strokeStyle = INK.secondary;
			c.lineWidth = 1.5;
			c.setLineDash([6, 4]);
			c.beginPath();
			for (const p of line.points) c.lineTo(toX(f, p.hz), toY(f, p.dBm));
			c.stroke();
			c.setLineDash([]);
		}
	}

	/** Marks the stretches beyond a limit at the bottom of the plot. */
	function failures(c: CanvasRenderingContext2D, f: Frame) {
		const s = lab.current!;
		c.fillStyle = INK.critical;
		for (const [a, b] of lab.limitResult?.failures ?? []) {
			const x = toX(f, xAt(s, a - 0.5));
			c.fillRect(x, f.bottom - 5, Math.max(toX(f, xAt(s, b + 0.5)) - x, 3), 5);
		}
	}

	function markers(c: CanvasRenderingContext2D, f: Frame) {
		// Markers can share a place; their numbers then stand side by side.
		const names = new Map<string, { text: string; x: number; y: number }>();
		for (const m of lab.markerReadings) {
			if (!Number.isFinite(m.level) || m.x < f.x[0] || m.x > f.x[1]) continue;
			const x = toX(f, m.x);
			const y = Math.min(Math.max(toY(f, m.level), f.top), f.bottom);
			c.beginPath();
			c.arc(x, y, 5, 0, 2 * Math.PI);
			c.fillStyle = INK.text;
			c.strokeStyle = INK.surface;
			c.lineWidth = 2;
			c.fill();
			c.stroke();
			const place = `${Math.round(x)} ${Math.round(y)}`;
			const before = names.get(place);
			names.set(place, { text: before ? `${before.text}, ${m.number}` : String(m.number), x, y });
		}
		c.font = `600 ${FONT}`;
		c.textAlign = 'center';
		c.fillStyle = INK.text;
		for (const { text, x, y } of names.values()) {
			const below = y - f.top < 20;
			c.textBaseline = below ? 'top' : 'bottom';
			c.fillText(text, x, below ? y + 8 : y - 8);
		}
	}

	// --- pointer and keys -------------------------------------------------------

	const at = (e: PointerEvent) => {
		const px = Math.min(Math.max(e.offsetX, frame!.left), frame!.right);
		const s = lab.current!;
		return { px, x: xAt(s, indexAt(s, fromX(frame!, px))) };
	};

	function down(e: PointerEvent) {
		if (!frame || e.button !== 0) return;
		(e.currentTarget as Element).setPointerCapture(e.pointerId);
		pressed = at(e).px;
		const near = lab.markerReadings
			.filter((m) => !m.tracks)
			.map((m) => ({ id: m.id, d: Math.abs(toX(frame!, m.x) - pressed!) }))
			.sort((a, b) => a.d - b.d)[0];
		held = near && near.d <= NEAR ? near.id : null;
	}

	function move(e: PointerEvent) {
		if (!frame) return;
		const { px, x } = at(e);
		lab.hover = x;
		if (pressed === null) return;
		if (held !== null) {
			const m = lab.markers.find((m) => m.id === held);
			if (m) m.x = x;
		} else if (drag || Math.abs(px - pressed) > 4) drag = { from: pressed, to: px };
	}

	function up(e: PointerEvent) {
		if (!frame || pressed === null) return;
		const s = lab.current!;
		if (drag) {
			const [a, b] = [fromX(frame, Math.min(drag.from, drag.to)), fromX(frame, Math.max(drag.from, drag.to))];
			if (b - a > 4 * s.dx) lab.view = [a, b];
		} else if (held === null) lab.addMarker(at(e).x);
		pressed = held = drag = null;
	}

	function key(e: KeyboardEvent) {
		const s = lab.current;
		if (!s || !frame) return;
		const step = e.shiftKey ? 10 : 1;
		const i = indexAt(s, lab.hover ?? (frame.x[0] + frame.x[1]) / 2);
		if (e.key === 'ArrowLeft') lab.hover = xAt(s, Math.max(i - step, 0));
		else if (e.key === 'ArrowRight') lab.hover = xAt(s, Math.min(i + step, s.levels.length - 1));
		else if (e.key === 'Enter') lab.addMarker(xAt(s, i));
		else if (e.key === 'Escape') lab.view = null;
		else return;
		e.preventDefault();
	}

	const readout = $derived.by(() => {
		const s = lab.current;
		if (!s || !frame || lab.hover === null) return null;
		const i = indexAt(s, lab.hover);
		const x = xAt(s, i);
		const rows = ORDER.toReversed().flatMap((name) => {
			const levels = lab.traces[name];
			return levels ? [{ name: TRACE_LABELS[name], colour: colour(name), level: levels[i] }] : [];
		});
		const limit = (lab.limits?.lines ?? [])
			.map((l) => ({ kind: l.kind, level: limitAt(l, x) }))
			.filter((l) => !Number.isNaN(l.level));
		const band = lab.showBands && s.kind === 'frequency' ? lab.bands.filter((b) => b.fromHz <= x && x <= b.toHz) : [];
		return { x: formatX(s.kind, x, s.dx / 10), px: toX(frame, x), rows, limit, band };
	});
</script>

<div class="relative flex min-h-0 flex-1">
	<Canvas
		{draw} bind:width bind:height bind:canvas
		tabindex={0}
		role="application"
		aria-label="Spectrum. Arrow keys move the reading, Enter sets a marker, Escape shows the whole range."
		class="absolute inset-0 size-full cursor-crosshair touch-none outline-none focus-visible:ring-1 focus-visible:ring-ring"
		onpointerdown={down} onpointermove={move} onpointerup={up}
		onpointerleave={() => (lab.hover = null)}
		onkeydown={key}
	/>
	{#if readout && !drag}
		<div
			class="pointer-events-none absolute top-8 z-10 min-w-36 rounded-md border bg-popover/95 px-2.5 py-2 text-xs shadow-lg"
			style:left={readout.px < width / 2 ? `${readout.px + 14}px` : undefined}
			style:right={readout.px < width / 2 ? undefined : `${width - readout.px + 14}px`}
			aria-live="polite"
		>
			<div class="mb-1 font-medium">{readout.x}</div>
			{#each readout.rows as r (r.name)}
				<div class="flex items-center gap-2 leading-5">
					<span class="h-0.5 w-3 rounded-full" style:background={r.colour}></span>
					<span class="font-medium">{formatLevel(r.level)}</span>
					<span class="text-muted-foreground">{r.name}</span>
				</div>
			{/each}
			{#each readout.limit as l, i (i)}
				<div class="flex items-center gap-2 leading-5">
					<span class="w-3 border-t border-dashed border-muted-foreground"></span>
					<span class="font-medium">{formatLevel(l.level)}</span>
					<span class="text-muted-foreground">{l.kind === 'upper' ? 'Upper' : 'Lower'} limit</span>
				</div>
			{/each}
			{#each readout.band as b (b.name + b.fromHz)}
				<div class="mt-1 text-muted-foreground">{b.name}</div>
			{/each}
		</div>
	{/if}
	{#if lab.view && lab.current}
		<div class="absolute right-5 bottom-9 flex gap-2">
			{#if lab.current.kind === 'frequency' && lab.source === 'live'}
				<Button size="sm" variant="secondary" disabled={!lab.ready}
					onclick={() => lab.set({ startHz: Math.round(lab.view![0]), stopHz: Math.round(lab.view![1]) })}>
					Sweep this range
				</Button>
			{/if}
			<Button size="sm" variant="secondary" onclick={() => (lab.view = null)}>Show all</Button>
		</div>
	{/if}
</div>
