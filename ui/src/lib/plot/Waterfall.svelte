<script lang="ts">
	import { INK, WATERFALL, WATERFALL_CSS } from '#lib/sa/colours';
	import { indexAt, xAt, type Points } from '#lib/sa/spectrum';
	import { formatLevel, formatSeconds, formatX } from '#lib/sa/units';
	import Canvas from './Canvas.svelte';
	import { drawCrosshair, FONT, fromX, LEFT, RIGHT, toX, visible, type Frame } from './plot';

	let {
		history, view = null, hover = $bindable(null), unit = 'dBm', canvas = $bindable(null)
	}: {
		/** the last sweeps, newest last */
		history: Points[];
		/** the part of the x axis on display, or null for all of it */
		view?: [number, number] | null;
		/** where the pointer is, on the x axis */
		hover?: number | null;
		unit?: string;
		canvas?: HTMLCanvasElement | null;
	} = $props();

	const ROW = 2; // pixels
	let width = $state(0);
	let height = $state(0);
	let hoverRow = $state<number | null>(null);
	let manual = $state(false);
	let low = $state(-90);
	let high = $state(-20);

	const newest = $derived(history.at(-1));
	const frame = $derived.by((): Frame | null => {
		if (!newest || width === 0) return null;
		return { left: LEFT, right: width - RIGHT, top: 2, bottom: height - 4, x: visible(newest, view), y: [0, 1] };
	});
	const rows = $derived(frame ? Math.floor((frame.bottom - frame.top) / ROW) : 0);

	/** The usual noise and the strongest signal of each sweep. */
	const extremes = new WeakMap<Points, [number, number]>();
	function extremesOf(s: Points): [number, number] {
		let e = extremes.get(s);
		if (!e) {
			const l = Float32Array.from(s.levels).sort();
			extremes.set(s, (e = [l[l.length >> 3], l[l.length - 1]]));
		}
		return e;
	}

	/** The colour range: from the usual noise to the strongest signal of the last sweeps. */
	const range = $derived.by((): [number, number] => {
		if (manual) return [low, Math.max(high, low + 1)];
		let top = -Infinity;
		const floors: number[] = [];
		for (const s of history.slice(-60)) {
			const [floor, highest] = extremesOf(s);
			floors.push(floor);
			top = Math.max(top, highest);
		}
		if (floors.length === 0) return [-90, -20];
		const floor = Math.max(floors.sort((a, b) => a - b)[floors.length >> 1], -150);
		return [floor, Math.max(top, floor + 10)];
	});

	/** For each pixel, the first and last point under it; -1 where there is none. */
	function columns(s: Points, f: Frame, w: number): Int32Array<ArrayBuffer> {
		const out = new Int32Array(2 * w).fill(-1);
		for (let x = 0; x < w; x++) {
			const a = (fromX(f, f.left + x) - s.x0) / s.dx;
			const b = (fromX(f, f.left + x + 1) - s.x0) / s.dx;
			if (b < -0.5 || a > s.levels.length - 0.5) continue;
			const last = s.levels.length - 1;
			const from = Math.min(Math.max(Math.round(a), 0), last);
			out[2 * x] = from;
			out[2 * x + 1] = Math.min(Math.max(Math.ceil(b) - 1, from), last);
		}
		return out;
	}

	const sheet = document.createElement('canvas');

	function draw(c: CanvasRenderingContext2D) {
		const f = frame;
		if (!f || !newest) return;
		const w = Math.max(Math.floor(f.right - f.left), 1);
		const image = new ImageData(w, Math.max(rows, 1));
		const pixels = new Uint32Array(image.data.buffer);
		const [lo, hi] = range;
		let columnsOf: Points | null = null;
		let map = new Int32Array(0);
		for (let y = 0; y < rows; y++) {
			const s = history[history.length - 1 - y];
			if (!s) break;
			if (s.kind !== newest.kind) continue;
			if (!columnsOf || s.x0 !== columnsOf.x0 || s.dx !== columnsOf.dx) {
				map = columns(s, f, w);
				columnsOf = s;
			}
			for (let x = 0; x < w; x++) {
				let i = map[2 * x];
				if (i < 0) continue;
				let level = s.levels[i];
				for (const last = map[2 * x + 1]; i <= last; i++) if (s.levels[i] > level) level = s.levels[i];
				const shade = Math.round(((level - lo) / (hi - lo)) * 255);
				pixels[y * w + x] = WATERFALL[Math.min(Math.max(shade, 0), 255)];
			}
		}
		[sheet.width, sheet.height] = [w, image.height];
		sheet.getContext('2d')!.putImageData(image, 0, 0);
		c.imageSmoothingEnabled = false;
		c.drawImage(sheet, f.left, f.top, w, rows * ROW);

		c.font = FONT;
		c.fillStyle = INK.secondary;
		c.textAlign = 'right';
		c.textBaseline = 'middle';
		for (let y = 0; y < rows; y += 40) {
			const s = history[history.length - 1 - y];
			if (!s) break;
			const age = (newest.t - s.t) / 1000;
			c.fillText(y === 0 ? 'now' : `−${age < 10 ? age.toFixed(1) : age.toFixed(0)} s`, f.left - 8, Math.max(f.top + y * ROW, 9));
		}
		drawCrosshair(c, f, hover);
	}

	function move(e: PointerEvent) {
		if (!frame || !newest) return;
		const px = Math.min(Math.max(e.offsetX, frame.left), frame.right);
		hover = xAt(newest, indexAt(newest, fromX(frame, px)));
		hoverRow = Math.floor((e.offsetY - frame.top) / ROW);
	}

	const readout = $derived.by(() => {
		if (hoverRow === null || hover === null || !frame || !newest) return null;
		const s = history[history.length - 1 - hoverRow];
		if (!s || hover < s.x0 || hover > xAt(s, s.levels.length - 1)) return null;
		return {
			px: toX(frame, hover),
			level: formatLevel(s.levels[indexAt(s, hover)], unit),
			x: formatX(s.kind, hover, s.dx / 10),
			time: new Date(s.t).toLocaleTimeString(),
			age: formatSeconds((newest.t - s.t) / 1000)
		};
	});
