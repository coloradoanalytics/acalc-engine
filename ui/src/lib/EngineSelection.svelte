<script lang="ts">
  import { untrack } from 'svelte';
  import ToggleSwitch from './ToggleSwitch.svelte';
  import EngineToggle from './EngineToggle.svelte';
  import type {
    Engine,
    EngineCandidate,
    ConfiguredEngine,
    Submit
  } from './types';
  let {
    name,
    title,
    engine,
    candidates,
    configured,
    active = false,
    submit,
    disabled
  }: {
    name: string;
    title?: string;
    engine?: Engine;
    candidates: EngineCandidate[];
    configured?: ConfiguredEngine;
    active?: boolean;
    submit: Submit;
    disabled: boolean;
  } = $props();
  let savedPath = $derived(
    configured?.path === engine?.spec.path
      ? configured?.resolved_path || engine?.spec.path
      : engine?.spec.path
  );
  // A scan retains the then-configured missing path. Once replaced, it is no
  // longer an installed alternative and must not keep a ghost version control.
  let choices = $derived(
    candidates.filter(
      (c) =>
        c.state === 'ready' ||
        c.path === savedPath ||
        !configured ||
        configured.path === engine?.spec.path ||
        c.path !== configured.resolved_path
    )
  );
  let selected = $state(
    untrack(() => savedPath ?? (choices.length === 1 ? choices[0].path : ''))
  );
  $effect(() => {
    if (!engine && choices.length === 1) selected = choices[0].path;
  });
  let current = $derived(
    choices.find((c) => c.path === (savedPath ?? selected))
  );
  let missing = $derived(
    Boolean(
      engine && choices.length && !choices.some((c) => c.path === savedPath)
    )
  );
  let multiple = $derived(choices.length + (missing ? 1 : 0) > 1);
  let displayName = $derived(
    String(
      engine?.status.Hello?.title ??
        current?.title ??
        title ??
        engine?.spec.name ??
        name
    )
  );
  let message = $derived(
    configured?.path === engine?.spec.path && !configured?.available
      ? configured?.message
      : current?.message
  );
  function version(c: EngineCandidate) {
    const label = c.version ?? 'Unknown version';
    const duplicate =
      c.version &&
      choices.filter((other) => other.version === c.version).length > 1;
    return `${label}${duplicate ? ' · ' + c.path.split(/[/\\]/).pop() : ''}${c.state === 'ready' ? '' : ' · unavailable'}`;
  }
  async function selectVersion(event: SubmitEvent) {
    await submit(event);
    // Confirmed snapshot state wins after success, failure or a cancelled prompt.
    selected = savedPath ?? (choices.length === 1 ? choices[0].path : '');
  }
</script>

<article class="engine-control" aria-label={name}>
  <div class="engine-line">
    {#if engine}
      <EngineToggle
        {name}
        enabled={engine.spec.enabled}
        {active}
        {submit}
        disabled={disabled || (!engine.spec.enabled && Boolean(message))}
      />
    {:else}
      <form action="/engines/select" onsubmit={submit}>
        <input type="hidden" name="name" value={name} />
        <input type="hidden" name="path" value={selected} />
        <input type="hidden" name="enabled" value="on" />
        <ToggleSwitch
          checked={false}
          label={`Enable engine ${name}`}
          disabled={disabled || !selected || current?.state !== 'ready'}
          onclick={(event) => event.currentTarget.form?.requestSubmit()}
        />
      </form>
    {/if}
    <span class="engine-name">{displayName}</span>
    {#if multiple}
      <form
        action="/engines/select"
        onsubmit={selectVersion}
        data-confirm={active
          ? 'Switch version and interrupt this engine’s running calculations?'
          : undefined}
      >
        <input type="hidden" name="name" value={name} />
        <select
          name="path"
          aria-label={`Version for ${name}`}
          bind:value={selected}
          {disabled}
          onchange={(event) => event.currentTarget.form?.requestSubmit()}
        >
          {#if !selected}<option value="" disabled>Choose version</option>{/if}
          {#if missing}<option value={savedPath}
              >{String(engine?.status.Hello?.version ?? 'Saved version')} · unavailable</option
            >{/if}
          {#each choices as candidate}<option
              value={candidate.path}
              disabled={candidate.state !== 'ready' &&
                candidate.path !== savedPath}>{version(candidate)}</option
            >{/each}
        </select>
      </form>
    {:else}<span class="engine-version"
        >{String(
          engine?.status.Hello?.version ?? current?.version ?? 'Unknown version'
        )}</span
      >{/if}
  </div>
  {#if message}<p role="status" class="error">
      {message}
    </p>{:else if engine?.status.State === 'failed' && engine.status.Message}<p
      role="status"
      class="error"
    >
      {engine.status.Message}
    </p>{/if}
</article>
