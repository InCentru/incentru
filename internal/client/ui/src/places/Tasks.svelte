<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script module lang="ts">
  // The row the arrow keys are at. It is kept while the window is open, so the way back finds it again.
  const at = $state({ row: "" });
</script>

<script lang="ts">
  import { onMount, tick } from "svelte";
  import { api, get, post } from "../lib/api";
  import { never, ruleWords, would } from "../lib/brake";
  import { narrow } from "../lib/clients";
  import { setMade } from "../lib/draft";
  import { t, tn } from "../lib/i18n";
  import { need, pageOf } from "../lib/parts.svelte";
  import { to } from "../lib/router";
  import { answers, app, ask, refreshOverview, shownSystems, waitingNow, whileOpen } from "../lib/store.svelte";
  import { isTheirs, keeps, manages, onServer } from "../lib/target.svelte";
  import type { ListedTask, OwnTask, TaskRun, WrittenTask } from "../lib/types";
  import { when } from "../lib/when";
  import Bars from "../parts/Bars.svelte";
  import Button from "../parts/Button.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import Menu from "../parts/Menu.svelte";
  import OfferCard from "../parts/OfferCard.svelte";
  import Opening from "../parts/Opening.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Slab from "../parts/Slab.svelte";
  import StartHere from "../parts/StartHere.svelte";
  import Strip from "../parts/Strip.svelte";
  import { groups, line, listLine, over, ownId, runWords } from "./tasks";
  import { unfinished } from "./waiting";
  import Wait from "../parts/Wait.svelte";

  const TO_PICK = 30;
  const MAX_ROWS_WITH_GROUPS = 5;
  /** More slabs than this say nothing more. */
  const SLABS = 5;
  let rows = $state.raw<ListedTask[]>([]);
  let error = $state("");
  let loaded = $state(false);

  async function load() {
    try {
      rows = (await get<ListedTask[] | null>("/api/task-list")) || [];
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(() => whileOpen(load));
  onMount(async () => {
    refreshOverview().catch(() => {});
    if (keeps()) get<WrittenTask[] | null>("/api/written-tasks").then((w) => (written = w || []), () => {});
    ask("connections", "/api/connections").catch(() => {});
    if (isTheirs()) ask("offer", "/api/ai-job-offer").catch(() => {});
    await Promise.all([load(), ask("tasks", "/api/tasks").catch((e) => (error = (e as Error).message))]);
    loaded = true;
    if (manages() && !onServer()) get<{ connections: boolean }>("/api/demo").then((d) => (demo = d.connections), () => {});
    performance.mark("tasks");
  });
  const waiting = $derived(waitingNow());
  // The systems of the made-up company are here.
  let demo = $state(false);
  const offer = $derived(narrow(answers(), shownSystems()).offer);
  const none = $derived(answers().overview?.connections === 0);
  const system = $derived(app.route.arg);
  const tab = $derived(app.route.name);

  // With a client chosen, a task that works only on the systems of others is left out.
  const known = $derived(new Set((answers().tasks || []).map((x) => x.id)));
  const inSight = $derived(new Set((narrow(answers(), shownSystems()).tasks || []).map((x) => x.id)));
  const all = $derived(system ? [] : rows.filter((r) => !r.task || !known.has(r.task) || inSight.has(r.task)));
  const byHand = $derived(all.filter((r) => r.starts === "person"));
  const alone = $derived(all.filter((r) => r.starts !== "person"));
  const listed = $derived(tab === "routines" ? alone : tab === "by-hand" ? byHand : all);
  const counts = $derived(Object.fromEntries([["tasks", all], ["routines", alone], ["by-hand", byHand]].map(([k, l]) => [k, l.length]).filter(([, n]) => n)) as Record<string, number>);
  const halted = $derived(all.filter((r) => r.stopped && r.approval));

  // What the systems bring and nobody has used yet stands under the table.
  const inRows = $derived(new Set(rows.map((r) => r.task)));
  const shown = $derived(groups((narrow(answers(), system ? null : shownSystems()).tasks || []).filter((x) => system || (!x.own && !inRows.has(x.id))), system));
  const more = $derived(shown.reduce((n, g) => n + g.tasks.length, 0));
  const withGroups = $derived(!!system || tab === "by-hand" || (tab === "tasks" && loaded && listed.length <= MAX_ROWS_WITH_GROUPS));
  /** The task whose systems are open to choose from. */
  let openRow = $state("");

  // The pane of the row that is open.
  let opened = $state("");
  const open = $derived(listed.find((r) => r.id === opened));
  const cursor = $derived(listed.some((r) => r.id === at.row) ? at.row : listed[0]?.id);
  $effect(() => {
    if (opened) void need("pane", () => !!opened);
  });
  $effect(() => {
    if (tab === "routines") void need("ready", () => app.route.name === "routines");
  });
  const TaskPane = $derived(pageOf("pane"));
  const Ready = $derived(pageOf("ready"));
  async function show(id: string) {
    at.row = opened = id;
    await tick();
    // On a narrow screen the pane follows the page, out of sight.
    if (window.matchMedia?.("(max-width:900px)").matches) document.getElementById("task-pane")?.scrollIntoView?.({ block: "start" });
  }
  async function keys(e: KeyboardEvent) {
    if (e.altKey || e.ctrlKey || e.metaKey) return;
    if (e.key === "Escape" && opened) {
      e.preventDefault();
      opened = "";
      return;
    }
    const i = listed.findIndex((r) => r.id === cursor);
    const next = ({ ArrowDown: i + 1, ArrowUp: i - 1, Home: 0, End: listed.length - 1 } as Record<string, number>)[e.key];
    if (next === undefined) return;
    e.preventDefault();
    const row = listed[Math.max(0, Math.min(listed.length - 1, next))];
    at.row = row.id;
    if (opened) opened = row.id;
    await tick();
    document.querySelector<HTMLElement>('#task-rows button[tabindex="0"]')?.focus();
  }

  // The tasks an AI tool wrote, until the person saves them or says no.
  let written = $state.raw<WrittenTask[]>([]);
  async function dismiss(w: WrittenTask) {
    problem = "";
    try {
      await api("DELETE", `/api/written-tasks/${encodeURIComponent(w.id.slice("written:".length))}`);
      written = written.filter((x) => x.id !== w.id);
    } catch (e) {
      problem = (e as Error).message;
    }
  }

  // Several things done lately can become one task, in the order they were done.
  let picking = $state(false);
  let toPick = $state.raw<TaskRun[]>([]);
  let picked = $state<string[]>([]);
  let problem = $state("");
  let busy = $state(false);
  async function pick() {
    problem = "";
    try {
      toPick = ((await get<TaskRun[] | null>("/api/runs")) || []).filter((r) => over(r) && r.task && !r.list).slice(0, TO_PICK);
      picking = true;
    } catch (e) {
      problem = (e as Error).message;
    }
  }
  async function make() {
    busy = true;
    problem = "";
    try {
      setMade(await post<OwnTask>("/api/own-tasks/from-runs", { runs: picked }));
      location.hash = to("own-task", "new");
    } catch (e) {
      problem = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  const go = (hash: string) => () => (location.hash = hash);
  const making = [
    { label: t("Choose its steps"), run: go(to("own-task", "new")) },
    { label: t("A routine that runs by itself"), run: go(to("routine", "new")) },
    { label: t("From what you did lately"), run: pick },
    { label: t("Open a task from a file"), run: go("#open-task") },
  ];
</script>

<PageHeader title={t("Tasks")} counts={system ? undefined : counts}>
  {#if !system}
    <ClientPick />
    {#if keeps()}
      <Menu kind="secondary" label={t("New task")} items={making} />
      {#if !onServer() && !none}<Button kind="primary" href="#script">{t("Start from a script")}</Button>{/if}
    {/if}
  {/if}
</PageHeader>

{#if !system}
  {#each halted as r (r.id)}
    <a class="halted" href={to("approvals", r.approval)}>
      <Dot state="warn" />
      <span class="why"><strong>{t("{name} stopped itself.", { name: r.name })}</strong> {would(r.stopped!.of, r.stopped!.n)} {never(r.stopped!.most, r.stopped!.runs) || ruleWords(r.stopped!) + "."}</span>
      <span class="look">{t("Look")}</span>
    </a>
  {/each}
  {#if waiting > halted.length}
    <Strip>
      <strong>{tn(waiting, "{n} thing waits for you.", "{n} things wait for you.")}</strong>
      {#snippet buttons()}<a class="look" href="#approvals">{t("Look")}</a>{/snippet}
    </Strip>
  {/if}
  {#if demo}
    <Strip state="none" role="note">
      {t("Example Org is an invented company on this computer. Nothing in it is real.")}
      {#snippet buttons()}<a class="look" href="#start">{t("Look after my own systems")}</a>{/snippet}
    </Strip>
  {/if}
{/if}

<div class={["page", open && "split"]}>
<div class="main">
  {#if error}<ErrorBox text={error} />{/if}
  {#if problem && !picking}<ErrorBox text={problem} />{/if}
  {#if !system && !demo && unfinished(answers()) && manages() && !onServer()}<p class="quiet"><a href="#start">{t("Finish setup")}</a></p>{/if}

  {#if picking}
    <section class="panel" aria-labelledby="g-pick">
      <h2 id="g-pick">{t("From what you did lately")}</h2>
      {#if toPick.length}
        <p class="quiet">{t("Tick what the task should do. It runs them in the order you did them.")}</p>
        <ul class="lines one">
          {#each toPick as r (r.id)}
            <li><label class="whole">
              <input type="checkbox" value={r.id} bind:group={picked} />
              <span class="name">{r.title}</span><span class="line">{[r.summary, runWords(r), listLine(r), when(r.finished || r.started)].filter(Boolean).join(" · ")}</span>
            </label></li>
          {/each}
        </ul>
      {:else}<p class="quiet">{t("Nothing was done lately.")}</p>{/if}
      {#if problem}<ErrorBox text={problem} />{/if}
      <div class="buttons">
        <Button onclick={() => { picking = false; picked = []; problem = ""; }}>{t("Cancel")}</Button>
        {#if toPick.length}<Button kind="primary" disabled={busy || !picked.length} onclick={make}>{t("Make a task")}</Button>{/if}
      </div>
    </section>
  {/if}

  {#if none && !all.length}
    {#if manages() && !system}<StartHere />
    {:else}
      <Empty icon="task" title={t("Tasks will appear here")}>
        {t("Each system you add brings its own tasks, such as turning off an account or refunding an order. Each one shows what will change before it does anything.")}
        {#snippet buttons()}{#if keeps() && !onServer()}<Button kind="primary" href="#script">{t("Start from a script")}</Button>{/if}{#if manages()}<Button href="#connect">{t("Add a system")}</Button>{/if}{/snippet}
      </Empty>
    {/if}
  {:else}
    {#if system}<p class="filter">{t("Tasks for {system}", { system })} · <a href="#tasks">{t("Show all")}</a></p>{/if}
    {#if !system && offer}{#key offer.key}<OfferCard from={offer} />{/key}{/if}
    {#if !system && written.length && tab !== "routines"}
      <section class="group" aria-labelledby="g-written">
        <h2 id="g-written">{t("Written by your AI tool")}</h2>
        <p class="quiet">{t("Save one to run it again without an AI tool. The others go after 30 days.")}</p>
        <ul class="lines one">
          {#each written as w (w.id)}
            <li class="written">
              <a class="whole" href={to("task", w.id)}>
                <span class="name">{w.title}</span>
                <span class="line">{#if w.problem}<Dot state="bad" />{w.problem}{:else}{[w.ai_tool, when(w.time), line(w)].filter(Boolean).join(" · ")}{/if}</span>
              </a>
              <div class="buttons">
                <Button href={to("own-task", w.id)} label={t("Save {name}", { name: w.title })}>{t("Save")}</Button>
                <Button kind="quiet" label={t("No thanks to {name}", { name: w.title })} onclick={() => dismiss(w)}>{t("No thanks")}</Button>
              </div>
            </li>
          {/each}
        </ul>
      </section>
    {/if}

    {#if listed.length}
      <div class="scroll list">
        <table class="t stack">
          <caption class="sr">{t("Tasks")}</caption>
          <thead><tr><th class="c-task">{t("Task")}</th><th class="c-runs">{t("Runs")}</th><th class="c-bars">{t("Last 14 runs")}</th><th class="c-last">{t("Last time")}</th></tr></thead>
          <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
          <tbody id="task-rows" onkeydown={keys}>
            {#each listed as r (r.id)}
              <!-- The button in the row does the same from the keyboard. -->
              <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
              <tr class={{ on: r.id === opened }} onclick={() => show(r.id)}>
                <td data-label={t("Task")}>
                  <button type="button" class="task" tabindex={r.id === cursor ? 0 : -1} aria-expanded={r.id === opened} aria-controls={r.id === cursor ? "task-pane" : undefined} onfocus={() => (at.row = r.id)}>
                    <span class="stack-of" aria-hidden="true">{#each { length: Math.max(1, Math.min(r.steps, SLABS)) } as _, i (i)}<Slab state={r.stopped && i === Math.max(1, Math.min(r.steps, SLABS)) - 1 ? "wait" : r.on ? "done" : "dim"} />{/each}</span>
                    <span class="what"><span class="title" title={r.name}>{r.name}</span><span class="under">{r.script ? t("was {script}", { script: r.script }) : r.own || r.routine ? t("made in the app") : t("comes with your systems")}</span></span>
                  </button>
                </td>
                <td data-label={t("Runs")}><span class="cut soft" title={r.when}>{r.on ? r.when : t("Off")}</span></td>
                <td data-label={t("Last 14 runs")}><Bars runs={r.runs || []} found={!r.task} /></td>
                <td data-label={t("Last time")}>
                  <span class="what">
                    {#if r.problem}<span class="cut problem" title={r.problem}><Dot state="bad" />{r.problem}</span>
                    {:else if r.last}<span class={["last", r.last.state === "stopped" && "amber"]} title={r.last.words}>{#if r.last.state === "failed"}<Dot state="bad" />{/if}{#each r.last.words.split(", ") as part, i (i)}{i ? " " : ""}<span class="part">{part}{i < r.last.words.split(", ").length - 1 ? "," : ""}</span>{/each}</span>{/if}
                    {#if r.last}<span class="under">{when(r.last.at)}</span>{/if}
                  </span>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {:else if loaded && !error && !withGroups}
      <p class="quiet">{tab === "routines" ? t("Nothing runs by itself yet. Turn on a ready-made routine, or make your own.") : t("Nothing here yet.")}</p>
    {/if}
    {#if tab === "tasks" && loaded && !withGroups && more}
      <p class="quiet"><a href="#by-hand">{tn(more, "{n} more task that your systems bring", "{n} more tasks that your systems bring")}</a></p>
    {/if}

    {#if tab === "routines"}
      {#if Ready}<Ready onchange={load} />{:else}<Opening part="ready" title={t("Tasks")} bare />{/if}
    {/if}

    {#if withGroups}
      {#if !system && keeps()}
        <ul class="lines one">
          <li><a class="whole tile" href="#checkups">
            <span class="name">{t("Check-up")}</span>
            <span class="line">{t("See what to fix on a website or in a system")}</span>
            <Icon name="chevron" />
          </a></li>
          <li><a class="whole tile" href="#copy">
            <span class="name">{t("Copy safely")}</span>
            <span class="line">{t("Text for any AI chat, email or forum, without names")}</span>
            <Icon name="chevron" />
          </a></li>
        </ul>
      {/if}
      {#each shown as group (group.key)}
        <section class="group" aria-labelledby={"g-" + group.key}>
          <h2 id={"g-" + group.key}>{group.title}</h2>
          <ul class="lines one">
            {#each group.tasks as task (task.id)}
              <li>{#if task.on}
                <button type="button" class="whole tile" aria-expanded={openRow === task.id} onclick={() => (openRow = openRow === task.id ? "" : task.id)}>
                  <span class="name">{task.title}</span><span class="line">{task.line}</span><Icon name="chevron" />
                </button>
              {:else}<a class="whole tile" href={task.problem ? to("own-task", ownId(task.id)) : to("task", task.id)}>
                <span class="name">{task.title}</span>
                {#if task.line}<span class="line">{#if task.problem}<Dot state="bad" />{/if}{task.line}</span>{/if}
                <Icon name="chevron" />
              </a>{/if}</li>
              {#if task.on && openRow === task.id}
                <li class="on">
                  <p class="quiet">{t("Choose a system")}</p>
                  <ul>{#each task.on as o (o.id)}<li><a href={to("task", o.id)}>{o.system}</a></li>{/each}</ul>
                </li>
              {/if}
            {/each}
          </ul>
        </section>
      {:else}
        {#if loaded && !error && !listed.length}<p class="quiet">{system ? t("{system} offers no tasks yet.", { system }) : t("Your systems offer no tasks yet.")}</p>{/if}
      {/each}
      {#if manages()}<p class="quiet">{t("Each system you add brings its own tasks.")} <a href="#connect">{t("Add a system")}</a></p>{/if}
      <p class="quiet">{t("Everyday jobs in a few clicks, no AI needed. Each one shows what will change and waits for your OK.")}</p>
      {#if answers().overview?.ai_used}<p class="quiet">{t("Your AI tool can run these tasks too, under the same approvals.")}</p>{/if}
    {/if}
  {/if}
</div>
{#if open}
  {#if TaskPane}{#key open.id}<TaskPane row={open} bind:open={() => true, (v: boolean) => { if (!v) opened = ""; }} onchange={load} />{/key}
  {:else}<aside class="pane" id="task-pane"><Opening part="pane" title={open.name} bare /></aside>{/if}
{/if}
</div>

<Wait on={!loaded && !error} what={t("Reading the tasks of your systems")} />

<style>
  .page{margin-top:calc(-1 * var(--gap))}
  .main{display:flex;flex-direction:column;gap:var(--gap);min-width:0;padding-top:var(--gap)}
  .halted{display:flex;align-items:center;gap:9px;min-height:38px;margin:calc(-1 * var(--gap)) calc(-1 * var(--gut)) 0;padding:5px 14px 5px var(--gut);border-bottom:1px solid var(--ln);background:var(--wa-w);color:var(--t1);text-decoration:none;transition:background var(--fast)}
  .halted:hover{background:var(--wa-w2)}
  .why{flex:1 1 240px;min-width:0;overflow-wrap:anywhere}
  .halted:focus-visible{outline-offset:-2px}
  .look{flex:none;color:var(--acl);font-weight:500;text-decoration:none}
  .look:hover{text-decoration:underline}
  /* The lines of the table go from edge to edge, like the bar over it. */
  .list{margin:0 calc(-1 * var(--gut))}
  .list:first-child{margin-top:calc(-1 * var(--gap))}
  @media (min-width:641px){
    table{table-layout:fixed}
    td{padding-block:4px}
    th:first-child,td:first-child{padding-left:var(--gut)}
  }
  @media (max-width:640px){tbody tr{padding-inline:var(--gut)}}
  .c-task{width:43%}.c-runs{width:22%}.c-bars{width:15%}.c-last{width:20%}
  tbody tr{cursor:pointer}
  tbody td{transition:background var(--fast)}
  tbody tr:hover td{background:var(--hov)}
  tbody tr.on td{background:var(--sel)}
  .task{display:flex;align-items:center;gap:12px;width:100%;min-width:0;padding:0;border:0;background:none;color:inherit;font:inherit;text-align:left;cursor:pointer}
  @media (pointer:coarse){.task{min-height:44px}}
  .stack-of{display:flex;flex-direction:column-reverse;align-items:center;flex:none;width:24px}
  .stack-of :global(.slab + .slab){margin-bottom:-10.5px;transition:margin .2s cubic-bezier(.3,1.5,.5,1)}
  tr:hover .stack-of :global(.slab + .slab){margin-bottom:-9px}
  .what{display:flex;flex-direction:column;min-width:0}
  .title,.cut,.under{display:block;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
  .title{font-weight:500}
  .last{overflow-wrap:anywhere}
  /* A count stays on one line with its word. */
  .part{display:inline-block;max-width:100%}
  .cut :global(.dot),.last :global(.dot){display:inline-block;margin-right:7px}
  .soft{color:var(--t2)}
  .amber{color:var(--wa)}
  .under{color:var(--t3);font-size:var(--f-2)}
  .group{display:flex;flex-direction:column;gap:6px}
  li.on{display:block;padding-block:8px 10px}
  .on ul{display:grid;gap:0 16px;grid-template-columns:repeat(auto-fill,minmax(min(220px,100%),1fr));max-height:300px;margin-top:4px;overflow-y:auto}
  .on a{display:block;padding:5px 0;overflow-wrap:anywhere}
  .tile{position:relative;padding-right:calc(var(--gut) + 26px)}
  .tile :global(svg){position:absolute;top:calc(50% - 7px);right:var(--gut);width:14px;height:14px;color:var(--t3)}
  .name{flex:0 1 340px;min-width:0;font-weight:500;overflow-wrap:anywhere}
  .line{flex:1 1 240px;display:flex;align-items:center;gap:7px;min-width:0;color:var(--t2)}
  .written a{flex:1 1 280px}
  .written .buttons{padding:5px var(--gut)}
  @media (prefers-reduced-motion:reduce){.stack-of :global(.slab + .slab){transition:none}}
</style>
