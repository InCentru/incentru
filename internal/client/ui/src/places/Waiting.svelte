<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { decide, type Approval } from "../lib/approvals";
  import { inClient, narrow } from "../lib/clients";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, client, keep, learnRights, overview, refreshOverview, shownSystems, toast } from "../lib/store.svelte";
  import { manages, onServer, viewing } from "../lib/target.svelte";
  import type { Fix, Health, HealthItem, Overview } from "../lib/types";
  import ApprovalCard from "../parts/ApprovalCard.svelte";
  import Button from "../parts/Button.svelte";
  import Card from "../parts/Card.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import { leavingFor } from "./access";
  import { needs } from "./waiting";

  /**
   * Everything that waits for the person: the changes an AI tool or a routine asks for, those on
   * paired servers, what routines found, and the problems that can be fixed here. The menu and the
   * tray count the same things.
   */
  type Part = "approvals" | "findings" | "health";
  const EXPANDED = 10;
  let errors = $state<Partial<Record<Part, string>>>({});
  let loaded = $state(false);
  async function load(part: Part, path: string) {
    try {
      await ask(part, path);
      delete errors[part];
    } catch (e) {
      errors[part] = (e as Error).message;
    }
  }
  const loadChanges = () => load("approvals", "/api/approvals?names=1");
  async function loadAll() {
    void loadServers();
    const first = Promise.all([loadChanges(), load("findings", "/api/routine-findings"), ask("connections", "/api/connections").catch(() => {})]);
    await learnRights().catch(() => {});
    // Testing the systems can take seconds: the last answer stays on the screen until then.
    await Promise.all([first, manages() ? load("health", "/api/health") : undefined]);
    loaded = true;
    refreshOverview().catch(() => {});
  }
  $effect(() => {
    void app.routeId;
    untrack(loadAll);
  });
  onMount(() => {
    const back = () => {
      if (document.visibilityState === "visible") void loadAll();
    };
    document.addEventListener("visibilitychange", back);
    return () => document.removeEventListener("visibilitychange", back);
  });
  // The menu asks every few seconds how much waits: with another number, the lists are asked for at once.
  let known: { changes: number; others?: number } | undefined;
  $effect(() => {
    const o = overview();
    if (!o) return;
    const now = { changes: o.approvals_pending, others: o.waiting === undefined ? undefined : o.waiting - o.approvals_pending };
    const was = known;
    known = now;
    if (!was || (was.changes === now.changes && was.others === now.others)) return;
    untrack(() => {
      void loadChanges();
      void load("findings", "/api/routine-findings");
      void loadServers();
      // A change alone is no reason to look at the systems again.
      if (was.others !== now.others && manages()) void load("health", "/api/health");
    });
  });

  // The changes that wait on the servers this app is paired with, each decided on its own server.
  let servers = $state.raw<{ id: string; name: string; n: number }[]>([]);
  async function loadServers() {
    if (onServer()) return;
    const all = await Promise.all(viewing.servers.map(async (s) => {
      const o = await get<Overview>(`/api/servers/${encodeURIComponent(s.id)}/api/overview`).catch(() => undefined);
      return { id: s.id, name: s.name, n: o?.approvals_pending || 0 };
    }));
    servers = all.filter((s) => s.n);
  }
  $effect(() => {
    void viewing.servers.length;
    untrack(loadServers);
  });

  const a = $derived(narrow(answers(), shownSystems()));
  const changes = $derived(((answers().approvals?.changes || []) as Approval[]).filter((c) => c.state === "pending" && inClient(shownSystems(), [c.connection])));
  const rest = $derived(needs(a));

  // busy is the button that works now, so it can't be pressed twice.
  let busy = $state("");
  let failed = $state<Record<string, string>>({});
  async function work(key: string, what: string, f: () => Promise<void>) {
    busy = what;
    delete failed[key];
    try {
      await f();
      refreshOverview().catch(() => {});
    } catch (e) {
      failed[key] = (e as Error).message;
    }
    busy = "";
  }
  const repair = (key: string, item: HealthItem, fix: Fix) => work(key, key + fix.action, async () => {
    const health = await post<Health>("/api/health/fix", { action: fix.action, subject: item.subject || "" });
    keep({ health });
    if (health.message) toast(health.message);
  });
  const gotIt = (key: string, run: string) => work(key, key, async () => {
    await post(`/api/routine-runs/${encodeURIComponent(run)}/seen`);
    keep({ findings: (answers().findings || []).filter((r) => r.id !== run) });
  });
  const approveAll = () => work("all", "all", async () => {
    await decide(changes.map((c) => c.id), "approve");
    await loadChanges();
  });
  async function decided() {
    await loadChanges();
    refreshOverview().catch(() => {});
  }

  /** takeAway opens "Someone is leaving" for the one person who left, or the list of them. */
  async function takeAway(e: MouseEvent) {
    e.preventDefault();
    const href = await ask("tasks", "/api/tasks").then(leavingFor).catch(() => "");
    location.hash = href || to("people", "left");
  }
