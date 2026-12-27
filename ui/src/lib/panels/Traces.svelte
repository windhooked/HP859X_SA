<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { Switch } from '#lib/components/ui/switch';
	import { FORMULA_NAMES, lab, TRACE_LABELS, type TraceName } from '#lib/lab.svelte';
	import { TRACE_COLOURS } from '#lib/sa/colours';
	import type { Spectrum } from '#lib/sa/spectrum';
	import Field from './Field.svelte';
	import Saved from './Saved.svelte';
	import Section from './Section.svelte';

	const NAMES: TraceName[] = ['live', 'max', 'average', 'min', 'reference'];
	const EXAMPLES = [
		['A - R', 'Change from the reference'],
		['Avg - R', 'The same, from the average'],
		['Max - Min', 'How much the level varies'],
		['smooth(A, 9)', 'Live, smoothed over 9 points'],
		['pdiff(A, R)', 'Live less the power of the reference']
	];
	const noHold = (n: TraceName) => lab.source === 'scan' && n !== 'live' && n !== 'reference';
</script>

<Section title="Traces">
	{#snippet aside()}
		<Button size="xs" variant="outline" disabled={lab.source === 'scan'} onclick={() => lab.clearHold()}>Restart holds</Button>
	{/snippet}
	{#each NAMES as name (name)}
		<label class="flex items-center gap-2 text-xs">
			<Switch size="sm" bind:checked={lab.shown[name]} disabled={noHold(name) || (name === 'reference' && !lab.reference)} />
			<span class="h-0.5 w-4 rounded-full" style:background={TRACE_COLOURS[name]}></span>
			<span>{name === 'live' && lab.source !== 'live' ? 'Sweep' : TRACE_LABELS[name]}</span>
			<span class="ml-auto truncate text-muted-foreground">
				{name === 'reference' ? (lab.reference?.name ?? 'none') : FORMULA_NAMES[name]}
			</span>
		</label>
	{/each}
	<Field label="Average of" value={lab.averageCount} show={(v) => `${v} sweeps`}
		parse={(t) => { const n = parseInt(t); return n >= 1 && n <= 10000 ? n : null; }}
		set={(v) => (lab.averageCount = v)} />
	{#if lab.source !== 'scan'}<p class="text-xs text-muted-foreground">{lab.sweepsHeld} sweeps held. The average is of power.</p>{/if}
</Section>

<Section title="Reference">
	<Button size="sm" variant="outline" class="w-full" disabled={!lab.current} onclick={() => lab.setReference(`Taken ${new Date().toLocaleTimeString()}`, lab.measured)}>
		Use the {lab.readFrom === 'live' ? 'present trace' : TRACE_LABELS[lab.readFrom].toLowerCase()} as reference
	</Button>
	<Saved kind="references" what="reference"
		item={() => lab.reference && { ...lab.reference.spectrum, levels: Array.from(lab.reference.spectrum.levels) }}
		open={(name, s: Spectrum) => lab.setReference(name, s)} />
</Section>

<Section title="Trace math">
	{#snippet aside()}<Switch size="sm" bind:checked={lab.formulaOn} aria-label="Show the result of the formula" />{/snippet}
	<Input class="h-7 px-2 font-mono text-xs md:text-xs" aria-label="Formula" bind:value={lab.formulaText} spellcheck={false}
		aria-invalid={typeof lab.math === 'string'} oninput={() => (lab.formulaOn = true)} />
	{#if typeof lab.math === 'string'}<p class="text-xs text-destructive">{lab.math}</p>{/if}
	<ul class="space-y-1 text-xs">
		{#each EXAMPLES as [formula, what] (formula)}
			<li class="flex justify-between gap-2">
				<button class="font-mono underline-offset-4 hover:underline" onclick={() => ((lab.formulaText = formula), (lab.formulaOn = true))}>{formula}</button>
				<span class="text-right text-muted-foreground">{what}</span>
			</li>
		{/each}
	</ul>
	<p class="text-xs text-muted-foreground">
		A is the live trace and R the reference. Also: numbers, + − * / ( ), abs, min, max, smooth, and psum and pdiff, which add and subtract power.
	</p>
</Section>
