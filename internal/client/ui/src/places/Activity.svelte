<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { sure } from "../lib/sure.svelte";
  // Activity: everything incentru did and noticed, newest first, with chips to show one kind. On a paired phone it shows only the changes that wait.
  import { approvalsOnly, isTheirs, keeps } from "../lib/target.svelte";
  import { onDestroy, onMount, untrack } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { decide, type Approval, type ApprovalList } from "../lib/approvals";
  import { N_, t, tn, locale } from "../lib/i18n";
  import { oversight } from "../lib/oversight.svelte";
  import { clearedWords, type Cleared } from "../lib/sessions";
  import { answers, app, ask, overview, shownSystems, toast } from "../lib/store.svelte";
  import type { AIUsage, Noticed, RoutineRun, TaskRun } from "../lib/types";
  import { inClient, narrow } from "../lib/clients";
  import Chip from "../parts/Chip.svelte";
  import Seg from "../parts/Seg.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Button from "../parts/Button.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import ApprovalCard from "../parts/ApprovalCard.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import UndoRun from "../parts/UndoRun.svelte";
  import Terms from "../parts/Terms.svelte";
  import Usage from "../parts/Usage.svelte";
  import { CHIPS, days, pick, requestWords, reason, rows, type ActivityLog, type Chip as Show, type Row, type SessionSummary } from "./activity";
  import { today } from "./waiting";
  import { usageText, usageWords } from "./usage";
  import Wait from "../parts/Wait.svelte";

  interface ChatSource {
    key: string;
    name: string;
    on: boolean;
    where?: string;
  }
  interface SessionsView {
    locked: boolean;
    keep_hours: number;
    sessions: SessionSummary[] | null;
    chats: ChatSource[] | null;
  }

  /** The chips' names in the address. */
  const ADDRESS: Record<Show, string> = { all: "", waiting: "waiting", you: "you", routine: "routines", ai: "ai", noticed: "noticed" };
  const LABELS: Record<Show, string> = {
    all: N_("Everything"),
    waiting: N_("Waiting for you"),
    you: N_("By you"),
    routine: N_("By routines"),
    ai: N_("By AI tools"),
    noticed: N_("Noticed in systems"),
  };
  const REACH = [2, 7, 30];
  const EXPANDED = 10;
  const KEEP: [number, string][] = [
    [0, N_("Off")],
    [1, N_("1 hour")],
    [24, N_("1 day")],
    [168, N_("1 week")],
  ];

  function chipOf(): Show {
    const r = app.route;
    if (r.name === "approvals") return "waiting";
    if (r.name === "sessions") return "ai";
    const found = CHIPS.find((c) => ADDRESS[c] === (r.arg || ""));
    return found || "all";
  }

  let chip = $state<Show>(chipOf());
  let reach = $state(0);
  let approvals = $state.raw<Approval[]>([]);
  let runs = $state.raw<TaskRun[]>([]);
  let routineRuns = $state.raw<RoutineRun[]>([]);
  let log = $state.raw<ActivityLog>();
  let sessions = $state.raw<SessionsView>();
  let noticed = $state.raw<Noticed[]>([]);
  let usage = $state.raw<AIUsage | null>();
  let errors = $state<string[]>([]);
  let loaded = $state(false);
  let since = $state("");
  let undoing = $state("");
  let opened = $state("");
  let batch = $state(false);
  let timer: ReturnType<typeof setInterval> | undefined;
  const line = $derived(approvalsOnly() ? "" : today(narrow(answers(), shownSystems())));

  const waiting = $derived(approvals.filter((a) => a.state === "pending" && (approvalsOnly() || inClient(shownSystems(), [a.connection]))));
  const names = $derived.by(() => {
    const out: Record<string, string> = {};
    for (const c of sessions?.chats || []) out[c.key] = c.name;
    for (const a of approvals) if (a.ai_tool_name) out[a.ai_tool] = a.ai_tool_name;
    return out;
  });
  const all = $derived(
    rows({
      approvals: approvalsOnly() ? approvals.filter((a) => a.decided && sameDay(a.decided)) : approvals,
      runs,
      routineRuns,
      log,
      sessions: sessions?.sessions || [],
      noticed,
      names,
      since,
    }).filter((r) => approvalsOnly() || inClient(shownSystems(), r.systems)),
  );
  const shown = $derived(chip === "waiting" ? [] : pick(all, chip));
  // Beside the menu, what waits has a page of its own; an approver sees it here.
  const cards = $derived(approvalsOnly() ? waiting : []);
  const aiWaiting = $derived(waiting.some((a) => !a.routine));

  function sameDay(iso: string): boolean {
    return new Date(iso).toDateString() === new Date().toDateString();
  }

  const settled = <T,>(r: PromiseSettledResult<T>, use: (v: T) => void, problems: string[]) => {
    if (r.status === "fulfilled") use(r.value);
    else problems.push((r.reason as Error).message);
  };

  async function load() {
    const span = REACH[reach];
    since = new Date(Date.now() - span * 86400000).toISOString();
    const problems: string[] = [];
    const a = get<ApprovalList>("/api/approvals?names=1");
    if (approvalsOnly()) {
      settled((await Promise.allSettled([a]))[0], (v) => (approvals = v.changes || []), problems);
    } else {
      const got = await Promise.allSettled([
        a,
        get<TaskRun[] | null>("/api/runs"),
        get<RoutineRun[] | null>("/api/routine-runs"),
        get<ActivityLog>("/api/activity?days=" + span),
        isTheirs() ? get<SessionsView>("/api/sessions") : Promise.resolve(undefined),
        get<Noticed[] | null>("/api/noticed?since=" + encodeURIComponent(since)),
      ]);
      const after = (iso?: string) => !!iso && Date.parse(iso) >= Date.parse(since);
      settled(got[0], (v) => (approvals = v.changes || []), problems);
      settled(got[1], (v) => (runs = (v || []).filter((r) => after(r.finished || r.started || r.at))), problems);
      settled(got[2], (v) => (routineRuns = (v || []).filter((r) => after(r.finished || r.started))), problems);
      settled(got[3], (v) => (log = v), problems);
      settled(got[4], (v) => (sessions = v), problems);
      settled(got[5], (v) => (noticed = v || []), problems);
    }
    errors = [...new Set(problems)];
    loaded = true;
  }

  onMount(() => {
    app.title = t("Activity");
    load();
    if (!approvalsOnly()) ask("activity", "/api/activity?days=1").catch(() => {});
    // Asked once, as it opens every kept run. Without an answer there is no line.
    if (!approvalsOnly() && keeps()) get<AIUsage | null>("/api/ai-usage").then((v) => (usage = v), () => {});
    timer = setInterval(() => {
      if (document.visibilityState === "visible") load();
    }, 30000);
  });
  onDestroy(() => clearInterval(timer));
  // The menu asks how many changes wait more often than this list does: with another number, the
  // list is asked for at once.
  let known: number | undefined;
  $effect(() => {
    const pending = overview()?.approvals_pending;
    if (known !== undefined && pending !== known) untrack(load);
    known = pending;
  });

  function choose(c: Show) {
    chip = c;
    const hash = "#activity" + (ADDRESS[c] ? "/" + ADDRESS[c] : "");
    history.replaceState(null, "", hash);
  }

  function older() {
    reach = Math.min(reach + 1, REACH.length - 1);
    load();
  }

  async function approveAll() {
    batch = true;
    try {
      await decide(
        cards.map((a) => a.id),
        "approve",
      );
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      batch = false;
    }
  }

  const clock = (iso: string) => new Date(iso).toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit" });

  function act(r: Row) {
    if (r.requests) opened = opened === r.key ? "" : r.key;
  }

  async function keepFor(h: number) {
    if (!sessions) return;
    if (h === 0 && sessions.sessions?.some((s) => s.values) && !(await sure(t("Stop keeping the real details of AI sessions? The ones kept now are deleted, and AI tools get no links to the app. The steps of each session stay."), t("Delete them now")))) return;
    try {
      sessions = await put<SessionsView>("/api/reveal", { keep_hours: h });
      toast(h === 0 ? t("The real details of AI sessions are no longer kept.") : t("The real details of AI sessions are kept for {time}.", { time: keepLabel(h) }));
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  async function readChats(src: ChatSource, on: boolean) {
    try {
      sessions = await put<SessionsView>("/api/reveal/chats", { source: src.key, on });
      toast(on ? t("Sessions of {tool} show your messages too.", { tool: src.name }) : t("The Client no longer reads the chats of {tool}.", { tool: src.name }));
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  async function deleteAll() {
    if (!(await sure(t("Delete every kept AI session from this computer?"), t("Delete them now")))) return;
    try {
      const done = await api<Cleared>("DELETE", "/api/sessions");
      toast(clearedWords(done, t("Every kept AI session is deleted.")));
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  function keepLabel(h: number): string {
    const k = KEEP.find(([v]) => v === h);
    return k ? t(k[1]).toLowerCase() : tn(h, "{n} hour", "{n} hours");
  }

  const empty: Record<Show, string> = {
    all: N_("Nothing happened in this time. What you, your routines and your AI tools do shows here."),
    waiting: N_("Nothing waits for you. When an AI tool or a routine asks to change something, it shows here first."),
    you: N_("You ran no tasks in this time."),
    routine: N_("No routine ran in this time."),
    ai: N_("Your AI tools asked for nothing in this time."),
    noticed: N_("No changes noticed in your systems in this time."),
  };

  let starting = $state(false);
  const moment = (iso: string) => new Date(iso).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" });

  async function startNew(name: string, file: string) {
    if (!(await sure(t("incentru keeps the old log next to the new one as {file}. The new log starts with a note that you set the old one aside. Nothing is deleted.", { file }), t("Start a new log")))) return;
    starting = true;
    try {
      const path = await post<string>("/api/activity/new", { name, confirm: true });
      toast(t("Started a new log. The old log is at {file}.", { file: path }));
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      starting = false;
      await load();
    }
  }
</script>

<PageHeader back={null} title={t("Activity")} line={approvalsOnly()
  ? t("The changes that wait for your OK, and what you decided today.")
  : t("Everything incentru did, and changes it noticed in your systems. Kept on this computer.")}>
  {#if !approvalsOnly()}<ClientPick />{/if}
</PageHeader>

{#if !approvalsOnly()}
  <div class="chips" role="group" aria-label={t("Show")}>
    {#each CHIPS as c (c)}
      <Chip on={chip === c} onclick={() => choose(c)} label={t(LABELS[c])} />
    {/each}
  </div>
{/if}

{#if oversight.now && chip === "ai" && !approvalsOnly()}<Terms o={oversight.now} />{/if}
{#if line && chip === "all"}<p class="today">{line}</p>{/if}
{#if usage && chip === "all"}<Usage words={usageWords(usage)} copy={usageText(usage)} />{/if}

{#each errors as e (e)}<ErrorBox text={e} />{/each}

{#if cards.length > 1}
  <div class="batch">
    <span>{tn(cards.length, "{n} change waits for you.", "{n} changes wait for you.")}</span>
    <Button disabled={batch} onclick={approveAll}>{tn(cards.length, "Approve {n}", "Approve all {n}")}</Button>
  </div>
{/if}
{#each cards as c, i (c.id)}
  <ApprovalCard change={c} compact={i >= EXPANDED} ondone={load} />
{/each}

{#if loaded && chip === "waiting" && !cards.length}
  <p class="empty">{t(empty.waiting)}</p>
{/if}

{#if chip !== "waiting"}
  {#each days(shown) as d (d.label)}
    <section class="day" aria-label={d.label}>
      <h2>{d.label}</h2>
      <ul class="lines one">
        {#each d.rows as r (r.key)}
          <li>
            <span class="who">{r.who}</span>
            <span class="what"><span class="line">{r.what}</span>{#if r.detail}<span class="detail">{r.detail}</span>{/if}</span>
            <span class="time">{clock(r.time)}</span>
            <span class="acts">
              {#if r.undoRun}<Button size="small" onclick={() => (undoing = undoing === r.undoRun ? "" : r.undoRun!)}>{t("Undo")}</Button>{/if}
              {#if r.requests}
                <Button size="small" expanded={opened === r.key} onclick={() => act(r)}>{r.action?.label}</Button>
              {:else if r.action && !approvalsOnly()}
                <Button size="small" href={r.action.href}>{r.action.label}</Button>
              {/if}
            </span>
            {#if undoing && undoing === r.undoRun}<UndoRun run={r.undoRun} onclose={() => ((undoing = ""), load())} />{/if}
            {#if opened === r.key}
              <ol class="requests">
                {#each r.requests || [] as e, i (i)}
                  {@const w = requestWords(e)}
                  <li>
                    <span class="time">{clock(e.time)}</span>
                    <span>{w.what || e.tool}</span>
                    {#each w.tags as tag (tag)}<span class="tag">{tag}</span>{/each}
                    {#if w.counts.length}<span class="detail">{w.counts.join(", ")}</span>{/if}
                  </li>
                {/each}
              </ol>
            {/if}
          </li>
        {/each}
      </ul>
    </section>
  {/each}
  {#if loaded && !shown.length && chip === "ai" && aiWaiting}
    {#if !cards.length}<p class="empty"><a href="#approvals">{t("Waiting for you")}</a></p>{/if}
  {:else if loaded && !shown.length && !(chip === "all" && cards.length)}
    <p class="empty">{t(empty[chip])}</p>
  {/if}
  {#if loaded && !approvalsOnly() && reach < REACH.length - 1}
    <div><Button onclick={older}>{t("Show older")}</Button></div>
  {/if}
{/if}

{#if !approvalsOnly() && sessions}
  <details class="fold sessions" id="ai-sessions">
    <summary>{t("AI sessions on this computer")}</summary>
    <div class="body">
      {#if !sessions.locked}
      <p>{t("Keep the real details of AI sessions for")}</p>
      <div><Seg label={t("Keep the real details of AI sessions for")} value={String(sessions.keep_hours)} options={KEEP.map(([h, label]) => ({ value: String(h), label: t(label) }))} onpick={(v) => keepFor(Number(v))} /></div>
      {#if sessions.keep_hours && sessions.chats?.length}
        <div class="chats" role="group" aria-label={t("Show your messages too, from")}>
          <span>{t("Show your messages too, from")}</span>
          {#each sessions.chats as src (src.key)}
            <label><input type="checkbox" checked={src.on} onchange={(e) => readChats(src, e.currentTarget.checked)} />{src.name}</label>
          {/each}
        </div>
      {/if}
      <p class="quiet">{t("The real details are kept encrypted on this computer and deleted when the time runs out. Opening them records in the activity log that you saw them (how many, never which).")}</p>
      {/if}
      <p class="quiet">{t("The steps of each session, without any detail, are kept encrypted on this computer for a year.")}</p>
      <div><Button disabled={!sessions.sessions?.length} onclick={deleteAll}>{t("Delete all sessions")}</Button></div>
    </div>
  </details>
{/if}

{#if !approvalsOnly() && sessions?.locked}
  <p class="quiet">{t("The owner of this computer switched this off. AI tools still work with stand-ins; only the steps of their sessions are kept here, and the app doesn't show your real details.")}</p>
{:else if !approvalsOnly() && sessions}
  <p class="quiet">
    {sessions.keep_hours
      ? t("The real details of AI sessions are kept for {time}, so you can read your AI tool's answers with the real names.", { time: keepLabel(sessions.keep_hours) })
      : t("The real details of AI sessions are not kept, so you can't read your AI tool's answers with the real names.")}
    <a href="#activity" onclick={(e) => { e.preventDefault(); const d = document.getElementById("ai-sessions") as HTMLDetailsElement | null; if (d) { d.open = true; d.scrollIntoView({ behavior: "smooth" }); } }}>{t("Change how long")}</a>
  </p>
{/if}

{#if !approvalsOnly()}
  {#each log?.records || [] as r (r.name)}
    {@const b = r.break}
    {#if b}
      <section class="broken">
        <h2>{r.name === "activity" ? t("The log doesn't fit together") : t("The safety rule refusal record doesn't fit together")}</h2>
        <p>
          {#if b.until}{t("Up to {time}, every entry follows the one before.", { time: moment(b.until) })}{/if}
          {#if b.time}{t("The entry at {time} doesn't fit.", { time: [moment(b.time), b.tool].filter(Boolean).join(" · ") })}{/if}
          {reason(b.kind)}
          {#if b.following === 1}
            {t("The last entry follows the one before it.")}
          {:else if b.following}
            {tn(b.following, "The last entry follows the one before it.", "The last {n} entries fit together again.")}
          {/if}
        </p>
        <p>{t("incentru can't tell why. The file may have been edited, a line may have been removed, or a very old incentru may have written to it.")}</p>
        <details class="fold">
          <summary>{t("Details")}</summary>
          <p>{t("{file}, line {line}", { file: b.file, line: b.line })}</p>
          {#if b.before}<p>{b.before}</p>{/if}
          <p>{b.entry || t("This entry can't be read.")}</p>
        </details>
        <Button disabled={starting} onclick={() => startNew(r.name, b.archive)}>{t("Start a new log")}</Button>
      </section>
    {:else if r.intact && r.name === "activity" && r.entries && !r.cut?.length}
      <p class="quiet small">{t("The entries in the activity log fit together.")}</p>
    {/if}
    {#each r.cut || [] as cut}
      <div class="quiet small">
        {#if r.name === "lock-refusals"}{t("Safety rule refusals")}{/if}
        {cut.around ? t("One entry was cut off while incentru wrote it, around {time}.", { time: moment(cut.around) }) : t("One entry was cut off while incentru wrote it.")}
        {t("The computer may have lost power or the disk may have been full.")}
        {#if r.intact}{t("The other entries fit together.")}{/if}
        <details class="fold"><summary>{t("Details")}</summary>{t("{file}, line {line}", { file: cut.file, line: cut.line })}</details>
      </div>
    {/each}
  {/each}
{/if}

<Wait on={!loaded} what={t("Reading what was done in your systems")} />

<style>
  .chips{display:flex;gap:4px;flex-wrap:wrap}
  .batch{display:flex;flex-wrap:wrap;align-items:center;gap:8px;justify-content:space-between}
  .day{display:flex;flex-direction:column;gap:5px}
  .day h2{color:var(--t3);font-size:var(--f-2);font-weight:400}
  .time{order:-1;width:58px;flex:none;white-space:nowrap;color:var(--t3);font-size:var(--f-2);font-variant-numeric:tabular-nums}
  .who{width:84px;flex:none;color:var(--t2);font-size:var(--f-2)}
  .what{flex:1 1 320px;min-width:0;display:flex;flex-wrap:wrap;align-items:baseline;gap:0 10px}
  .line{font-weight:500;overflow-wrap:anywhere}
  .detail{color:var(--t2);font-size:var(--f-2);overflow-wrap:anywhere}
  .acts{display:flex;gap:6px}
  .requests{flex-basis:100%;display:flex;flex-direction:column;gap:5px;padding:4px 0 6px 70px}
  .requests li{display:flex;flex-wrap:wrap;align-items:baseline;gap:3px 9px;font-size:var(--f-2)}
  .tag{color:var(--t3)}
  .empty,.today{color:var(--t2)}
  .sessions .body{display:flex;flex-direction:column;gap:10px;padding-top:4px}
  .chats{display:flex;flex-direction:column;gap:3px}
  .chats label{display:flex;align-items:center;gap:8px;min-height:var(--ctl-s)}
  .small{font-size:var(--f-2)}
  .broken{display:grid;gap:8px;justify-items:start;padding:12px 14px;border-radius:var(--r);background:var(--wa-w);overflow-wrap:anywhere}
  .broken details{color:var(--t2)}
</style>
