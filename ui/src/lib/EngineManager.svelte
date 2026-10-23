<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { Button } from '@acalc/ui';
  import EngineSelection from './EngineSelection.svelte';
  import type {
    EngineInventory,
    EngineCandidate,
    Snapshot,
    Submit
  } from './types';
  let {
    snapshot,
    token,
    submit,
    disabled
  }: { snapshot: Snapshot; token: string; submit: Submit; disabled: boolean } =
    $props();
  let inventory = $state<EngineInventory | null>(null);
  let scanning = $state(false);
  let error = $state('');
  let controller: AbortController | undefined;
  onMount(() => {
    void detect();
  });
  onDestroy(() => controller?.abort());
  async function detect() {
    scanning = true;
    error = '';
    controller = new AbortController();
    try {
      const response = await fetch('/ui/actions/engines/detect', {
        method: 'POST',
        body: new URLSearchParams({ token }),
        signal: controller.signal
      });
      const result = await response.json();
      if (!response.ok) throw new Error(result.notice ?? 'Detection failed.');
      inventory = result;
    } catch (e) {
      if (!controller.signal.aborted)
        error = e instanceof Error ? e.message : String(e);
    } finally {
      scanning = false;
    }
  }
  function groupFor(name: string, path: string) {
    return (
      inventory?.configured.find((c) => c.name === name)?.group ??
      inventory?.groups.find((g) => g.candidates.some((c) => c.path === path))
        ?.id
    );
  }
  function candidatesFor(name: string, path: string): EngineCandidate[] {
    return (
      inventory?.groups.find((g) => g.id === groupFor(name, path))
        ?.candidates ?? []
    );
  }
  function nextName(group: string) {
    const base = group.replace(/^engine-/, '');
    let name = base,
      n = 2;
    while (snapshot.engines.some((e) => e.spec.name === name))
      name = base + '-' + n++;
    return name;
  }
</script>

<div class="engine-manager">
  <div class="page-heading">
    <h1>Engines</h1>
    <Button onclick={detect} disabled={disabled || scanning}
      >{scanning ? 'Scanning…' : 'Refresh'}</Button
    >
  </div>
  {#if error}<p role="alert" class="error">{error}</p>{/if}
  {#each inventory?.warnings ?? [] as warning}<p role="status">
      {warning}
    </p>{/each}
  <section class="panel" aria-label="Detected engines">
    {#each snapshot.engines as item (item.spec.name + ':' + item.spec.path)}
      <EngineSelection
        name={item.spec.name}
        engine={item}
        candidates={candidatesFor(item.spec.name, item.spec.path)}
        configured={inventory?.configured.find(
          (c) => c.name === item.spec.name
        )}
        active={snapshot.jobs.some(
          (j) =>
            j.engine === item.spec.name &&
            !['completed', 'failed', 'cancelled'].includes(j.state)
        )}
        {submit}
        disabled={disabled || scanning}
      />
    {/each}
    {#each inventory?.groups ?? [] as group}
      {#if !group.id.startsWith('custom:') && !snapshot.engines.some((e) => groupFor(e.spec.name, e.spec.path) === group.id)}
        <EngineSelection
          name={nextName(group.id)}
          title={group.title}
          candidates={group.candidates}
          {submit}
          disabled={disabled || scanning}
        />
      {/if}
    {/each}
    {#if !snapshot.engines.length && inventory && !inventory.groups.length}<p>
        No engines detected.
      </p>{/if}
  </section>
</div>
