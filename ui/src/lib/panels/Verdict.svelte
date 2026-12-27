<script lang="ts">
	import { lab } from '#lib/lab.svelte';
	import Check from '@lucide/svelte/icons/circle-check';
	import Cross from '@lucide/svelte/icons/circle-x';
	import Minus from '@lucide/svelte/icons/circle-minus';
	const r = $derived(lab.limitResult);
</script>

{#if r}
	{#if r.tested === 0}
		<span class="inline-flex items-center gap-1.5 font-medium text-muted-foreground"><Minus class="size-4" />Limits not in range</span>
	{:else if r.pass}
		<span class="inline-flex items-center gap-1.5 font-medium"><Check class="size-4 text-good" />Pass</span>
	{:else}
		<span class="inline-flex items-center gap-1.5 font-medium"><Cross class="size-4 text-critical" />Fail</span>
	{/if}
{/if}
