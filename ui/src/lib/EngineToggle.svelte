<script lang="ts">
  import ToggleSwitch from './ToggleSwitch.svelte';
  import type { Submit } from './types';
  let {
    name,
    enabled,
    active = false,
    submit,
    disabled
  }: {
    name: string;
    enabled: boolean;
    active?: boolean;
    submit: Submit;
    disabled: boolean;
  } = $props();
</script>

<form
  action={`/engines/${name}/${enabled ? 'disable' : 'enable'}`}
  onsubmit={submit}
  data-confirm={active && enabled
    ? 'Disable this engine and interrupt its running calculations?'
    : undefined}
>
  <ToggleSwitch
    checked={enabled}
    label={`Enable engine ${name}`}
    {disabled}
    onclick={(event) => event.currentTarget.form?.requestSubmit()}
  />
</form>
