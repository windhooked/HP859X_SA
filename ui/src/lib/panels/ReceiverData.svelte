<script lang="ts">
	import { api } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import { lab } from '#lib/lab.svelte';
	import { decodedCSV, KINDS, type Preset } from '#lib/sa/decoded';
	import { fileName } from '#lib/sa/export';
	import type { DecodeKind, ReceiverState } from '#lib/sa/types';
	import { download } from '#lib/utils';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import Pick from './Pick.svelte';
	import Section from './Section.svelte';

	let { receiver: r }: { receiver: ReceiverState } = $props();

	const radio = lab.radio;
	const kind = $derived(radio.kind);
	const program = $derived(r.decoders.find((d) => d.kind === kind));
	const count = $derived(radio.decoded.filter((m) => m.kind === kind).length);

	const choose = (k: DecodeKind) => {
		radio.kind = k;
		if (r.decode) void lab.receive({ decode: '' });
	};
	const tune = (p: Preset) => lab.receive({ decode: kind, centerHz: p.hz, listenHz: p.hz, rateHz: p.rateHz });
	const start = () => (kind === 'aircraft' ? tune(KINDS.aircraft.presets[0]) : lab.receive({ decode: kind }));
	function save() {
		const list = radio.decoded.filter((m) => m.kind === kind);
		download(new Blob([decodedCSV(list)], { type: 'text/csv' }), fileName(kind, list.at(-1)!.t, 'csv'));
	}
	const clear = () => lab.try(() => api.delete('receiver/decoded')).then((ok) => ok && (radio.decoded = []));
</script>

<Section title="Decode">
	<Pick label="What" value={kind} options={Object.entries(KINDS).map(([k, v]) => [k as DecodeKind, v.name])} set={choose} />
	<p class="text-xs text-muted-foreground">{KINDS[kind].about}</p>
	{#if program && !program.found}
		<p class="flex items-start gap-1.5 text-xs">
			<TriangleAlert class="mt-0.5 size-3.5 shrink-0 text-warning" />
			<span>This needs the program {program.name} on the computer that runs saweb. docs/WEB_UI.md tells how to install it.</span>
		</p>
	{/if}
	<Button size="sm" class="w-full" variant={r.decode ? 'secondary' : 'default'} disabled={!r.on && !r.decode}
		onclick={() => (r.decode ? lab.receive({ decode: '' }) : start())}>{r.decode ? 'Stop decoding' : 'Start decoding'}</Button>
	<div class="grid grid-cols-[4.75rem_1fr] gap-x-2">
		<span class="pt-1 text-xs text-muted-foreground">Decode at</span>
		<div class="flex flex-wrap gap-1.5">
			{#each KINDS[kind].presets as p (p.hz)}<Button size="xs" variant="outline" disabled={!r.on} onclick={() => tune(p)}>{p.name}</Button>{/each}
		</div>
	</div>
	{#if r.decodeError}
		<p class="flex items-start gap-1.5 text-xs" role="alert"><TriangleAlert class="mt-0.5 size-3.5 shrink-0 text-warning" /><span class="wrap-anywhere">Decoding: {r.decodeError}</span></p>
	{/if}
</Section>

<Section title="Messages">
	<p class="text-xs text-muted-foreground">{count === 0 ? 'None yet' : `${count} on this page`}. The last ones are kept until saweb ends.</p>
	<div class="flex gap-1.5">
		<Button size="sm" variant="outline" class="flex-1" disabled={count === 0} onclick={save}>Save as CSV</Button>
		<Button size="sm" variant="outline" class="flex-1" disabled={radio.decoded.length === 0} onclick={clear}>Clear all</Button>
	</div>
	{#if kind === 'pagers'}
		<p class="text-xs text-muted-foreground">Pager messages can be private. In many countries you may not listen to, keep or pass on messages for others.</p>
	{/if}
</Section>
