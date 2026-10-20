<!-- Adapted from shadcn-svelte Rhea. See ../../THIRD_PARTY_NOTICES.md. -->
<script lang="ts">
	import { cn, type WithElementRef } from "../utils.js";
	import type { HTMLAttributes } from "svelte/elements";

	let {
		ref = $bindable(null),
		class: className,
		children,
		...restProps
	}: WithElementRef<HTMLAttributes<HTMLDivElement>> = $props();
</script>

<div
	bind:this={ref}
	data-slot="card-title"
	class={cn("cn-font-heading text-base font-medium", className)}
	{...restProps}
>
	{@render children?.()}
</div>
