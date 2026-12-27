<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { lab } from '#lib/lab.svelte';
	import Pause from '@lucide/svelte/icons/pause';
	import Play from '@lucide/svelte/icons/play';

	const sweeps = $derived(lab.recording?.sweeps ?? []);
	const last = $derived(sweeps.length - 1);

	$effect(() => {
		if (!lab.playing) return;
		let before = performance.now();
		let left = 0;
		let request = requestAnimationFrame(function tick(now) {
			// After a time in the background, go on from where it was.
			left = lab.advance(left + Math.min(now - before, 250));
			before = now;
			request = requestAnimationFrame(tick);
		});
		return () => cancelAnimationFrame(request);
	});

	function toggle() {
		if (!lab.playing && lab.position === last) lab.seek(0);
		lab.playing = !lab.playing;
	}
</script>

{#if lab.recording}
	<div class="flex shrink-0 items-center gap-3 border-t px-3 py-2 text-xs">
		<Button size="icon-sm" variant="secondary" aria-label={lab.playing ? 'Pause' : 'Play'} onclick={toggle}>
			{#if lab.playing}<Pause />{:else}<Play />{/if}
		</Button>
		<input type="range" min="0" max={last} value={lab.position} class="min-w-0 flex-1 accent-[#338ced]" aria-label="Position"
			oninput={(e) => { lab.playing = false; lab.seek(Number(e.currentTarget.value)); }} />
		<span>{lab.position + 1} of {sweeps.length}</span>
		<span class="text-muted-foreground">{new Date(sweeps[lab.position].t).toLocaleTimeString()}</span>
		<label class="flex items-center gap-1.5 text-muted-foreground">Speed
			<select class="rounded border border-input bg-popover px-1 py-0.5 text-foreground" bind:value={lab.speed}>
				{#each [0.25, 1, 4, 16] as v (v)}<option value={v}>{v}×</option>{/each}
			</select>
		</label>
	</div>
{/if}
