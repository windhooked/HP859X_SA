<script lang="ts">
	import { INK, TRACE_COLOURS } from '#lib/sa/colours';
	import { compass, onSky } from '#lib/sa/satellites';
	import type { SatellitePass, SkyPoint } from '#lib/sa/types';

	let { pass, at, name }: {
		pass: SatellitePass;
		/** where the satellite is now */
		at?: { azimuth: number; elevation: number };
		name: string;
	} = $props();

	const R = 100;
	const place = (p: { azimuth: number; elevation: number }) => onSky(p.azimuth, p.elevation).map((v) => v * R) as [number, number];
	const line = $derived((pass.path ?? []).map((p) => place(p).map((v) => v.toFixed(1)).join(',')).join(' '));
	const time = (t: number) => new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
	const now = $derived(at && at.elevation >= 0 ? place(at) : null);

	let hover = $state.raw<SkyPoint | null>(null);
	function point(e: PointerEvent) {
		const box = (e.currentTarget as SVGSVGElement).getScreenCTM()!.inverse();
		const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(box);
		let best = 20;
		hover = null;
		for (const q of pass.path ?? []) {
			const [x, y] = place(q);
			const d = Math.hypot(x - p.x, y - p.y);
			if (d < best) [best, hover] = [d, q];
		}
	}
	const about = $derived(
		`${name} rises in the ${compass(pass.rise.azimuth)} at ${time(pass.rise.t)}, is highest at ${Math.round(pass.top.elevation)}° in the ${compass(pass.top.azimuth)}, and sets in the ${compass(pass.set.azimuth)} at ${time(pass.set.t)}`
	);
	/** the ends of the path, with labels towards the middle and beside the path */
	const ends = $derived(
		[pass.rise, pass.set].map((p, i) => {
			const [x, y] = place(p);
			return { x, y, dx: (x < 0 ? 1 : -1) * (Math.abs(x) < 15 ? 14 : 7), dy: place(pass.top)[1] < y ? 13 : -7, anchor: x < 0 ? 'start' : 'end', text: `${i ? 'Sets' : 'Rises'} ${time(p.t)}` } as const;
		})
	);
	const hovered = $derived(hover ? place(hover) : null);
</script>

<figure class="flex h-full w-72 shrink-0 flex-col p-2">
	<svg viewBox="-116 -116 232 232" class="min-h-0 flex-1" role="img" aria-label={about} onpointermove={point} onpointerleave={() => (hover = null)}>
		{#each [0, 30, 60] as e (e)}
			<circle r={((90 - e) / 90) * R} fill="none" stroke={INK.grid} />
			{#if e > 0}<text x="3" y={(-(90 - e) / 90) * R - 2} font-size="8" fill={INK.secondary}>{e}°</text>{/if}
		{/each}
		<path d="M{-R} 0H{R}M0 {-R}V{R}" stroke={INK.grid} />
		{#each [['N', 0, -107], ['E', 108, 0], ['S', 0, 108], ['W', -108, 0]] as const as [t, x, y] (t)}
			<text {x} {y} font-size="10" fill={INK.secondary} text-anchor="middle" dominant-baseline="central">{t}</text>
		{/each}
		<polyline points={line} fill="none" stroke={TRACE_COLOURS.live} stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
		{#each ends as e, i (i)}
			<circle cx={e.x} cy={e.y} r="3" fill={INK.surface} stroke={TRACE_COLOURS.live} stroke-width="1.5" />
			<text x={e.x + e.dx} y={e.y + e.dy} text-anchor={e.anchor} font-size="8.5" fill={INK.text}>{e.text}</text>
		{/each}
		{#if now}<circle cx={now[0]} cy={now[1]} r="5" fill={INK.text} stroke={INK.surface} stroke-width="2" />{/if}
		{#if hovered}<circle cx={hovered[0]} cy={hovered[1]} r="4" fill={TRACE_COLOURS.live} stroke={INK.surface} stroke-width="2" />{/if}
	</svg>
	<figcaption class="h-8 text-center text-xs text-muted-foreground">
		{#if hover}{new Date(hover.t).toLocaleTimeString()}, {hover.elevation.toFixed(0)}° high, {hover.azimuth.toFixed(0)}° {compass(hover.azimuth)}
		{:else}{name}, highest {pass.top.elevation.toFixed(0)}°{#if now}. The white dot is now.{/if}{/if}
	</figcaption>
</figure>
