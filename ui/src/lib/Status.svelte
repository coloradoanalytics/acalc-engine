<script lang="ts">
  import { Badge, type BadgeVariant } from '@acalc/ui';
  let { state }: { state: string } = $props();
  let variant: BadgeVariant = $derived(
    state === 'ready' || state === 'completed'
      ? 'success'
      : state === 'failed' || state === 'rejected'
        ? 'destructive'
        : state === 'running' || state === 'starting' || state === 'working'
          ? 'warning'
          : 'secondary'
  );
</script>

<Badge {variant}
  ><span class="status-dot" aria-hidden="true"></span>{state}</Badge
>
