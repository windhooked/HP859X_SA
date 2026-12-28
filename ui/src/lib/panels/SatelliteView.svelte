<script lang="ts">
	import { api } from '#lib/api';
	import { Input } from '#lib/components/ui/input';
	import { lab } from '#lib/lab.svelte';
	import SkyPlot from '#lib/plot/SkyPlot.svelte';
	import { compass, reaches } from '#lib/sa/satellites';
	import type { ReceiverState, SatellitePass } from '#lib/sa/types';
	import { formatHz } from '#lib/sa/units';
	import { createQuery } from '@tanstack/svelte-query';
	import DataTable from './DataTable.svelte';

	let { receiver: r }: { receiver: ReceiverState } = $props();

	const ROWS = 150;
	const radio = lab.radio;
	const list = createQuery(() => ({ queryKey: ['satellites'], queryFn: api.satellites }));
	const passes = createQuery(() => ({ queryKey: ['satellites', 'passes'], queryFn: api.passes, enabled: !!list.data?.station, refetchInterval: 60_000 }));
	const byNumber = $derived(new Map(list.data?.satellites.map((s) => [s.number, s])));

	const matching = $derived.by(() => {
		const words = radio.passSearch.toLowerCase().split(/\s+/).filter(Boolean);
		return (passes.data ?? []).filter((p) => {
			const s = byNumber.get(p.number);
			if (!s) return false;
			const text = `${s.name} ${s.transmitters.map((t) => `${t.mode} ${t.hz / 1e6}`).join(' ')}`.toLowerCase();
			return words.every((w) => text.includes(w));
		});
	});

	const chosen = $derived(radio.satellite ?? (r.track || null));
	const next = createQuery(() => ({
		queryKey: ['satellites', 'pass', chosen], queryFn: () => api.nextPass(chosen!), enabled: !!list.data?.station && chosen !== null, refetchInterval: 30_000
	}));

	const today = $derived(new Date(passes.dataUpdatedAt).toDateString());
	function time(t: number) {
		const d = new Date(t);
		return d.toDateString() === today ? d.toLocaleTimeString() : `${d.toLocaleDateString([], { weekday: 'short' })} ${d.toLocaleTimeString()}`;
	}
	const within = (p: SatellitePass) => p.rise.t <= passes.dataUpdatedAt;
	/** the signals that the receiver reaches */
	const signals = (p: SatellitePass) => {
		const hz = [...new Set(byNumber.get(p.number)?.transmitters.filter((t) => reaches(r.path, t.hz)).map((t) => t.hz))];
		return hz.slice(0, 3).map((v) => formatHz(v)).join(', ') + (hz.length > 3 ? ` and ${hz.length - 3} more` : '') || '—';
	};
</script>

{#if list.data && !list.data.station}
	<div class="grid flex-1 place-items-center text-muted-foreground">Enter the position of your antenna to see when satellites pass</div>
{:else if list.error || passes.error}
	<div class="grid flex-1 place-items-center text-muted-foreground" role="alert">{(list.error ?? passes.error)?.message}</div>
{:else if passes.data && list.data}
	{#if next.data && chosen !== null}
		<SkyPlot pass={next.data} at={r.track === chosen ? radio.heard?.tracked : undefined} name={byNumber.get(chosen)?.name ?? ''} />
	{/if}
	<div class="flex min-w-0 flex-1 flex-col border-l first:border-l-0">
		<div class="flex shrink-0 items-center gap-3 px-3 py-1.5 text-xs">
			<Input class="h-7 w-52 px-2 text-xs md:text-xs" placeholder="Find a name, mode or MHz" aria-label="Find passes" bind:value={radio.passSearch} />
			<span class="text-muted-foreground">
				{matching.length} passes in the next 24 hours{matching.length > ROWS ? `, the first ${ROWS} are shown` : ''}
			</span>
		</div>
		<div class="min-h-0 flex-1 overflow-auto px-1.5 pb-1">
			{#if matching.length > 0}
				<DataTable label="Passes" rows={matching.slice(0, ROWS)}
					pick={{ do: (p) => (radio.satellite = p.number), hint: () => 'Show this satellite' }}
					columns={[
						{ id: 'name', header: 'Satellite', value: (p) => byNumber.get(p.number)?.name ?? '' },
						{ id: 'rise', header: 'Rises', value: (p) => p.rise.t, show: (p) => (within(p) ? 'Is up' : time(p.rise.t)) },
						{ id: 'set', header: 'Sets', value: (p) => p.set.t, show: (p) => time(p.set.t) },
						{ id: 'top', header: 'Highest', value: (p) => p.top.elevation, show: (p) => `${p.top.elevation.toFixed(0)}°` },
						{ id: 'way', header: 'From, to', value: (p) => p.rise.azimuth, show: (p) => `${compass(p.rise.azimuth)}, ${compass(p.set.azimuth)}` },
						{ id: 'signals', header: 'Signals', value: signals, left: true }
					]} />
			{:else}
				<div class="grid h-full place-items-center text-muted-foreground">
					{list.data.satellites.length === 0 ? 'Get the orbits first' : 'No passes'}
				</div>
			{/if}
		</div>
	</div>
{:else}
	<div class="grid flex-1 place-items-center text-muted-foreground">Calculating</div>
{/if}
