<script lang="ts" generics="T extends RowData">
	import * as Table from '#lib/components/ui/table';
	import { createSortedRowModel, createTable, rowSortingFeature, sortFn_basic, tableFeatures, type RowData } from '@tanstack/svelte-table';
	import ArrowDown from '@lucide/svelte/icons/arrow-down';
	import ArrowUp from '@lucide/svelte/icons/arrow-up';
	import type { Snippet } from 'svelte';

	interface Column {
		id: string;
		header: string;
		value: (row: T) => number | string;
		show?: (row: T) => string;
		/** for text; numbers stand to the right */
		left?: boolean;
	}
	let {
		columns, rows, pick, actions, label
	}: {
		columns: Column[];
		rows: T[];
		/** makes rows clickable */
		pick?: { do: (row: T) => void; hint: (row: T) => string };
		actions?: Snippet<[T]>;
		label: string;
	} = $props();

	const features = tableFeatures({
		rowSortingFeature,
		sortedRowModel: createSortedRowModel(),
		sortFns: { basic: sortFn_basic }
	});
	const table = createTable({
		features,
		get columns() {
			return columns.map((c) => ({ id: c.id, header: c.header, accessorFn: c.value, sortFn: 'basic' as const }));
		},
		get data() {
			return rows;
		}
	});
	const ARIA = { asc: 'ascending', desc: 'descending', none: 'none' } as const;
	const byId = $derived(new Map(columns.map((c) => [c.id, c])));
</script>

<Table.Root aria-label={label} class="text-xs">
	<Table.Header>
		{#each table.getHeaderGroups() as group (group.id)}
			<Table.Row>
				{#each group.headers as header, i (header.id)}
					<Table.Head class="h-7 px-1.5 {i > 0 && !columns[i].left ? 'text-right' : ''}"
						aria-sort={ARIA[header.column.getIsSorted() || 'none']}>
						<button class="inline-flex items-center gap-1 hover:text-foreground" onclick={header.column.getToggleSortingHandler()}>
							{byId.get(header.column.id)?.header}
							{#if header.column.getIsSorted() === 'asc'}<ArrowUp class="size-3" />{:else if header.column.getIsSorted() === 'desc'}<ArrowDown class="size-3" />{/if}
						</button>
					</Table.Head>
				{/each}
				{#if actions}<Table.Head class="h-7 w-0 px-1"><span class="sr-only">Actions</span></Table.Head>{/if}
			</Table.Row>
		{/each}
	</Table.Header>
	<Table.Body>
		{#each table.getRowModel().rows as row (row.id)}
			<Table.Row>
				{#each columns as c, i (c.id)}
					<Table.Cell class="px-1.5 py-1 {i > 0 && !c.left ? 'text-right' : 'whitespace-normal'} {c.left ? 'wrap-anywhere' : ''}">
						{#if i === 0 && pick}
							<button class="text-left wrap-anywhere underline-offset-4 hover:underline" title={pick.hint(row.original)} onclick={() => pick.do(row.original)}>
								{c.show ? c.show(row.original) : c.value(row.original)}
							</button>
						{:else}{c.show ? c.show(row.original) : c.value(row.original)}{/if}
					</Table.Cell>
				{/each}
				{#if actions}<Table.Cell class="w-0 px-1 py-0.5 text-right">{@render actions(row.original)}</Table.Cell>{/if}
			</Table.Row>
		{/each}
	</Table.Body>
</Table.Root>
