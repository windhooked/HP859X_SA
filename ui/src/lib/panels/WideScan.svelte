<script lang="ts">
	import { api } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { lab } from '#lib/lab.svelte';
	import type { Scan } from '#lib/sa/types';
	import { lastX } from '#lib/sa/spectrum';
	import { formatHz, formatSeconds, parseHz, step13 } from '#lib/sa/units';
	import Field from './Field.svelte';
	import Saved from './Saved.svelte';
	import Section from './Section.svelte';

	let startHz = $state(0);
	let stopHz = $state(1e9);
	let sweeps = $state(10);
	let rbwHz = $state(0);

	const progress = $derived(lab.server?.scan);
	const step = $derived((stopHz - startHz) / (sweeps * 400));
	const rbw = $derived(rbwHz || lab.server?.settings.rbwHz || 0);
	/** enough sweeps that the points are no further apart than the filter is wide */
	const enough = $derived(rbw > 0 ? Math.min(250, Math.max(1, Math.ceil((stopHz - startHz) / 400 / rbw))) : 10);

	function presentRange() {
		const s = lab.server?.settings;
		if (s && s.stopHz > s.startHz) [startHz, stopHz] = [s.startHz, s.stopHz];
	}

	const shown = (): Scan | null => {
		const s = lab.current;
		if (lab.source !== 'scan' || !s || progress) return null;
		return { startHz: s.x0, stepHz: s.dx, t: s.t, settings: s.settings, levels: Array.from(s.levels) };
	};
</script>

<Section title="Wide scan">
	{#snippet aside()}<Button size="xs" variant="outline" disabled={!lab.server} onclick={presentRange}>Use the present range</Button>{/snippet}
	<p class="text-xs text-muted-foreground">Splits a range into many sweeps and joins them, for far more than the 401 points of one sweep.</p>
	<Field label="Start" value={startHz} show={formatHz} parse={parseHz} set={(v) => (startHz = v)} />
	<Field label="Stop" value={stopHz} show={formatHz} parse={parseHz} set={(v) => (stopHz = v)} />
	<Field label="Resolution" value={rbwHz} show={(v) => (v ? formatHz(v) : 'as set now')} parse={(t) => (t.trim() === '' ? 0 : parseHz(t))}
		set={(v) => (rbwHz = v)} step={(v, up) => step13(v || rbw || 1e5, up)} auto={() => (rbwHz = 0)} hint="Resolution bandwidth for the scan" />
	<Field label="Sweeps" value={sweeps} show={String} parse={(t) => { const n = parseInt(t); return n >= 1 && n <= 250 ? n : null; }}
		set={(v) => (sweeps = v)} step={(v, up) => Math.min(250, Math.max(1, v + (up ? 1 : -1)))} hint="1 to 250" />
	{#if step > 0}
		<p class="text-xs text-muted-foreground">{(sweeps * 400 + 1).toLocaleString('en')} points, {formatHz(step, step / 100)} apart.
			{#if step > rbw * 1.001 && rbw > 0}
				That is more than the resolution bandwidth.
				{#if enough > sweeps}<button class="underline underline-offset-4" onclick={() => (sweeps = enough)}>Use {enough} sweeps</button>{/if}
			{/if}
		</p>
	{/if}
	{#if progress}
		<div class="h-1.5 overflow-hidden rounded-full bg-[#0e3d7e]" role="progressbar" aria-valuenow={progress.done} aria-valuemax={progress.sweeps} aria-label="Scan">
			<div class="h-full bg-[#338ced]" style:width="{(100 * progress.done) / progress.sweeps}%"></div>
		</div>
		<div class="flex items-center justify-between text-xs">
			<span>Sweep {Math.min(progress.done + 1, progress.sweeps)} of {progress.sweeps}</span>
			<Button size="sm" variant="outline" onclick={() => lab.try(() => api.delete('scan'))}>Stop</Button>
		</div>
	{:else}
		<Button size="sm" class="w-full" disabled={!lab.ready || !(stopHz > startHz)}
			onclick={() => lab.startScan({ startHz, stopHz, sweeps, rbwHz: rbwHz || undefined })}>Start the scan</Button>
	{/if}
	<p class="text-xs text-muted-foreground">Your settings come back afterwards. Drag on the spectrum to look closer.</p>
</Section>

<Section title="Saved scans">
	{#if lab.source !== 'scan'}
		<Button size="sm" variant="outline" class="w-full" onclick={() => lab.showLastScan()}>Show the last scan</Button>
	{:else if lab.current && !progress}
		<p class="text-xs text-muted-foreground">
			{formatHz(lab.current.x0)} to {formatHz(lastX(lab.current))}, {new Date(lab.current.t).toLocaleString()}, sweep time {formatSeconds(lab.current.settings.sweepS)}
		</p>
	{/if}
	<Saved kind="scans" what="scan" item={shown} open={(_, s: Scan) => lab.showScan(s)} />
</Section>
