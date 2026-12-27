<script lang="ts">
	import type { Snippet } from 'svelte';
	let { title, children, aside }: { title: string; children: Snippet; aside?: Snippet } = $props();
</script>

<section class="space-y-2 border-b px-3 py-3 last:border-b-0">
	<div class="flex min-h-6 items-center justify-between gap-2">
		<h2 class="text-xs font-semibold">{title}</h2>
		{@render aside?.()}
	</div>
	{@render children()}
</section>
