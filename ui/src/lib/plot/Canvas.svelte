<script lang="ts">
	import type { HTMLCanvasAttributes } from 'svelte/elements';

	let {
		draw,
		width = $bindable(0),
		height = $bindable(0),
		canvas = $bindable(null),
		...rest
	}: HTMLCanvasAttributes & {
		/** draws everything, in CSS pixels; runs again when what it reads changes */
		draw: (c: CanvasRenderingContext2D, width: number, height: number) => void;
		width?: number;
		height?: number;
		canvas?: HTMLCanvasElement | null;
	} = $props();

	$effect(() => {
		if (!canvas || width === 0 || height === 0) return;
		const scale = window.devicePixelRatio || 1;
		const [w, h] = [Math.round(width * scale), Math.round(height * scale)];
		if (canvas.width !== w || canvas.height !== h) [canvas.width, canvas.height] = [w, h];
		const c = canvas.getContext('2d')!;
		c.setTransform(scale, 0, 0, scale, 0, 0);
		c.clearRect(0, 0, width, height);
		draw(c, width, height);
	});
</script>

<div class="relative min-h-0 min-w-0 flex-1" bind:clientWidth={width} bind:clientHeight={height}>
	<canvas bind:this={canvas} class="absolute inset-0 size-full outline-none" {...rest}></canvas>
</div>
