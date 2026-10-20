<script lang="ts">
  import { Button } from '@acalc/ui';
  import type { Submit } from './types';
  let {
    action,
    label,
    submit,
    disabled = false,
    destructive = false,
    confirm
  }: {
    action: string;
    label: string;
    submit: Submit;
    disabled?: boolean;
    destructive?: boolean;
    confirm?: string;
  } = $props();
</script>

<form {action} onsubmit={submit} data-confirm={confirm}>
  <Button
    type="submit"
    variant={destructive ? 'destructive' : 'outline'}
    {disabled}>{label}</Button
  >
</form>
