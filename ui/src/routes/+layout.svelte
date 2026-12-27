<script lang="ts">
	import './layout.css';
	import { QueryClient, QueryClientProvider } from '@tanstack/svelte-query';
	import type { LayoutProps } from './$types';

	let { children }: LayoutProps = $props();
	const client = new QueryClient();
</script>

<svelte:head>
	<title>Spectrum analyzer</title>
</svelte:head>

<QueryClientProvider {client}>{@render children()}</QueryClientProvider>
