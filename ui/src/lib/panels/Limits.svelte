<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { Switch } from '#lib/components/ui/switch';
	import { lab, type LimitSet } from '#lib/lab.svelte';
	import { formatBands, parseBands, DEFAULT_BANDS, type BandLabel } from '#lib/sa/bands';
	import { formatLimitPoints, limitFrom, parseLimitPoints, type LimitLine } from '#lib/sa/limits';
	import { xAt } from '#lib/sa/spectrum';
	import { formatHz, formatLevel, parseDB } from '#lib/sa/units';
	import Field from './Field.svelte';
	import Saved from './Saved.svelte';
	import Section from './Section.svelte';
	import Verdict from './Verdict.svelte';

	const textOf = (kind: LimitLine['kind']) =>
		(lab.limits?.lines ?? []).filter((l) => l.kind === kind).map((l) => formatLimitPoints(l.points)).join('\n');
	let upper = $state(textOf('upper'));
	let lower = $state(textOf('lower'));
	let wrong = $state('');
	let margin = $state(6);
	let bandText = $state(formatBands(lab.bands));
	let bandsWrong = $state('');
	const area = 'w-full rounded-lg border border-input bg-input/30 px-2 py-1.5 font-mono text-xs outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50';

	function apply() {
		try {
			const lines: LimitLine[] = [
				{ kind: 'upper' as const, points: parseLimitPoints(upper) },
				{ kind: 'lower' as const, points: parseLimitPoints(lower) }
			].filter((l) => l.points.length > 0);
			lab.limits = lines.length > 0 ? { name: '', lines } : null;
			wrong = '';
		} catch (e) {
			wrong = (e as Error).message;
		}
	}

	function applyBands() {
		try {
			lab.bands = parseBands(bandText);
			bandsWrong = '';
		} catch (e) {
			bandsWrong = (e as Error).message;
		}
	}

	const r = $derived(lab.limitResult);
	const s = $derived(lab.measured);
</script>

<Section title="Limits">
	{#snippet aside()}<Verdict />{/snippet}
	{#if r && s && r.tested > 0}
		<p class="text-xs">
			{r.marginDB >= 0 ? 'Least margin' : 'Worst excess'} <span class="font-medium">{formatLevel(Math.abs(r.marginDB), 'dB')}</span>
			at {formatHz(xAt(s, r.worst), s.dx / 10)}{r.failures.length > 0 ? `, ${r.failures.length} ${r.failures.length === 1 ? 'place' : 'places'} beyond a limit` : ''}
		</p>
	{/if}
	<label class="block space-y-1 text-xs"><span class="text-muted-foreground">Upper limit, one point per line</span>
		<textarea class={area} rows={5} bind:value={upper} oninput={apply} placeholder={'88 MHz, -40\n108 MHz, -40'} spellcheck={false}></textarea></label>
	<label class="block space-y-1 text-xs"><span class="text-muted-foreground">Lower limit</span>
		<textarea class={area} rows={3} bind:value={lower} oninput={apply} spellcheck={false}></textarea></label>
	{#if wrong}<p class="text-xs text-destructive">{wrong}</p>{/if}
	<Field label="Margin" value={margin} show={(v) => `${v} dB`} parse={parseDB} set={(v) => (margin = v)} step={(v, up) => v + (up ? 1 : -1)} />
	<Button size="sm" variant="outline" class="w-full" disabled={s?.kind !== 'frequency'}
		onclick={() => { upper = formatLimitPoints(limitFrom(s!, margin)); apply(); }}>
		Make an upper limit from the trace
	</Button>
	<Saved kind="limits" what="limit" item={() => lab.limits}
		open={(name, set: LimitSet) => { lab.limits = { ...set, name }; upper = textOf('upper'); lower = textOf('lower'); wrong = ''; }} />
</Section>

<Section title="Band labels">
	{#snippet aside()}<Switch size="sm" bind:checked={lab.showBands} aria-label="Show the band labels" />{/snippet}
	<textarea class={area} rows={6} bind:value={bandText} oninput={applyBands} aria-label="Band labels" spellcheck={false}></textarea>
	{#if bandsWrong}<p class="text-xs text-destructive">{bandsWrong}</p>{/if}
	<p class="text-xs text-muted-foreground">Common uses in ITU Region 1. They are a guide only; check the national frequency table.</p>
	<Button size="xs" variant="outline" onclick={() => { bandText = formatBands(DEFAULT_BANDS); applyBands(); }}>Back to the standard list</Button>
	<Saved kind="labels" what="list of labels" item={() => lab.bands} open={(_, b: BandLabel[]) => { bandText = formatBands(b); applyBands(); }} />
</Section>
