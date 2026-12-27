<script lang="ts">
	import { lab } from '#lib/lab.svelte';
	import { AIRCRAFT_MS, number, readings, stations, text, type Station } from '#lib/sa/decoded';
	import type { ReceiverState } from '#lib/sa/types';
	import DataTable from './DataTable.svelte';

	let { receiver: r }: { receiver: ReceiverState } = $props();

	const radio = lab.radio;
	const kind = $derived(radio.kind);
	/** the server's time, in whole seconds so that the table rests in between */
	const now = $derived(Math.floor((radio.heard?.t ?? 0) / 1000) * 1000);
	const age = (m: Station) => Math.max(0, Math.round((now - m.t) / 1000));
	const showAge = (m: Station) => {
		const s = age(m);
		return s < 90 ? `${s} s` : s < 5400 ? `${Math.round(s / 60)} min` : `${Math.round(s / 3600)} h`;
	};
	const list = $derived(stations(radio.decoded, kind).filter((m) => kind !== 'aircraft' || now - m.t < AIRCRAFT_MS));
	const pages = $derived(kind === 'pagers' ? radio.decoded.filter((m) => m.kind === 'pagers').reverse() : []);
	const signal = (m: Station) => number(m.data, 'rssi') ?? NaN;
	const value = (m: Station, name: string) => number(m.data, name) ?? NaN;
	const show = (v: number, digits = 0) => (Number.isNaN(v) ? '—' : v.toFixed(digits).replace('-', '−'));
</script>

<div class="min-w-0 flex-1 overflow-auto px-1.5 py-1">
	{#if kind === 'pagers' ? pages.length === 0 : list.length === 0}
		<div class="grid h-full place-items-center text-muted-foreground">{r.decode === kind ? 'Nothing decoded yet' : 'Decoding is off'}</div>
	{:else if kind === 'aircraft'}
		<DataTable label="Aircraft" rows={list}
			columns={[
				{ id: 'flight', header: 'Flight', value: (m) => text(m.data, 'flight') || '—' },
				{ id: 'address', header: 'Address', value: (m) => m.source },
				{ id: 'alt', header: 'Height, ft', value: (m) => value(m, 'alt_baro'), show: (m) => text(m.data, 'alt_baro') || show(value(m, 'alt_baro')) },
				{ id: 'climb', header: 'Climb, ft/min', value: (m) => number(m.data, 'baro_rate') ?? value(m, 'geom_rate'), show: (m) => show(number(m.data, 'baro_rate') ?? value(m, 'geom_rate')) },
				{ id: 'speed', header: 'Speed, kn', value: (m) => value(m, 'gs'), show: (m) => show(value(m, 'gs')) },
				{ id: 'track', header: 'Track, °', value: (m) => value(m, 'track'), show: (m) => show(value(m, 'track')) },
				{ id: 'lat', header: 'Latitude', value: (m) => value(m, 'lat'), show: (m) => show(value(m, 'lat'), 4) },
				{ id: 'lon', header: 'Longitude', value: (m) => value(m, 'lon'), show: (m) => show(value(m, 'lon'), 4) },
				{ id: 'signal', header: 'Level, dB', value: signal, show: (m) => show(signal(m)) },
				{ id: 'age', header: 'Heard', value: age, show: showAge }
			]} />
	{:else if kind === 'sensors'}
		<DataTable label="Sensors" rows={list}
			columns={[
				{ id: 'source', header: 'Sensor', value: (m) => m.source },
				{ id: 'readings', header: 'Readings', value: (m) => readings(m.data), left: true },
				{ id: 'count', header: 'Messages', value: (m) => m.count },
				{ id: 'signal', header: 'Level, dB', value: signal, show: (m) => show(signal(m)) },
				{ id: 'age', header: 'Heard', value: age, show: showAge }
			]} />
	{:else}
		<DataTable label="Pager messages" rows={pages}
			columns={[
				{ id: 'time', header: 'Time', value: (m) => m.t, show: (m) => new Date(m.t).toLocaleTimeString() },
				{ id: 'address', header: 'Pager', value: (m) => Number(m.source), show: (m) => m.source },
				{ id: 'text', header: 'Message', value: (m) => text(m.data, 'text') || '(tone only)', left: true },
				{ id: 'function', header: 'Function', value: (m) => number(m.data, 'function') ?? 0 },
				{ id: 'bitRate', header: 'Bit/s', value: (m) => number(m.data, 'bitRate') ?? 0 }
			]} />
	{/if}
</div>
