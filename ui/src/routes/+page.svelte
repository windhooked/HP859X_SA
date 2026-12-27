<script lang="ts">
	import { api } from '#lib/api';
	import { Button } from '#lib/components/ui/button';
	import * as Tabs from '#lib/components/ui/tabs';
	import { lab, TRACE_LABELS, type TraceName } from '#lib/lab.svelte';
	import Controls from '#lib/panels/Controls.svelte';
	import Limits from '#lib/panels/Limits.svelte';
	import Markers from '#lib/panels/Markers.svelte';
	import Measure from '#lib/panels/Measure.svelte';
	import Pick from '#lib/panels/Pick.svelte';
	import Player from '#lib/panels/Player.svelte';
	import Recordings from '#lib/panels/Recordings.svelte';
	import Traces from '#lib/panels/Traces.svelte';
	import Verdict from '#lib/panels/Verdict.svelte';
	import ReceiverView from '#lib/panels/ReceiverView.svelte';
	import WideScan from '#lib/panels/WideScan.svelte';
	import MathPlot from '#lib/plot/MathPlot.svelte';
	import SpectrumPlot from '#lib/plot/SpectrumPlot.svelte';
	import Waterfall from '#lib/plot/Waterfall.svelte';
	import { INK, TRACE_COLOURS } from '#lib/sa/colours';
	import { fileName, toCSV } from '#lib/sa/export';
	import { formatHz, formatSeconds } from '#lib/sa/units';
	import Circle from '@lucide/svelte/icons/circle';
	import CircleCheck from '@lucide/svelte/icons/circle-check';
	import CircleX from '@lucide/svelte/icons/circle-x';
	import Hand from '@lucide/svelte/icons/hand';
	import Pause from '@lucide/svelte/icons/pause';
	import Play from '@lucide/svelte/icons/play';
	import Radio from '@lucide/svelte/icons/radio';
	import StepForward from '@lucide/svelte/icons/step-forward';
	import X from '@lucide/svelte/icons/x';
	import { onMount } from 'svelte';

	onMount(() => lab.connect());

	let spectrum = $state<HTMLCanvasElement | null>(null);
	let waterfall = $state<HTMLCanvasElement | null>(null);

	const server = $derived(lab.server);
	let tab = $state('Traces');
	const TABS = ['Traces', 'Markers', 'Limits', 'Measure', 'Scan', 'Files'];
	const readings = $derived(lab.source === 'scan' ? 'live' : lab.readFrom);

	const summary = $derived.by(() => {
		const s = lab.current?.settings;
		if (!s) return '';
		const range = lab.source === 'scan' ? '' : s.spanHz > 0 ? `Center ${formatHz(s.centerHz)}, span ${formatHz(s.spanHz)}, ` : `${formatHz(s.centerHz)}, zero span, `;
		return `${range}reference ${s.refLevel} dBm, ${s.dbPerDiv ? `${s.dbPerDiv} dB/div` : 'linear'}, attenuator ${s.attenDb} dB, RBW ${formatHz(s.rbwHz)}, VBW ${formatHz(s.vbwHz)}, sweep ${formatSeconds(s.sweepS)}`.replaceAll('-', '−');
	});

	function download(blob: Blob, name: string) {
		const a = document.createElement('a');
		a.href = URL.createObjectURL(blob);
		a.download = name;
		a.click();
		setTimeout(() => URL.revokeObjectURL(a.href), 10_000);
	}

	function saveCSV() {
		const s = lab.current;
		if (!s) return;
		const traces = Object.fromEntries(Object.entries(lab.traces)) as Record<string, ArrayLike<number>>;
		download(new Blob([toCSV(s, traces)], { type: 'text/csv' }), fileName('spectrum', s.t, 'csv'));
	}

	/** Saves what is on display, with the settings above it. */
	function savePicture() {
		const s = lab.current;
		if (!spectrum || !s) return;
		const parts = [spectrum, ...(waterfall ? [waterfall] : [])];
		const scale = spectrum.width / spectrum.clientWidth;
		const head = 44 * scale;
		const sheet = document.createElement('canvas');
		sheet.width = spectrum.width;
		sheet.height = head + parts.reduce((h, p) => h + p.height, 0);
		const c = sheet.getContext('2d')!;
		c.fillStyle = INK.surface;
		c.fillRect(0, 0, sheet.width, sheet.height);
		c.fillStyle = INK.text;
		c.font = `${12 * scale}px ui-sans-serif, system-ui, sans-serif`;
		c.fillText(`${server?.identity.model ?? ''}, ${new Date(s.t).toLocaleString()}`, 12 * scale, 18 * scale);
		c.fillStyle = INK.secondary;
		c.fillText(summary, 12 * scale, 35 * scale, sheet.width - 24 * scale);
		let y = head;
		for (const p of parts) {
			c.drawImage(p, 0, y);
			y += p.height;
		}
		sheet.toBlob((blob) => blob && download(blob, fileName('spectrum', s.t, 'png')));
	}
