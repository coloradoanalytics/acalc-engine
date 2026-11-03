<script lang="ts">
  import { onMount } from 'svelte';
  import { page } from '$app/state';
  import { goto } from '$app/navigation';
  import { Button, Input } from '@acalc/ui';
  import Panel from '../../lib/Panel.svelte';
  import Status from '../../lib/Status.svelte';
  import EngineManager from '../../lib/EngineManager.svelte';
  import JobCard from '../../lib/JobCard.svelte';
  import type { Snapshot } from '../../lib/types';

  let snapshot = $state<Snapshot | null>(null);
  let token = $state('');
  let loginToken = '';
  let password = $state('');
  let authenticated = $state(false);
  let booting = $state(true);
  let connected = $state(false);
  let pending = $state(false);
  let error = $state('');
  let disposed = false;
  let events: EventSource | undefined;
  let path = $derived(page.url.pathname);
  let section = $derived('/' + (path.split('/')[1] ?? ''));
  let id = $derived(decodeURIComponent(path.split('/')[2] ?? ''));
  let job = $derived(snapshot?.jobs.find((j) => j.id === id));
  let disabled = $derived(pending || !connected);
  let foundEngines = $derived(snapshot?.engines.filter((e) => e.found) ?? []);
  let running = $derived(snapshot?.jobs.filter((j) => !['completed', 'failed', 'cancelled'].includes(j.state)) ?? []);
  let apiURL = $derived(`http://${snapshot?.connection.api_host === '::1' ? '[::1]' : '127.0.0.1'}:${snapshot?.connection.api_port ?? 8343}`);
  const navigation = [['/', 'Overview'], ['/engines', 'Engines'], ['/requests', 'Calculations']];
  // Engines start on demand, so a file that cannot load would otherwise look idle.
  $effect(() => {
    if (authenticated && token && section === '/')
      void fetch('/ui/actions/engines/check', { method: 'POST', body: new URLSearchParams({ token }) }).catch(() => {});
  });
  function receive(next: Snapshot) {
    snapshot = next;
  }
  function stream() {
    events?.close();
    if (disposed) return;
    events = new EventSource('/ui/events');
    events.addEventListener('state', (event) => {
      receive(JSON.parse((event as MessageEvent).data));
      connected = true;
    });
    events.onerror = () => { connected = false; };
  }
  async function bootstrap() {
    try {
      const r = await fetch('/ui/session');
      if (!r.ok) throw new Error('Cannot connect to the local service.');
      const s = await r.json();
      authenticated = s.authenticated;
      token = s.token ?? '';
      loginToken = s.login_token ?? '';
      if (authenticated) stream();
    } catch (e) { error = String(e); }
    finally { booting = false; }
  }
  onMount(() => {
    void bootstrap();
    return () => { disposed = true; events?.close(); };
  });
  async function login(event: SubmitEvent) {
    event.preventDefault();
    pending = true; error = '';
    try {
      const r = await fetch('/ui/login', { method: 'POST', body: new URLSearchParams({ token: loginToken, password }) });
      if (!r.ok) throw new Error(await r.text());
      token = (await r.json()).token;
      authenticated = true; password = ''; stream();
    } catch (e) { error = e instanceof Error ? e.message : String(e); }
    finally { pending = false; }
  }
  async function submit(event: SubmitEvent) {
    event.preventDefault();
    const form = event.currentTarget as HTMLFormElement;
    if (form.dataset.confirm && !window.confirm(form.dataset.confirm)) return;
    pending = true; error = '';
    try {
      const body = new URLSearchParams();
      for (const [k, v] of new FormData(form)) body.set(k, String(v));
      body.set('token', token);
      const r = await fetch('/ui/actions' + form.getAttribute('action'), { method: 'POST', headers: { Accept: 'application/json' }, body });
      const result = await r.json();
      if (!r.ok) throw new Error(result.notice ?? 'Could not save changes.');
      const response = await fetch('/ui/state');
      if (response.ok) receive(await response.json());
      const toggled = /^\/engines\/[^/]+\/(enable|disable)$/.test(form.getAttribute('action') ?? '');
      if (!toggled && result.redirect && result.redirect !== path) await goto(result.redirect);
    } catch (e) { error = e instanceof Error ? e.message : String(e); }
    finally { pending = false; }
  }
</script>

<svelte:head><title>Acalc Engine Community</title></svelte:head>
<header><div class="topbar"><div class="brand"><img src="/favicon.svg" alt="" />Acalc Engine <small>Community</small></div></div></header>
{#if !authenticated}
  <main class="login">
    {#if booting}<p>Connecting…</p>{:else}
      <h1>Sign in</h1>
      {#if error}<p role="alert" class="error">{error}</p>{/if}
      <form onsubmit={login}><label>Password<Input type="password" bind:value={password} required /></label><Button type="submit" disabled={pending}>Sign in</Button></form>
    {/if}
  </main>
{:else}
<div class="workspace">
  <nav class="sidebar" aria-label="Main navigation">
    {#each navigation as [href, label]}<a class:active={section === href} {href}>{label}</a>{/each}
  </nav>
  <main class="stack">
    {#if error}<div class="banner error" role="alert">{error}</div>{/if}
    {#if snapshot && !connected}<p role="status">Connection lost. Reconnecting…</p>{/if}
    {#if !snapshot}<p>Connecting to the local service…</p>
    {:else if section === '/'}
      <h1>Overview</h1>
      <Panel title="Engines">
        {#if foundEngines.length}<table><thead><tr><th>Engine</th><th>Version</th><th>Status</th></tr></thead><tbody>
          {#each foundEngines as item}<tr><td>{String(item.status.Hello?.title ?? item.spec.name)}{#if item.status.State === 'failed' && item.status.Message}<p class="error">{item.status.Message}</p>{/if}</td><td>{String(item.status.Hello?.version ?? '—')}</td><td><Status state={item.status.State} /></td></tr>{/each}
        </tbody></table>{:else}<p>No engines detected.</p>{/if}
      </Panel>
      <Panel title="Connection Settings"><div class="endpoint"><code>{apiURL}</code></div></Panel>
      {#if running.length}<Panel title="Active calculations">{#each running as item}<JobCard job={item} {submit} {disabled} />{/each}</Panel>{/if}
    {:else if section === '/engines'}
      <EngineManager {snapshot} {token} {submit} {disabled} />
    {:else if section === '/requests' && id}
      <h1>Calculation details</h1>
      {#if job}<JobCard {job} {submit} {disabled} detail />{:else}<p>Calculation unavailable.</p>{/if}
    {:else if section === '/requests'}
      <h1>Calculations</h1><Panel>{#each snapshot.jobs as item}<JobCard job={item} {submit} {disabled} />{:else}<p>No calculations yet.</p>{/each}</Panel>
    {:else}<h1>Page not found</h1>{/if}
  </main>
</div>
{/if}
