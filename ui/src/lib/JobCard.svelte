<script lang="ts">
  import { Button } from '@acalc/ui';
  import Status from './Status.svelte';
  import Action from './Action.svelte';
  import type { Job, Submit } from './types';
  let {
    job,
    submit,
    disabled,
    detail = false
  }: {
    job: Job;
    submit: Submit;
    disabled: boolean;
    detail?: boolean;
  } = $props();
  let percent = $derived(
    typeof job.progress?.percent === 'number'
      ? Math.min(100, Math.max(0, job.progress.percent))
      : undefined
  );
</script>

<article class="job">
  <div class="row">
    <div>
      {#if detail}<strong>{job.engine}</strong>{:else}<a
          class="job-title"
          href={`/requests/${job.id}`}>{job.engine}</a
        >{/if}
    </div>
    <Status state={job.state} />
  </div>
  {#if !['completed', 'failed', 'cancelled'].includes(job.state)}<div
      class="row"
    >
      <span>{job.progress?.phase ?? ''}</span><strong
        >{percent === undefined
          ? 'In progress'
          : `${percent.toFixed(0)}%`}</strong
      >
    </div>
    <progress
      max="100"
      value={percent}
      aria-label={`${job.engine} calculation progress`}
    ></progress>
  {/if}
  {#if job.error}<p class="error">{job.error.message}</p>{/if}
  <div class="row">
    <small>Started {new Date(job.created_at).toLocaleTimeString()}</small>
    <div class="actions">
      {#if !detail}<Button href={`/requests/${job.id}`} variant="ghost"
          >Details</Button
        >{/if}
      {#if !['completed', 'failed', 'cancelled'].includes(job.state)}<Action
          action={`/requests/${job.id}/cancel`}
          label="Cancel"
          {submit}
          {disabled}
        />{/if}
    </div>
  </div>
  {#if detail}<details>
      <summary>Details</summary>
      <dl>
        <dt>ID</dt>
        <dd class="mono">{job.id}</dd>
        <dt>Created</dt>
        <dd>{new Date(job.created_at).toLocaleString()}</dd>
      </dl>
    </details>{/if}
</article>
