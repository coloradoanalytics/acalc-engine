<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { Button } from '@acalc/ui';
  import ToggleSwitch from './ToggleSwitch.svelte';
  import type { EngineInventory, Snapshot, Submit } from './types';
  let { snapshot, token, submit, disabled }: { snapshot: Snapshot; token: string; submit: Submit; disabled: boolean } = $props();
  let inventory = $state<EngineInventory | null>(null);
  let scanning = $state(false);
  let error = $state('');
  let controller: AbortController | undefined;
  onMount(() => { void detect(); });
  onDestroy(() => controller?.abort());
  async function detect() {
    scanning = true;
    error = '';
    controller = new AbortController();
    try {
      const response = await fetch('/ui/actions/engines/detect', {
        method: 'POST', body: new URLSearchParams({ token }), signal: controller.signal
      });
      const result = await response.json();
      if (!response.ok) throw new Error(result.notice ?? 'Detection failed.');
      inventory = result;
    } catch (e) {
      if (!controller.signal.aborted) error = e instanceof Error ? e.message : String(e);
    } finally { scanning = false; }
  }
  function selected(group: string, path: string) {
    const direct = snapshot.engines.find((e) => e.spec.path === path);
    if (direct) return direct;
    const entry = inventory?.configured.find((c) => c.group === group && c.resolved_path === path);
    return snapshot.engines.find((e) => e.spec.name === entry?.name && e.spec.path === entry?.path);
  }
  function nameFor(group: string, path: string) {
    const match = selected(group, path);
    if (match) return match.spec.name;
    const current = snapshot.engines.find((e) => inventory?.groups.find((g) => g.id === group)?.candidates.some((c) => c.path === e.spec.path));
    if (current) return current.spec.name;
    const existing = inventory?.configured.find((c) => c.group === group);
    if (existing) return existing.name;
    const base = group.replace(/^engine-/, '');
    let name = base, n = 2;
    while (snapshot.engines.some((e) => e.spec.name === name)) name = base + '-' + n++;
    return name;
  }
  function active(name: string) {
    return snapshot.jobs.some((j) => j.engine === name && !['completed', 'failed', 'cancelled'].includes(j.state));
  }
</script>

<div class="engine-manager">
  <div class="page-heading"><h1>Engines</h1><Button onclick={detect} disabled={disabled || scanning}>{scanning ? 'Scanning…' : 'Refresh'}</Button></div>
  {#if error}<p role="alert" class="error">{error}</p>{/if}
  {#each inventory?.warnings ?? [] as warning}<p role="status">{warning}</p>{/each}
  <section class="panel" aria-label="Installed engine versions">
    {#each inventory?.groups ?? [] as group (group.id)}
      <h2 class="engine-group-title">{group.title}</h2>
      {#each group.candidates as candidate (candidate.path)}
        {@const engine = selected(group.id, candidate.path)}
        {@const name = nameFor(group.id, candidate.path)}
        {@const enabled = Boolean(engine?.spec.enabled)}
        <article class="engine-control" aria-label={`${group.title} ${candidate.version ?? candidate.filename_version}`}>
          <div class="engine-line">
            <form action={enabled ? `/engines/${name}/disable` : '/engines/select'} onsubmit={submit}
              data-confirm={enabled && active(name) ? 'Disable this engine and interrupt its running calculations?' : !enabled && active(name) ? 'Switch version and interrupt this engine’s running calculations?' : undefined}>
              {#if !enabled}<input type="hidden" name="name" value={name} /><input type="hidden" name="path" value={candidate.path} /><input type="hidden" name="enabled" value="on" />{/if}
              <ToggleSwitch checked={enabled} label={`Enable ${group.title} ${candidate.version ?? candidate.filename_version}`} disabled={disabled || scanning || (!enabled && candidate.state !== 'ready')} onclick={(event) => event.currentTarget.form?.requestSubmit()} />
            </form>
            <span class="engine-name">{candidate.title || group.title}</span>
            <span class="engine-version">{candidate.version ?? candidate.filename_version ?? 'Version unknown'}</span>
            {#if candidate.state !== 'ready'}<span class="error">{candidate.message || 'Unavailable'}</span>{/if}
          </div>
        </article>
      {/each}
    {/each}
    {#if inventory && !inventory.groups.length}<p>No engines detected.</p>{/if}
  </section>
</div>

<style>
  .engine-group-title {
    border-top: 1px solid var(--border);
    padding-top: 16px;
    margin: 20px 0 4px;
    font-size: 1rem;
  }
  .engine-group-title:first-child { margin-top: 0; }
  .engine-line { flex-wrap: wrap; }
  .engine-version { font-variant-numeric: tabular-nums; }
</style>
