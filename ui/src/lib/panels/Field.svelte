<script lang="ts">
	import { Button } from '#lib/components/ui/button';
	import { Input } from '#lib/components/ui/input';
	import { Label } from '#lib/components/ui/label';
	import Minus from '@lucide/svelte/icons/minus';
	import Plus from '@lucide/svelte/icons/plus';

	let {
		label, value, show, parse, set, step, auto, autoText = 'Auto', autoHint = 'Let the analyzer choose', hint, disabled = false
	}: {
		label: string;
		value: number | undefined;
		show: (v: number) => string;
		/** null when the text is not understood */
		parse: (text: string) => number | null;
		set: (v: number) => void;
		step?: (v: number, up: boolean) => number;
		auto?: () => void;
		autoText?: string;
		autoHint?: string;
		hint?: string;
		disabled?: boolean;
	} = $props();

	const id = $props.id();
	let text = $state<string | null>(null); // while it is being edited
	let wrong = $state(false);

	function commit() {
		if (text === null) return;
		const v = parse(text);
		wrong = v === null;
		if (v === null) return;
		text = null;
		if (v !== value) set(v);
	}

	function key(e: KeyboardEvent) {
		if (e.key === 'Enter') commit();
		else if (e.key === 'Escape') {
			text = null;
			wrong = false;
		} else if (step && value !== undefined && (e.key === 'ArrowUp' || e.key === 'ArrowDown')) {
			e.preventDefault();
			text = null;
			set(step(value, e.key === 'ArrowUp'));
		}
	}
</script>

<div class="grid grid-cols-[4.75rem_1fr] items-center gap-x-2">
	<Label for={id} class="text-xs text-muted-foreground">{label}</Label>
	<div class="flex items-center gap-1">
		<Input {id} {disabled} class="h-7 min-w-0 flex-1 px-2 text-xs md:text-xs" aria-invalid={wrong} title={hint}
			value={text ?? (value === undefined ? '' : show(value))}
			oninput={(e) => (text = e.currentTarget.value)}
			onfocus={(e) => e.currentTarget.select()}
			onblur={() => (wrong ? ((text = null), (wrong = false)) : commit())}
			onkeydown={key} autocomplete="off" />
		{#if step}
			<Button size="icon-xs" variant="ghost" {disabled} aria-label="Lower {label}" onclick={() => value !== undefined && set(step(value, false))}><Minus /></Button>
			<Button size="icon-xs" variant="ghost" {disabled} aria-label="Raise {label}" onclick={() => value !== undefined && set(step(value, true))}><Plus /></Button>
		{/if}
		{#if auto}
			<Button size="xs" variant="outline" {disabled} title={autoHint} onclick={auto}>{autoText}</Button>
		{/if}
	</div>
</div>
