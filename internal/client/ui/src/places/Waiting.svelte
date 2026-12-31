<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { sentence, type Approval } from "../lib/approvals";
  import { inClient, narrow } from "../lib/clients";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, client, keep, learnRights, overview, refreshOverview, shownSystems, toast } from "../lib/store.svelte";
  import { approvalsOnly, manages, onServer, viewing } from "../lib/target.svelte";
  import type { Fix, Health, HealthItem, Overview } from "../lib/types";
  import Ask from "../parts/Ask.svelte";
  import AskGroup from "../parts/AskGroup.svelte";
  import Button from "../parts/Button.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import WaitList from "../parts/WaitList.svelte";
  import { leavingFor } from "./access";
  import { answer, changeKey, entries, has, next, NOTHING, stateOf, turn, type Entry } from "./entries";
  import { needs, type Need } from "./waiting";
  import Wait from "../parts/Wait.svelte";

  /**
   * Everything that waits for the person: the changes an AI tool or a routine asks for, those on
   * paired servers, what routines found, and the problems that can be fixed here. The menu and the
   * tray count the same things. One is open next to the list; on a narrow window it takes the
   * list's place. Nothing moves on by itself: what was answered stays, with its answer.
   */
  type Part = "approvals" | "findings" | "health";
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
    if (approvalsOnly()) {
      await loadChanges();
      loaded = true;
      return;
    }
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
      if (approvalsOnly()) return;
      void load("findings", "/api/routine-findings");
      void loadServers();
      // A change alone is no reason to look at the systems again.
      if (was.others !== now.others && manages()) void load("health", "/api/health");
    });
  });

  // The changes that wait on the servers this app is paired with, each decided on its own server.
  let servers = $state.raw<{ id: string; name: string; n: number }[]>([]);
  async function loadServers() {
    if (onServer() || approvalsOnly()) return;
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
  const rest = $derived(approvalsOnly() ? [] : needs(a));

  // What the page showed since it opened. Without an answer to draw from, such as after moving to
  // a server, it starts again.
  let page = $state.raw(NOTHING);
  $effect.pre(() => {
    const got = answers().approvals;
    const arg = app.route.arg || "";
    untrack(() => (page = got ? turn(page, (got.changes || []) as Approval[], arg) : NOTHING));
  });
  const list = $derived.by(() => {
    const systems = shownSystems();
    const mine = page.changes.filter((c) => c.id === app.route.arg || inClient(systems, [c.connection]));
    return entries({ ...page, changes: mine }, rest, servers);
  });

  // Which one is open: the change in the address, else the one picked here, else the newest one that
  // waited when the page was opened. It stays open when newer ones come.
  const NARROW = "(max-width: 900px)";
  let narrowNow = $state(!!window.matchMedia?.(NARROW).matches);
  onMount(() => {
    const m = window.matchMedia?.(NARROW);
    const turned = () => (narrowNow = !!m?.matches);
    m?.addEventListener?.("change", turned);
    return () => m?.removeEventListener?.("change", turned);
  });
  let picked = $state("");
  let first = $state("");
  $effect.pre(() => {
    const arg = app.route.arg;
    const newest = loaded || list.some((e) => e.kind === "change" || e.kind === "group") ? list[0] : undefined;
    untrack(() => {
      if (arg) first = changeKey(arg);
      else if (!first && newest) first = newest.key;
    });
  });
  const current = $derived(app.route.arg ? changeKey(app.route.arg) : picked || (narrowNow ? "" : first));
  const entry = $derived(list.find((e) => e.key === current) || list.find((e) => has(e, current)));
  // A change that joined a group while it was open stays open by itself.
  const alone = $derived(current.startsWith("change:") ? current.slice("change:".length) : "");
  const change = $derived(page.changes.find((c) => c.id === alone));
  const over = $derived(alone ? !!change && stateOf(change) !== "waiting" : !entry || entry.state !== "waiting");
  const after = $derived(next(list, current));

  function open(e: Entry) {
    picked = e.kind === "change" ? "" : e.key;
    if (!app.route.arg && !narrowNow && e.kind !== "change") first = e.key;
    moved = true;
  }
  // The keyboard goes to what was opened. The app puts it on the page's title first.
  let moved = false;
  let shown = $state<HTMLElement>();
  $effect(() => {
    void current;
    if (!untrack(() => moved)) return;
    moved = false;
    const wait = setTimeout(() => shown?.focus({ preventScroll: true }), 60);
    return () => clearTimeout(wait);
  });
  function back() {
    picked = "";
    if (narrowNow) first = "";
  }

  // Without the rest of the app, this page also says what was answered in the last day.
  const DAY = 86_400_000;
  const past = $derived(approvalsOnly()
    ? ((answers().approvals?.changes || []) as Approval[]).filter((c) => stateOf(c) === "answered" && Date.now() - Date.parse(c.decided || "") < DAY && !page.changes.some((x) => x.id === c.id))
    : []);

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
  async function decided() {
    await loadChanges();
    if (!approvalsOnly()) refreshOverview().catch(() => {});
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

{#snippet needed(need: Need)}
  <article class="need" aria-labelledby="need-title">
    <h2 id="need-title">{need.title}</h2>
    {#if need.lines.length}
      <ul class="what">{#each need.lines as line, i (i)}<li>{line}</li>{/each}</ul>
    {/if}
    {#if failed[need.key]}<ErrorBox text={failed[need.key]} />{/if}
    <div class="buttons">
      {#if need.button}<Button kind="primary" href={need.button.href} onclick={need.left ? takeAway : undefined}>{need.button.label}</Button>{/if}
      {#if need.item?.fix}{@render fixButton(need.key, need.item, need.item.fix, true)}{/if}
      {#if need.item?.more}{@render fixButton(need.key, need.item, need.item.more, false)}{/if}
      {#if need.item}{@const item = need.item}<Wait on={!!busy && [item.fix, item.more].some((f) => f && busy === need.key + f.action)} what={t("Putting this right")} kinds={["test", "list", "install"]} />{/if}
      {#if need.seen}
        {@const run = need.seen}
        <Button disabled={!!busy} onclick={() => gotIt(need.key, run)}>{busy === need.key ? t("Working…") : t("Got it")}</Button>
      {/if}
    </div>
  </article>
{/snippet}

<PageHeader back={null} title={t("Waiting for you")}>{#if !approvalsOnly()}<ClientPick />{/if}</PageHeader>

{#each new Set(Object.values(errors)) as text (text)}<ErrorBox {text} />{/each}

{#if list.length || alone || (current && !narrowNow)}
  <div class="two" class:only={!list.length}>
    {#if list.length && !(narrowNow && current)}<div class="list"><WaitList {list} {current} onopen={open} /></div>{/if}
    {#if current}
      <div class="open" tabindex="-1" role="region" aria-label={t("What is open")} bind:this={shown}>
        {#if narrowNow}<a class="back" href="#approvals" onclick={back}>{t("Everything that waits")}</a>{/if}
        {#key current}
          {#if alone}<Ask id={alone} {change} onanswer={decided} />
          {:else if entry?.kind === "group"}<AskGroup title={entry.title} changes={entry.changes!} onanswer={decided} />
          {:else if entry?.need}{@render needed(entry.need)}
          {:else if entry?.server}
            <article class="need">
              <h2>{entry.title}</h2>
              <p>{entry.line}</p>
              <div class="buttons"><Button kind="primary" href={`#on/${entry.server.id}/approvals`}>{t("Open {system}", { system: entry.server.name })}</Button></div>
            </article>
          {/if}
        {/key}
        {#if loaded && over}
          <p class="next">
            {#if after}<a href={after.kind === "change" ? "#approvals/" + encodeURIComponent(after.changes![0].id) : "#approvals"} onclick={() => open(after)}>{t("Next: {title}", { title: after.title })}</a>
            {:else}<span class="quiet">{t("Nothing else waits for you.")}</span>{/if}
          </p>
        {/if}
      </div>
    {/if}
  </div>
{:else if loaded && !Object.keys(errors).length}
  {#if client()}<p class="quiet">{t("Nothing waits for you in the systems shown. The menu counts every client.")}</p>
  {:else}<p class="quiet">{t("Nothing waits for you. When an AI tool or a routine asks to change something, or something needs you, it shows here.")}</p>{/if}
{/if}

{#if past.length && !(narrowNow && current)}
  <section class="past">
    <h2>{t("Answered in the last day")}</h2>
    <ul class="lines one">
      {#each past as c (c.id)}<li><span class="name">{sentence(c)}</span><span class="quiet">{answer(c)}</span></li>{/each}
    </ul>
  </section>
{/if}

<Wait on={!loaded} what={t("Reading what waits for you")} />

<style>
  .two{display:grid;grid-template-columns:268px minmax(0,1fr);flex:1 0 auto;margin:calc(-1 * var(--gap)) calc(-1 * var(--gut)) -40px}
  .list{border-right:1px solid var(--ln)}
  .only{grid-template-columns:minmax(0,1fr)}
  .open{display:flex;flex-direction:column;gap:20px;min-width:0;max-width:924px;padding:26px 32px 40px}
  .open:focus{outline:none}
  .need{display:flex;flex-direction:column;gap:14px;max-width:760px}
  .need h2{font-size:var(--f-k);font-weight:500;line-height:1.35;letter-spacing:-.005em;text-wrap:balance}
  .what{padding-left:14px;list-style:disc}
  .next{padding-top:16px;border-top:1px solid var(--ln)}
  .back{align-self:start;display:inline-flex;align-items:center;min-height:var(--ctl);color:var(--t2);font-weight:500}
  .past{display:flex;flex-direction:column;gap:6px}
  .past h2{color:var(--t3);font-size:var(--f-2);font-weight:400}
  @media (max-width:900px){
    .two{display:block;flex:none;margin-bottom:0}
    .list{border-right:0}
    .open{padding:14px var(--gut) 20px}
  }
</style>
