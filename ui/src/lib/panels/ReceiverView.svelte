<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import * as Tabs from '#lib/components/ui/tabs';
	import { lab } from '#lib/lab.svelte';
	import ReceiverPlot from '#lib/plot/ReceiverPlot.svelte';
	import Waterfall from '#lib/plot/Waterfall.svelte';
	import { inUse, type Use } from '#lib/sa/reception';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import DecodedView from './DecodedView.svelte';
	import DigitalPlots from './DigitalPlots.svelte';
	import ReceiverControls from './ReceiverControls.svelte';
	import ReceiverData from './ReceiverData.svelte';
	import ReceiverDigital from './ReceiverDigital.svelte';
	import ReceiverSatellites from './ReceiverSatellites.svelte';
	import ReceiverSound from './ReceiverSound.svelte';
	import SatelliteView from './SatelliteView.svelte';

	const r = $derived(lab.server?.receiver);
	const radio = lab.radio;
	let tab = $state<Use | 'Satellites'>('Sound');
	/** what the plots show */
	const use = $derived<Use>(tab === 'Satellites' || (tab === 'Digital' && !r?.analyse) ? 'Sound' : tab);
	const USES = { Sound: 'What you hear', Digital: 'What is measured', Data: 'What is decoded' };

	/** What keeps the analyzer from feeding the receiver, if anything does. */
	const disturbed = $derived.by(() => {
		const s = lab.server;
		if (!s || !r?.on || r.path !== 'if') return null;
		if (!s.connected) return { text: 'The analyzer does not answer, so its frequency is not known.', fix: false };
		if (s.released) return { text: 'The front panel is in control: the frequencies here follow only after you take control back.', fix: false };
		if (s.running || s.settings.spanHz > 0) return { text: 'The analyzer is sweeping, so the receiver hears signals only in passing.', fix: !s.scan };
		return null;
	});
	$effect(() => {
		if (!r?.on) radio.clear();
	});
	// Results for other settings mean nothing.
	const signal = $derived(r && [r.analyse, r.modulation, r.symbolRate, r.rollOff, r.widthHz].join());
	$effect(() => {
		void signal;
		radio.digital = [];
	});
</script>

{#if !r}
	<div class="grid flex-1 place-items-center bg-card">
		<div class="max-w-md space-y-2 text-muted-foreground">
			<p class="font-medium text-foreground">No radio receiver is set up</p>
			<p>With an RTL-SDR on the analyzer's IF output, or on an antenna, this page shows and plays what it receives, and records it.</p>
			<p>Connect one to the computer that runs saweb, and start saweb with <code class="text-foreground">-receiver usb</code>. docs/WEB_UI.md tells how.</p>
		</div>
	</div>
{:else}
	{#if r.error}
		<div class="shrink-0 border-b bg-critical/15 px-3 py-1.5 text-xs" role="alert">Receiver: {r.error}</div>
	{/if}
	{#if disturbed}
		<div class="flex shrink-0 items-center gap-2 border-b bg-card px-3 py-1.5 text-xs" role="status">
			<TriangleAlert class="size-4 shrink-0 text-warning" /><span>{disturbed.text}</span>
			{#if disturbed.fix}<Button size="xs" variant="secondary" onclick={() => lab.receive({ on: true })}>Stop it here</Button>{/if}
		</div>
	{/if}
	<div class="flex min-h-0 flex-1">
		<aside class="w-[19rem] shrink-0 overflow-y-auto border-r bg-card" aria-label="Receiver settings"><ReceiverControls receiver={r} {use} /></aside>
		<main class="flex min-w-0 flex-1 flex-col bg-card">
			{#if r.on && radio.history.length > 0}
				<div class="flex min-h-9 shrink-0 items-center gap-x-4 px-3 py-1.5 text-xs">
					{#if inUse(r, use)}<span class="flex items-center gap-1.5"><span class="h-3 w-3 bg-white/20"></span>{USES[use]}</span>{/if}
					{#if use === 'Digital' && radio.digital.at(-1)?.locked === false}
						<span class="flex items-center gap-1.5" role="status"><TriangleAlert class="size-3.5 text-warning" />The settings do not match the signal</span>
					{/if}
					<span class="flex-1 text-right text-muted-foreground">{r.link}, tuner {r.tuner}</span>
				</div>
				<div class="flex min-h-0 flex-1"><ReceiverPlot receiver={r} {use} /></div>
				<div class="flex min-h-0 flex-1 border-t">
					{#if tab === 'Satellites'}
						<SatelliteView receiver={r} />
					{:else if use === 'Digital'}
						<DigitalPlots result={radio.digital.at(-1)} />
					{:else if use === 'Data'}
						<DecodedView receiver={r} />
					{:else}
						<Waterfall history={radio.history} bind:hover={radio.hover} unit="dB" />
					{/if}
				</div>
			{:else}
				<div class="grid flex-1 place-items-center text-muted-foreground {tab === 'Satellites' ? 'max-h-24' : ''}">
					{r.on ? (r.error ? 'Trying again' : 'Waiting for the receiver') : 'The receiver is off'}
				</div>
				{#if tab === 'Satellites'}<div class="flex min-h-0 flex-1 border-t"><SatelliteView receiver={r} /></div>{/if}
			{/if}
		</main>
		<aside class="flex w-80 shrink-0 flex-col border-l bg-card" aria-label="Sound, recording, digital signals, data and satellites">
			<Tabs.Root bind:value={tab} class="min-h-0 flex-1 gap-0">
				<Tabs.List variant="line" class="w-full shrink-0 border-b px-1">
					{#each [...Object.keys(USES), 'Satellites'] as t (t)}<Tabs.Trigger value={t} class="px-1 text-xs">{t}</Tabs.Trigger>{/each}
				</Tabs.List>
				<div class="min-h-0 flex-1 overflow-y-auto">
					<Tabs.Content value="Sound"><ReceiverSound receiver={r} /></Tabs.Content>
					<Tabs.Content value="Digital"><ReceiverDigital receiver={r} /></Tabs.Content>
					<Tabs.Content value="Data"><ReceiverData receiver={r} /></Tabs.Content>
					<Tabs.Content value="Satellites"><ReceiverSatellites receiver={r} /></Tabs.Content>
				</div>
			</Tabs.Root>
		</aside>
	</div>
{/if}
