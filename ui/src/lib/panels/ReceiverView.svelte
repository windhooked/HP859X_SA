<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { lab } from '#lib/lab.svelte';
	import ReceiverPlot from '#lib/plot/ReceiverPlot.svelte';
	import Waterfall from '#lib/plot/Waterfall.svelte';
	import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
	import ReceiverControls from './ReceiverControls.svelte';
	import ReceiverSound from './ReceiverSound.svelte';

	const r = $derived(lab.server?.receiver);
	const radio = lab.radio;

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
		<aside class="w-[19rem] shrink-0 overflow-y-auto border-r bg-card" aria-label="Receiver settings"><ReceiverControls receiver={r} /></aside>
		<main class="flex min-w-0 flex-1 flex-col bg-card">
			{#if r.on && radio.history.length > 0}
				<div class="flex min-h-9 shrink-0 items-center gap-x-4 px-3 py-1.5 text-xs">
					<span class="flex items-center gap-1.5"><span class="h-3 w-3 bg-white/20"></span>What you hear</span>
					<span class="flex-1 text-right text-muted-foreground">{r.link}, tuner {r.tuner}</span>
				</div>
				<div class="flex min-h-0 flex-1"><ReceiverPlot receiver={r} /></div>
				<div class="flex min-h-0 flex-1 border-t"><Waterfall history={radio.history} bind:hover={radio.hover} unit="dB" /></div>
			{:else}
				<div class="grid flex-1 place-items-center text-muted-foreground">
					{r.on ? (r.error ? 'Trying again' : 'Waiting for the receiver') : 'The receiver is off'}
				</div>
			{/if}
		</main>
		<aside class="w-80 shrink-0 overflow-y-auto border-l bg-card" aria-label="Sound and recording"><ReceiverSound receiver={r} /></aside>
	</div>
{/if}
