<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Activity: the changes that wait for you, then everything incentru did and noticed, newest
  // first, with chips to show one kind. On a paired phone it shows only the changes that wait.
  import { approvalsOnly, isTheirs, keeps } from "../lib/target.svelte";
  import { onDestroy, onMount, untrack } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { decide, type Approval, type ApprovalList } from "../lib/approvals";
  import { N_, t, tn, locale } from "../lib/i18n";
  import { app, overview, shownSystems, toast } from "../lib/store.svelte";
  import type { AIUsage, Noticed, RoutineRun, TaskRun } from "../lib/types";
  import { inClient } from "../lib/clients";
  import ClientPick from "../parts/ClientPick.svelte";
  import ApprovalCard from "../parts/ApprovalCard.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import UndoRun from "../parts/UndoRun.svelte";
  import Usage from "../parts/Usage.svelte";
  import { CHIPS, counts, days, pick, requestWords, reason, rows, type ActivityLog, type Chip, type Row, type SessionSummary } from "./activity";
  import { usageText, usageWords } from "./usage";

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
  const ADDRESS: Record<Chip, string> = { all: "", waiting: "waiting", you: "you", routine: "routines", ai: "ai", noticed: "noticed" };
  const LABELS: Record<Chip, string> = {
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

  function chipOf(): Chip {
    const r = app.route;
    if (r.name === "approvals") return "waiting";
    if (r.name === "sessions") return "ai";
    const found = CHIPS.find((c) => ADDRESS[c] === (r.arg || ""));
    return found || "all";
  }

  let chip = $state<Chip>(chipOf());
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
  let undoing = $state("");
  let opened = $state("");
  let batch = $state(false);
  let timer: ReturnType<typeof setInterval> | undefined;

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
    }).filter((r) => approvalsOnly() || inClient(shownSystems(), r.systems)),
  );
  const count = $derived(counts(all, waiting.length));
  const shown = $derived(chip === "waiting" ? [] : pick(all, chip));
  const cards = $derived(
    chip === "all" || chip === "waiting"
      ? waiting
      : chip === "ai"
        ? waiting.filter((a) => !a.routine)
        : chip === "routine"
          ? waiting.filter((a) => a.routine)
          : [],
  );

  function sameDay(iso: string): boolean {
    return new Date(iso).toDateString() === new Date().toDateString();
  }

  const settled = <T,>(r: PromiseSettledResult<T>, use: (v: T) => void, problems: string[]) => {
    if (r.status === "fulfilled") use(r.value);
    else problems.push((r.reason as Error).message);
  };

  async function load() {
    const span = REACH[reach];
    const since = new Date(Date.now() - span * 86400000).toISOString();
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

  function choose(c: Chip) {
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
    if (h === 0 && sessions.sessions?.length && !confirm(t("Stop keeping AI sessions? What is kept is deleted, and AI tools get no links to the Client."))) return;
    try {
      sessions = await put<SessionsView>("/api/reveal", { keep_hours: h });
      toast(h === 0 ? t("AI sessions are no longer kept.") : t("AI sessions are kept for {time}.", { time: keepLabel(h) }));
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
    if (!confirm(t("Delete every kept AI session from this computer?"))) return;
    try {
      await api("DELETE", "/api/sessions");
      toast(t("Every kept AI session is deleted."));
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  function keepLabel(h: number): string {
    const k = KEEP.find(([v]) => v === h);
    return k ? t(k[1]).toLowerCase() : tn(h, "{n} hour", "{n} hours");
  }

  const empty: Record<Chip, string> = {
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
    if (!confirm(t("incentru keeps the old log next to the new one as {file}. The new log starts with a note that you set the old one aside. Nothing is deleted.", { file }))) return;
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

<header class="head">
  <h1>{t("Activity")}</h1>
  <p>
    {approvalsOnly()
      ? t("The changes that wait for your OK, and what you decided today.")
      : t("Everything incentru did, and changes it noticed in your systems. Kept on this computer.")}
  </p>
  {#if !approvalsOnly()}<ClientPick />{/if}
</header>

{#if !approvalsOnly()}
  <div class="chips" role="group" aria-label={t("Show")}>
    {#each CHIPS as c (c)}
      <button type="button" aria-pressed={chip === c} class:on={chip === c} onclick={() => choose(c)}>
        {c === "waiting" && count.waiting ? `${t(LABELS[c])} · ${count.waiting}` : t(LABELS[c])}
      </button>
    {/each}
  </div>
{/if}

{#if usage && chip === "all"}<Usage words={usageWords(usage)} copy={usageText(usage)} />{/if}

{#each errors as e (e)}<ErrorBox text={e} />{/each}

{#if cards.length > 1}
  <div class="batch">
    <span>{tn(cards.length, "{n} change waits for you.", "{n} changes wait for you.")}</span>
    <button type="button" class="second" disabled={batch} onclick={approveAll}>{tn(cards.length, "Approve {n}", "Approve all {n}")}</button>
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
      <ul>
        {#each d.rows as r (r.key)}
          <li>
            <span class="who">{r.who}</span>
            <span class="what"><span class="line">{r.what}</span>{#if r.detail}<span class="detail">{r.detail}</span>{/if}</span>
            <span class="time">{clock(r.time)}</span>
            <span class="acts">
              {#if r.undoRun}<button type="button" class="second" onclick={() => (undoing = undoing === r.undoRun ? "" : r.undoRun!)}>{t("Undo")}</button>{/if}
              {#if r.requests}
                <button type="button" class="second" aria-expanded={opened === r.key} onclick={() => act(r)}>{r.action?.label}</button>
              {:else if r.action && !approvalsOnly()}
                <a class="second" href={r.action.href}>{r.action.label}</a>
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
  {#if loaded && !shown.length && !(chip === "all" && cards.length)}
    <p class="empty">{t(empty[chip])}</p>
  {/if}
  {#if loaded && !approvalsOnly() && reach < REACH.length - 1}
    <div><button type="button" class="second" onclick={older}>{t("Show older")}</button></div>
  {/if}
{/if}

{#if !approvalsOnly() && sessions && !sessions.locked}
  <details class="sessions" id="ai-sessions">
    <summary>{t("AI sessions on this computer")}</summary>
    <div class="body">
      <div class="seg" role="group" aria-label={t("Keep AI sessions for")}>
        {#each KEEP as [h, label] (h)}
          <button type="button" aria-pressed={sessions.keep_hours === h} class:on={sessions.keep_hours === h} onclick={() => keepFor(h)}>{t(label)}</button>
        {/each}
      </div>
      {#if sessions.keep_hours && sessions.chats?.length}
        <div class="chats" role="group" aria-label={t("Show your messages too, from")}>
          <span>{t("Show your messages too, from")}</span>
          {#each sessions.chats as src (src.key)}
            <label><input type="checkbox" checked={src.on} onchange={(e) => readChats(src, e.currentTarget.checked)} />{src.name}</label>
          {/each}
        </div>
      {/if}
      <p class="quiet">{t("Kept encrypted on this computer and deleted when the time runs out. Opening a session records in the activity log that you saw its details (how many, never which).")}</p>
      <div><button type="button" class="second" disabled={!sessions.sessions?.length} onclick={deleteAll}>{t("Delete all sessions")}</button></div>
    </div>
  </details>
{/if}

{#if !approvalsOnly() && sessions?.locked}
  <p class="quiet">{t("The owner of this computer switched this off. AI tools still work with stand-ins; nothing they received is kept here, and the Client doesn't show your real details.")}</p>
{:else if !approvalsOnly() && sessions}
  <p class="quiet">
    {sessions.keep_hours
      ? t("AI sessions keep what your AI tool saw for {time}, so you can read its answers with the real names.", { time: keepLabel(sessions.keep_hours) })
      : t("AI sessions are not kept, so you can't read your AI tool's answers with the real names.")}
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
        <details>
          <summary>{t("Details")}</summary>
          <p>{t("{file}, line {line}", { file: b.file, line: b.line })}</p>
          {#if b.before}<p>{b.before}</p>{/if}
          <p>{b.entry || t("This entry can't be read.")}</p>
        </details>
        <button type="button" class="second" disabled={starting} onclick={() => startNew(r.name, b.archive)}>{t("Start a new log")}</button>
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
        <details><summary>{t("Details")}</summary>{t("{file}, line {line}", { file: cut.file, line: cut.line })}</details>
      </div>
    {/each}
  {/each}
{/if}

<style>
  .head{display:flex;flex-direction:column;gap:6px}
  h1{margin:0;font-size:34px;line-height:1.2;font-weight:600}
  .head p{margin:0;font-size:16px;color:var(--text-2)}
  .chips,.seg{display:flex;gap:8px;flex-wrap:wrap}
  .chips button,.seg button{min-height:44px;padding:0 18px;border-radius:22px;font:inherit;font-size:15px;cursor:pointer;background:transparent;color:var(--text);border:1px solid var(--border-strong)}
  .chips button.on,.seg button.on{background:var(--text);color:var(--ground);border-color:var(--text);font-weight:600}
  .batch{display:flex;flex-wrap:wrap;align-items:center;gap:12px;justify-content:space-between}
  .day{display:flex;flex-direction:column;gap:10px}
  .day h2{margin:0;font-size:15px;font-weight:600;color:var(--text-2);text-transform:uppercase;letter-spacing:.06em}
  .day ul{margin:0;padding:0;list-style:none;display:flex;flex-direction:column;border:1px solid var(--border);border-radius:16px;overflow:hidden}
  .day > ul > li{display:flex;flex-wrap:wrap;align-items:center;gap:8px 18px;padding:16px 20px;background:var(--surface);border-bottom:1px solid var(--border)}
  .day > ul > li:last-child{border-bottom:0}
  .who{width:96px;flex:none;font-size:13px;font-weight:500;color:var(--text-2)}
  .what{flex:1 1 360px;min-width:0;display:flex;flex-direction:column;gap:3px}
  .line{font-size:16px;font-weight:500;overflow-wrap:anywhere}
  .detail{font-size:14px;color:var(--text-2);overflow-wrap:anywhere}
  .time{font-size:14px;color:var(--text-2);min-width:52px;text-align:right}
  .acts{display:flex;gap:8px}
  .second{display:inline-flex;align-items:center;min-height:42px;padding:0 16px;border-radius:10px;border:1px solid var(--border-strong);background:transparent;color:var(--text);font:inherit;font-size:14px;font-weight:500;cursor:pointer;text-decoration:none}
  .second:disabled{opacity:.5;cursor:default}
  .requests{flex-basis:100%;margin:0;padding:12px 0 0;list-style:none;display:flex;flex-direction:column;gap:8px;border-top:1px solid var(--border)}
  .requests li{display:flex;flex-wrap:wrap;align-items:center;gap:6px 12px;font-size:14px}
  .requests .time{min-width:44px;text-align:left}
  .tag{padding:2px 8px;border-radius:10px;background:var(--surface-2);font-size:13px}
  .empty{margin:0;color:var(--text-2);font-size:16px}
  .sessions{border:1px solid var(--border);border-radius:16px;padding:14px 20px;background:var(--surface)}
  .sessions summary{cursor:pointer;font-weight:600;min-height:32px;display:flex;align-items:center}
  .sessions .body{display:flex;flex-direction:column;gap:14px;padding-top:12px}
  .chats{display:flex;flex-direction:column;gap:8px}
  .chats label{display:flex;align-items:center;gap:10px;min-height:32px}
  .quiet{margin:0;font-size:14px;color:var(--text-2)}
  .small{font-size:13px}
  .broken{display:grid;gap:12px;justify-items:start;overflow-wrap:anywhere}
  .broken h2,.broken p{margin:0}
  .broken details{font-size:14px;color:var(--text-2)}
</style>