</script>

<div class="relative flex min-h-0 flex-1 flex-col">
	<Canvas
		{draw} bind:width bind:height bind:canvas
		role="img" aria-label="Waterfall: the last sweeps, newest at the top"
		class="absolute inset-0 size-full cursor-crosshair"
		onpointermove={move}
		onpointerleave={() => (hover = hoverRow = null)}
	/>
	{#if readout}
		<div
			class="pointer-events-none absolute top-3 z-10 rounded-md border bg-popover/95 px-2.5 py-2 text-xs shadow-lg"
			style:left={readout.px < width / 2 ? `${readout.px + 14}px` : undefined}
			style:right={readout.px < width / 2 ? undefined : `${width - readout.px + 14}px`}
		>
			<div class="font-medium">{readout.level}</div>
			<div>{readout.x}</div>
			<div class="text-muted-foreground">{readout.time}, {readout.age} ago</div>
		</div>
	{/if}
	<div class="flex h-9 shrink-0 items-center gap-2 px-3 text-xs text-muted-foreground" style:padding-left="{LEFT}px">
		<span>{range[0].toFixed(0).replace('-', '−')}</span>
		<span class="h-2 w-32 rounded-sm" style:background={WATERFALL_CSS.replace('to top', 'to right')}></span>
		<span>{range[1].toFixed(0).replace('-', '−')} {unit}</span>
		<label class="ml-3 flex items-center gap-1.5">
			<input type="checkbox" class="accent-[#338ced]" checked={manual}
				onchange={(e) => {
					[low, high] = range.map(Math.round);
					manual = e.currentTarget.checked;
				}} />
			Fixed colours
		</label>
		{#if manual}
			<label class="flex items-center gap-1.5">from
				<input type="range" min="-140" max="0" bind:value={low} class="w-24 accent-[#338ced]" aria-label="Lowest level" /></label>
			<label class="flex items-center gap-1.5">to
				<input type="range" min="-130" max="30" bind:value={high} class="w-24 accent-[#338ced]" aria-label="Highest level" /></label>
		{/if}
	</div>
</div>