</script>

{#snippet fixButton(key: string, item: HealthItem, fix: Fix, first: boolean)}
  {#if fix.link}
    <Button kind={first ? "primary" : "secondary"} href={fix.link}>{fix.label}</Button>
  {:else}
    <Button kind={first ? "primary" : "secondary"} disabled={!!busy} onclick={() => repair(key, item, fix)}>
      {busy === key + fix.action ? t("Working…") : fix.label}
    </Button>
  {/if}
{/snippet}

<PageHeader back={null} title={t("Waiting for you")}><ClientPick /></PageHeader>

{#each new Set(Object.values(errors)) as text (text)}<ErrorBox {text} />{/each}

{#if changes.length}
  <section class="changes" aria-label={t("Changes that wait for your OK")}>
    {#if changes.length > 1}
      <div class="batch">
        <span>{tn(changes.length, "{n} change waits for you.", "{n} changes wait for you.")}</span>
        <Button disabled={!!busy} onclick={approveAll}>{tn(changes.length, "Approve {n}", "Approve all {n}")}</Button>
      </div>
      {#if failed.all}<ErrorBox text={failed.all} />{/if}
    {/if}
    {#each changes as c, i (c.id)}<ApprovalCard change={c} compact={i >= EXPANDED} ondone={decided} />{/each}
  </section>
{/if}

{#if servers.length}
  <ul class="lines one" aria-label={t("On your servers")}>
    {#each servers as s (s.id)}
      <li><a class="whole" href={`#on/${s.id}/approvals`}><Dot state="warn" /><span class="name">{s.name}</span><span class="quiet">{tn(s.n, "{n} change waits for your OK", "{n} changes wait for your OK")}</span></a></li>
    {/each}
  </ul>
{/if}

{#if rest.length}
  <section aria-label={t("Found and to fix")}>
    {#each rest as need (need.key)}
      <Card title={need.title}>
        {#snippet dot()}<Dot state={need.dot} />{/snippet}
        {#if need.lines.length}
          <ul class="what">{#each need.lines as line, i (i)}<li>{line}</li>{/each}</ul>
        {/if}
        {#if failed[need.key]}<ErrorBox text={failed[need.key]} />{/if}
        {#snippet buttons()}
          {#if need.button}<Button kind="primary" href={need.button.href} onclick={need.left ? takeAway : undefined}>{need.button.label}</Button>{/if}
          {#if need.item?.fix}{@render fixButton(need.key, need.item, need.item.fix, true)}{/if}
          {#if need.item?.more}{@render fixButton(need.key, need.item, need.item.more, false)}{/if}
          {#if need.seen}
            {@const run = need.seen}
            <Button disabled={!!busy} onclick={() => gotIt(need.key, run)}>{busy === need.key ? t("Working…") : t("Got it")}</Button>
          {/if}
        {/snippet}
      </Card>
    {/each}
  </section>
{/if}

{#if loaded && !changes.length && !servers.length && !rest.length && !Object.keys(errors).length}
  {#if client()}<p class="quiet">{t("Nothing waits for you in the systems shown. The menu counts every client.")}</p>
  {:else}<p class="quiet">{t("Nothing waits for you. When an AI tool or a routine asks to change something, or something needs you, it shows here.")}</p>{/if}
{/if}

<style>
  .changes{display:flex;flex-direction:column;gap:14px}
  .batch{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px 14px;color:var(--t2)}
  .what{padding-left:14px;list-style:disc}
</style>
