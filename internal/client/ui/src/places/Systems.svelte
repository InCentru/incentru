<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { get, post, put } from "../lib/api";
  import { manages } from "../lib/target.svelte";
  import type { Answers } from "../lib/cache";
  import { inClient } from "../lib/clients";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { canSignIn, openWindow, signIn, Stopped } from "../lib/signin";
  import { answers, app, ask, client, keep, learnRights, redraw, refreshOverview, shownSystems, toast } from "../lib/store.svelte";
  import type { Connector, Health, HealthItem } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import Card from "../parts/Card.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import SignInWait from "../parts/SignInWait.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";
  import { cards, FEW, folds, type SystemCard } from "./systems";

  interface Demo {
    running: boolean;
    connections: boolean;
    problem?: string;
    notice?: string;
  }

  const oneButton = (c?: Connector) => !!c?.sign_in && canSignIn(c);
  const list = $derived(cards(answers(), oneButton).filter((s) => inClient(shownSystems(), [s.name])));
  // Many systems, or systems by client: what needs the person first, the rest folded.
  const clients = $derived(answers().clients || []);
  const many = $derived(list.length > FEW || clients.length > 0);
  const under = $derived(new Map((answers().connections || []).map((c) => [c.name, c.client])));
  let query = $state("");
  const needy = $derived(list.filter((s) => s.dot === "bad"));
  const parts = $derived(folds(list, clients, (name) => under.get(name), query));
  let errors = $state<Partial<Record<keyof Answers, string>>>({});
  let demo = $state<Demo | null>(null);

  async function load(part: keyof Answers, path: string) {
    try {
      await ask(part, path);
      delete errors[part];
    } catch (e) {
      errors[part] = (e as Error).message;
    }
  }
  function loadAll() {
    load("connections", "/api/connections");
    load("index", "/api/index");
    load("connectors", "/api/connectors");
    learnRights().catch(() => {}).then(() => {
      if (!manages()) return;
      load("health", "/api/health");
      get<Demo>("/api/demo").then((d) => (demo = d), () => (demo = null));
    });
  }
  $effect(() => {
    void app.routeId;
    untrack(loadAll);
  });

  // busy is the button that works now, so it can't be pressed twice.
  let busy = $state("");
  let failed = $state<Record<string, string>>({});
  let why = $state<Record<string, boolean>>({});

  async function run(key: string, work: () => Promise<void>) {
    busy = key;
    delete failed[key];
    try {
      await work();
    } catch (e) {
      if (!(e instanceof Stopped)) failed[key] = (e as Error).message;
    }
    busy = "";
  }

  // repair runs a fix that is a button, such as trying a system again.
  const repair = (s: SystemCard, item: HealthItem, action: string) => run(s.name, async () => {
    const health = await post<Health>("/api/health/fix", { action, subject: item.subject || "" });
    keep({ health });
    if (health.message) toast(health.message);
  });

  // signInAgain signs in to the system, saves the new sign-in and checks it, all from one button.
  let waiting = $state.raw<{ system: Connector; stop: AbortController } | null>(null);
  function signInAgain(s: SystemCard) {
    const win = openWindow();
    run(s.name, async () => {
      const stop = new AbortController();
      const system = (answers().connectors || []).find((c) => c.key === s.connector);
      if (system) waiting = { system, stop };
      const handle = await signIn(s.connector, s.name, {}, win, { signal: stop.signal }).finally(() => (waiting = null));
      await put(`/api/connections/${encodeURIComponent(s.name)}`, { set: {}, secrets: {}, unset: [], sign_in: handle });
      await post(`/api/connections/${encodeURIComponent(s.name)}/test`, {});
      toast(t("Signed in to {name} again.", { name: s.name }));
      await load("health", "/api/health");
    });
  }

  const company = (start: boolean) => run("company", async () => {
    demo = await post<Demo>(start ? "/api/demo/start" : "/api/demo/stop");
    await refreshOverview();
    redraw();
  });
</script>

