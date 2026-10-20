<script lang="ts">
  import { Card, CardHeader, CardTitle, CardContent } from '@acalc/ui';
  import type { Snippet } from 'svelte';
  let { title, children }: { title?: string; children: Snippet } = $props();
</script>

<Card>
  {#if title}<CardHeader>
      <CardTitle><h2>{title}</h2></CardTitle>
    </CardHeader>{/if}
  <CardContent>{@render children()}</CardContent>
</Card>