</script>

<div class="flex h-dvh min-w-[1080px] flex-col">
	<header class="flex h-12 shrink-0 items-center gap-3 border-b bg-card px-3">
		<h1 class="font-semibold">{server?.identity.model || 'Spectrum analyzer'}</h1>
		<span class="flex items-center gap-1.5 text-xs text-muted-foreground" title={server?.identity.firmware ? `Serial ${server.identity.serial}, firmware ${server.identity.firmware}` : undefined}>
			{#if lab.connected}<CircleCheck class="size-3.5 text-good" />{server?.link}
			{:else}<CircleX class="size-3.5 text-critical" />{lab.online ? 'Not connected' : 'No answer from saweb'}{/if}
		</span>
		<div class="flex rounded-md border p-0.5" role="group" aria-label="Show">
			{#each [['analyzer', 'Analyzer'], ['receiver', 'Receiver']] as const as [which, name] (which)}
				<Button size="xs" variant={lab.showing === which ? 'secondary' : 'ghost'} aria-pressed={lab.showing === which} onclick={() => (lab.showing = which)}>
					{name}{#if which === 'receiver' && server?.receiver?.on}<span class="sr-only">, on</span><Radio class="text-good" />{/if}
				</Button>
			{/each}
		</div>
		{#if lab.showing === 'analyzer'}
		<div class="mx-auto flex items-center gap-1.5">
			<Button size="sm" variant={server?.running ? 'secondary' : 'default'} disabled={!lab.ready} onclick={() => lab.try(() => api.post('run', !server?.running))}>
				{#if server?.running}<Pause />Stop{:else}<Play />Run{/if}
			</Button>
			<Button size="sm" variant="outline" disabled={!lab.ready || server?.running} onclick={() => lab.try(() => api.post('single'))}><StepForward />Single</Button>
			{#if server?.recording}
				<Button size="sm" variant="outline" onclick={() => lab.try(() => api.delete('recording'))}>
					<Circle class="fill-critical text-critical" />Stop recording ({server.recording.sweeps})
				</Button>
			{:else}
				<Button size="sm" variant="outline" disabled={!lab.connected} onclick={() => lab.try(() => api.post('recording', ''))}><Circle />Record</Button>
			{/if}
		</div>
		<Button size="sm" variant="outline" disabled={!lab.current} onclick={saveCSV}>Save CSV</Button>
		<Button size="sm" variant="outline" disabled={!lab.current} onclick={savePicture}>Save picture</Button>
		{:else}<span class="flex-1"></span>{/if}
		<Button size="sm" variant="outline" disabled={!lab.connected || !!server?.scan} title="Lets you use the knobs and keys of the instrument"
			onclick={() => lab.try(() => api.post('release', !server?.released))}>
			<Hand />{server?.released ? 'Take control back' : 'Use the front panel'}
		</Button>
	</header>

	{#if lab.problem}
		<div class="flex shrink-0 items-center gap-2 border-b bg-critical/15 px-3 py-1.5 text-xs" role="alert">
			<CircleX class="size-4 shrink-0 text-critical" /><span class="flex-1">{lab.problem}</span>
			<Button size="icon-xs" variant="ghost" aria-label="Close" onclick={() => (lab.problem = '')}><X /></Button>
		</div>
	{/if}
	{#if server && !lab.connected}
		<div class="shrink-0 border-b bg-card px-3 py-1.5 text-xs" role="status">
			{lab.online ? `Trying to reach the analyzer. ${server.error ?? ''}` : 'The saweb program does not answer. Trying again.'}
		</div>
	{:else if server?.error}
		<div class="shrink-0 border-b bg-critical/15 px-3 py-1.5 text-xs" role="alert">{server.error}</div>
	{:else if server?.released}
		<div class="shrink-0 border-b bg-card px-3 py-1.5 text-xs" role="status">The front panel is in control. Sweeps are not read until you take control back.</div>
	{/if}

	{#if lab.showing === 'receiver'}<ReceiverView />{:else}
	<div class="flex min-h-0 flex-1">
		<aside class="w-[19rem] shrink-0 overflow-y-auto border-r bg-card" aria-label="Settings"><Controls /></aside>

		<main class="flex min-w-0 flex-1 flex-col bg-card">
			<div class="flex min-h-9 shrink-0 items-center gap-x-4 gap-y-1 px-3 py-1.5 text-xs">
				{#if lab.source !== 'live'}
					<span class="font-medium">{lab.source === 'scan' ? (server?.scan ? 'Scan in progress' : 'Wide scan') : `Recording ${lab.recording?.name}`}</span>
					<Button size="xs" variant="secondary" onclick={() => lab.showLive()}>Back to live</Button>
				{/if}
				{#each (Object.keys(lab.traces) as TraceName[]).toReversed() as key (key)}
										<span class="flex items-center gap-1.5 whitespace-nowrap">
						<span class="h-0.5 w-4 rounded-full" style:background={TRACE_COLOURS[key]}></span>
						{key === 'live' && lab.source !== 'live' ? 'Sweep' : TRACE_LABELS[key]}
					</span>
				{/each}
				<span class="min-w-0 flex-1 truncate text-right text-muted-foreground" title={summary}>
					{lab.source === 'live' ? '' : summary /* the live settings are on the left */}
				</span>
				<Verdict />
			</div>
			{#if lab.current}
				<div class="flex min-h-0 flex-[3]"><SpectrumPlot bind:canvas={spectrum} /></div>
				{#if lab.math && typeof lab.math !== 'string'}<MathPlot result={lab.math} />{/if}
				{#if lab.source !== 'scan'}
					<div class="flex min-h-0 flex-[2] border-t"><Waterfall history={lab.history} view={lab.view} bind:hover={lab.hover} bind:canvas={waterfall} /></div>
				{/if}
				<Player />
			{:else}
				<div class="grid flex-1 place-items-center text-muted-foreground">
					{lab.connected ? (server?.running ? 'Waiting for the first sweep' : 'Press Run or Single to sweep') : 'No connection to the analyzer'}
				</div>
			{/if}
		</main>

		<aside class="flex w-80 shrink-0 flex-col border-l bg-card" aria-label="Analysis">
			<Tabs.Root bind:value={tab} class="min-h-0 flex-1 gap-0">
				<Tabs.List variant="line" class="w-full shrink-0 border-b px-1">
					{#each TABS as t (t)}<Tabs.Trigger value={t} class="px-1 text-xs">{t}</Tabs.Trigger>{/each}
				</Tabs.List>
				{#if lab.source !== 'scan'}
					<div class="border-b px-3 py-2">
						<Pick label="Read from" value={readings}
							options={[['live', lab.source === 'live' ? 'Live' : 'Sweep'], ['max', 'Max hold'], ['average', 'Average'], ['min', 'Min hold']]}
							set={(v) => (lab.readFrom = v)} />
					</div>
				{/if}
				<div class="min-h-0 flex-1 overflow-y-auto">
					<Tabs.Content value="Traces"><Traces /></Tabs.Content>
					<Tabs.Content value="Markers"><Markers /></Tabs.Content>
					<Tabs.Content value="Limits"><Limits /></Tabs.Content>
					<Tabs.Content value="Measure"><Measure active={tab === 'Measure'} /></Tabs.Content>
					<Tabs.Content value="Scan"><WideScan /></Tabs.Content>
					<Tabs.Content value="Files"><Recordings /></Tabs.Content>
				</div>
			</Tabs.Root>
		</aside>
	</div>
	{/if}
</div>
