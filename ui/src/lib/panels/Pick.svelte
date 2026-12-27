<script lang="ts" generics="T extends string">
	import { Label } from '#lib/components/ui/label';
	import * as Select from '#lib/components/ui/select';

	let {
		label, value, options, set, disabled = false
	}: { label: string; value: T | undefined; options: [T, string][]; set: (v: T) => void; disabled?: boolean } = $props();
	const id = $props.id();
</script>

<div class="grid grid-cols-[4.75rem_1fr] items-center gap-x-2">
	<Label for={id} class="text-xs text-muted-foreground">{label}</Label>
	<Select.Root type="single" value={value ?? ''} onValueChange={(v) => v && v !== value && set(v as T)} {disabled}>
		<Select.Trigger {id} size="sm" class="w-full text-xs">
			{options.find(([v]) => v === value)?.[1] ?? value ?? ''}
		</Select.Trigger>
		<Select.Content>
			{#each options as [v, name] (v)}<Select.Item value={v} label={name} class="text-xs" />{/each}
		</Select.Content>
	</Select.Root>
</div>
