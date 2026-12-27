<script lang="ts">
	import { INK, TRACE_COLOURS } from '#lib/sa/colours';
	import Canvas from './Canvas.svelte';
	import { clipped, FONT, toX, toY, type Frame } from './plot';

	let { title, traces, levels, label }: {
		title: string;
		/** each two symbols long, in thousandths */
		traces: number[][];
		/** where the signal should be at the symbols */
		levels: number[];
		/** names a level on the axis; without it there are lines only */
		label?: (level: number) => string;
	} = $props();
	const REACH = 1.6;

	function draw(c: CanvasRenderingContext2D, width: number, height: number) {
		const f: Frame = { left: label ? 64 : 8, right: width - 8, top: 26, bottom: height - 24, x: [0, 2], y: [-REACH, REACH] };
		c.font = FONT;
		c.fillStyle = INK.secondary;
		c.textBaseline = 'middle';
		c.fillText(title, f.left, 13);
		c.strokeStyle = INK.grid;
		c.lineWidth = 1;
		const line = (x0: number, y0: number, x1: number, y1: number) => {
			c.beginPath();
			c.moveTo(Math.round(x0) + 0.5, Math.round(y0) + 0.5);
			c.lineTo(Math.round(x1) + 0.5, Math.round(y1) + 0.5);
			c.stroke();
		};
		for (const v of levels) {
			line(f.left, toY(f, v), f.right, toY(f, v));
			c.textAlign = 'right';
			if (label) c.fillText(label(v), f.left - 6, toY(f, v));
		}
		for (const x of [0, 1, 2]) {
			line(Math.min(toX(f, x), f.right - 1), f.top, Math.min(toX(f, x), f.right - 1), f.bottom);
			c.textAlign = x === 0 ? 'left' : x === 1 ? 'center' : 'right';
			c.fillText(x === 0 ? 'Symbol' : `+${x}`, toX(f, x), f.bottom + 13);
		}
		c.textAlign = 'left';
		clipped(c, f, () => {
			c.strokeStyle = TRACE_COLOURS.live;
			c.globalAlpha = 0.3;
			for (const t of traces) {
				c.beginPath();
				t.forEach((v, i) => c.lineTo(toX(f, (2 * i) / (t.length - 1)), toY(f, v / 1000)));
				c.stroke();
			}
		});
	}
</script>

<Canvas {draw} role="img" aria-label="{title}: the signal between symbols, many of them on top of each other" />