{#snippet card(s: SystemCard)}
  <Card title={s.name}>
    {#snippet dot()}<Mark url={s.logo} label={s.connector} size={48} />{/snippet}
    {#if s.host}<p class="host">{s.host}</p>{/if}
    <p class="state"><Dot state={s.dot} />{s.state}</p>
    {#if s.line}<p class="line">{s.line}</p>{/if}
    {#if why[s.name] && s.item}
      <p class="why">{t("incentru checks each system every few minutes. The last check of {name} got this answer, so incentru stopped using it until it works again.", { name: s.name })}</p>
      {#if s.more?.link}<p class="why"><a href={s.more.link}>{s.more.label}</a></p>{/if}
    {/if}
    {#if failed[s.name]}<ErrorBox text={failed[s.name]} />{/if}
    {#if waiting && busy === s.name}<SignInWait system={waiting.system} onstop={() => waiting?.stop.abort()} />{/if}
    {#snippet buttons()}
      {#if !manages()}<!-- Whoever looks after incentru mends it. -->
      {:else if s.fix?.signIn}
        <Button kind="primary" disabled={!!busy} onclick={() => signInAgain(s)}>{busy === s.name ? t("Waiting for the sign-in…") : s.fix.label}</Button>
      {:else if s.fix?.action && s.item}
        {@const item = s.item}
        {@const action = s.fix.action}
        <Button kind="primary" disabled={!!busy} onclick={() => repair(s, item, action)}>{busy === s.name ? t("Working…") : s.fix.label}</Button>
      {:else if s.fix?.href}
        <Button kind="primary" href={s.fix.href}>{s.fix.label}</Button>
      {/if}
      {#if s.fix && manages()}
        <Button kind="quiet" onclick={() => (why[s.name] = !why[s.name])}>{t("Why did this happen?")}</Button>
      {/if}
      <Button href={to("connections", s.name)}>{t("Open")}</Button>
    {/snippet}
  </Card>
{/snippet}

<PageHeader title={t("Systems")} line={t("What incentru looks after. Sign-ins stay encrypted on this computer.")}>
  <ClientPick />
  {#if manages() && (list.length || clients.length)}<Button href="#clients">{t("Clients")}</Button>{/if}
  {#if manages() && (list.length || clients.length)}<Button kind="primary" size="large" href="#connect">{t("Add a system")}</Button>{/if}
</PageHeader>

{#each new Set([errors.connections, errors.health, errors.index].filter((e) => e !== undefined)) as text (text)}
  <ErrorBox {text} />
{/each}

{#if answers().connections?.length === 0 && !manages()}
  <Empty icon="plug" title={t("No system yet")}><p>{t("The people who look after incentru have not given you a system yet.")}</p></Empty>
{:else if answers().connections?.length === 0}
  <Empty icon="plug" title={t("No system yet")}>
    <p>{t("Add the first system incentru should look after: a website, a shop, a helpdesk, mail and more.")}</p>
    {#snippet buttons()}<Button kind="primary" size="large" href="#connect">{t("Add a system")}</Button>{/snippet}
  </Empty>
{:else if many || client()}
  {#if list.length > FEW}
    <input class="search" type="search" bind:value={query} placeholder={t("Search your systems")} aria-label={t("Search your systems")} autocomplete="off" spellcheck="false" />
  {/if}
  {#if needy.length && !query.trim()}
    <Section id="needs" title={t("Needs you")}>
      <div class="list">
        {#each needy as s (s.name)}{@render card(s)}{/each}
      </div>
    </Section>
  {/if}
  {#each parts as f (f.key)}
    <details class="fold" open={!!query.trim() || parts.length === 1}>
      <summary><span class="what">{f.title}</span> <span class="count">{f.words}</span></summary>
      <ul>
        {#each f.rows as s (s.name)}
          <li><a href={to("connections", s.name)}>
            <Mark url={s.logo} label={s.connector} />
            <span class="name">{s.name}{#if s.host && s.host !== s.name}<span class="host">{s.host}</span>{/if}</span>
            <span class="how"><Dot state={s.dot} />{s.state}</span>
          </a></li>
        {/each}
      </ul>
      {#if f.key}<p class="edit"><a href={to("client", f.key)}>{t("Open {name}", { name: f.title })}</a></p>{/if}
    </details>
  {:else}
    {#if answers().connections}<p class="line">{query.trim() ? t("No system matches. Try another word.") : t("No system is under this client yet.")}</p>{/if}
  {/each}
{:else}
  <div class="list">
    {#each list as s (s.name)}
      {@render card(s)}
    {/each}
  </div>
{/if}

{#if demo}
  <section class="company" aria-labelledby="company">
    <div>
      <h2 id="company">{t("Try things on a made-up company")}</h2>
      <p>{t("Example Org: a staff directory, a helpdesk, laptops and licences, a chat, shared files, a website and an online shop, all invented, on this computer. Nothing real changes.")}</p>
      {#if demo.notice}<p>{t(demo.notice)}</p>{/if}
      {#if demo.problem}<ErrorBox text={demo.problem} />{/if}
      {#if failed.company}<ErrorBox text={failed.company} />{/if}
    </div>
    <Button disabled={!!busy} onclick={() => company(!demo?.running)}>
      {busy === "company" ? t("Working…") : demo.running ? t("Stop Example Org") : t("Start Example Org")}
    </Button>
  </section>
{/if}

<style>
  .list{display:flex;flex-direction:column;gap:12px}
  .state{display:flex;align-items:center;gap:8px;font-weight:500}
  .host,.line,.why{color:var(--text-2);font-size:15px}
  .why a{color:var(--text);text-underline-offset:3px}
  .search{height:56px;padding:0 20px;border:1px solid var(--border-strong);border-radius:14px;background:var(--surface-2);color:var(--text);font:inherit;font-size:17px}
  .fold{border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  summary{padding:18px 24px;cursor:pointer}
  .what{font-size:17px;font-weight:600}
  .count{margin-left:10px;font-size:15px;color:var(--text-2)}
  .fold li{border-top:1px solid var(--border)}
  .fold li a{display:flex;align-items:center;gap:14px;min-height:56px;padding:8px 24px;text-decoration:none}
  .fold li a:hover{background:var(--tile-over)}
  .name{flex:1 1 0;min-width:0;display:flex;flex-direction:column;font-weight:500;overflow-wrap:anywhere}
  .name .host{font-weight:400;font-size:14px}
  .how{display:flex;align-items:center;gap:8px;font-size:15px;color:var(--text-2);white-space:nowrap}
  .edit{padding:14px 24px;border-top:1px solid var(--border);font-size:15px}
  .edit a{color:var(--text-2);text-underline-offset:3px}
  @media (max-width:640px){summary,.fold li a,.edit{padding-left:16px;padding-right:16px}.how{font-size:14px}}
  .company{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:16px;padding:24px;border:1px dashed var(--border-strong);border-radius:16px}
  .company div{display:flex;flex-direction:column;gap:6px;flex:1 1 360px}
  .company h2{font-size:17px;font-weight:600}
  .company p{color:var(--text-2);font-size:15px}
</style>
