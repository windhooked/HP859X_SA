<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import Trash from '@lucide/svelte/icons/trash-2';

	// Deleting cannot be undone, so it takes a second press.
	let { name, act, disabled = false }: { name: string; act: () => void; disabled?: boolean } = $props();
	let sure = $state(false);
</script>

{#if sure}
	<Button size="xs" variant="destructive" onclick={act} onblur={() => (sure = false)} autofocus>Delete</Button>
{:else}
	<Button size="icon-xs" variant="ghost" {disabled} aria-label="Delete {name}" onclick={() => (sure = true)}><Trash /></Button>
{/if}
