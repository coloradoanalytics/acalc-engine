<script lang="ts">
  import type { MouseEventHandler } from 'svelte/elements';
  let {
    checked,
    label,
    disabled = false,
    onclick
  }: {
    checked: boolean;
    label: string;
    disabled?: boolean;
    onclick?: MouseEventHandler<HTMLButtonElement>;
  } = $props();
</script>

<button
  type="button"
  role="switch"
  aria-checked={checked}
  aria-label={label}
  class="toggle-switch"
  {disabled}
  {onclick}
>
  <span aria-hidden="true"></span>
</button>

<style>
  .toggle-switch {
    width: 36px;
    height: 20px;
    flex-shrink: 0;
    padding: 2px;
    border: 0;
    border-radius: 999px;
    background: var(--muted-foreground);
    cursor: pointer;
    transition: background 120ms;
  }
  .toggle-switch[aria-checked='true'] {
    background: var(--primary);
  }
  .toggle-switch span {
    display: block;
    width: 16px;
    height: 16px;
    border-radius: 50%;
    background: var(--primary-foreground);
    transition: transform 120ms;
  }
  .toggle-switch[aria-checked='true'] span {
    transform: translateX(16px);
  }
  .toggle-switch:focus-visible {
    outline: 2px solid var(--ring);
    outline-offset: 3px;
  }
  .toggle-switch:disabled {
    opacity: 0.5;
    cursor: default;
  }
  @media (prefers-reduced-motion: reduce) {
    .toggle-switch,
    .toggle-switch span {
      transition: none;
    }
  }
</style>
