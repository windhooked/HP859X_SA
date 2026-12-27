<script lang="ts">
	import { INK, TRACE_COLOURS } from '#lib/sa/colours';
	import { MODULATIONS } from '#lib/sa/digital';
	import type { DigitalResult } from '#lib/sa/types';
	import Canvas from './Canvas.svelte';
	import { clipped, FONT, toX, toY, type Frame } from './plot';

	let { result: d }: { result: DigitalResult } = $props();
	const REACH = 1.6;

	function draw(c: CanvasRenderingContext2D, width: number, height: number) {
		const size = Math.min(width - 16, height - 34);
		const left = (width - size) / 2;
		const f: Frame = { left, right: left + size, top: 26, bottom: 26 + size, x: [-REACH, REACH], y: [-REACH, REACH] };
		c.font = FONT;
		c.fillStyle = INK.secondary;
		c.textBaseline = 'middle';
		c.fillText('Constellation', left, 13);
		c.strokeStyle = INK.grid;
		c.lineWidth = 1;
		c.strokeRect(f.left + 0.5, f.top + 0.5, size - 1, size - 1);
		for (const line of [[toX(f, 0), f.top, toX(f, 0), f.bottom], [f.left, toY(f, 0), f.right, toY(f, 0)]]) {
			c.beginPath();
			c.moveTo(Math.round(line[0]) + 0.5, Math.round(line[1]) + 0.5);
			c.lineTo(Math.round(line[2]) + 0.5, Math.round(line[3]) + 0.5);
			c.stroke();
		}
		clipped(c, f, () => {
			c.fillStyle = TRACE_COLOURS.live;
			c.globalAlpha = 0.5;
			const p = d.points ?? [];
			for (let i = 0; i + 1 < p.length; i += 2) {
				c.beginPath();
				c.arc(toX(f, p[i] / 1000), toY(f, p[i + 1] / 1000), 2, 0, 2 * Math.PI);
				c.fill();
			}
			c.globalAlpha = 1;
			c.strokeStyle = INK.text;
			for (const [i, q] of MODULATIONS[d.modulation].points ?? []) {
				const [x, y] = [toX(f, i), toY(f, q)];
				c.beginPath();
				c.moveTo(x - 4, y);
				c.lineTo(x + 4, y);
				c.moveTo(x, y - 4);
				c.lineTo(x, y + 4);
				c.stroke();
			}
		});
	}
</script>

<Canvas {draw} role="img" aria-label="Constellation: the received symbols, and crosses where they should be" />
