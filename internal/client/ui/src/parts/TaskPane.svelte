<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount, untrack } from "svelte";
  import { api, get, post } from "../lib/api";
  import { ruleWords } from "../lib/brake";
  import { locale, t, tn } from "../lib/i18n";
  import { recipients } from "../lib/routine";
  import { to } from "../lib/router";
  import { keeps } from "../lib/target.svelte";
  import type { ListedTask, OwnTaskLookStep, RoutineDetail, TaskBrake, TaskForm, TaskPlan, TaskRun, TaskSystemView, UndoThings } from "../lib/types";
  import { when } from "../lib/when";
  import { isOld, planOf, takeBack } from "../places/doing.svelte";
  import { follow } from "../places/follow.svelte";
  import { lists, over, ownId, runHref } from "../places/tasks";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import LeftOut from "./LeftOut.svelte";
  import MadePasswords from "./MadePasswords.svelte";
  import Pane from "./Pane.svelte";
  import RunSteps from "./RunSteps.svelte";
  import RunThings from "./RunThings.svelte";
  import Slab from "./Slab.svelte";
  import Switch from "./Switch.svelte";
  import UndoLeft from "./UndoLeft.svelte";
  import UndoPlan from "./UndoPlan.svelte";
  import Wait from "./Wait.svelte";

  /** One task beside the list: what it does step by step, when it runs and stops, and a run of it now. */
  let { row, open = $bindable(true), onchange }: { row: ListedTask; open?: boolean; /** A run ended or the task was turned on or off. */ onchange?: () => void } = $props();

  let form = $state.raw<TaskForm>();
  let routine = $state.raw<RoutineDetail>();
  let brake = $state.raw<TaskBrake>();
  let error = $state("");
  let loaded = $state(false);
  let gone = false;
  onDestroy(() => (gone = true));
  onMount(async () => {
    const task = row.task && encodeURIComponent(row.task);
    const fail = (e: unknown) => { error = (e as Error).message; };
    await Promise.all([
      task && !row.problem && get<TaskForm>(`/api/tasks/${task}`).then((f) => (form = f), fail),
      task && !row.problem && get<TaskBrake>(`/api/tasks/${task}/brake`).then((b) => (brake = b), () => {}),
      row.routine && get<RoutineDetail>(`/api/routines/${encodeURIComponent(row.routine)}`).then((r) => (routine = r), fail),
    ]);
    loaded = true;
  });

  /** steps are the sentences of the task, each with the key its part of a plan or a run is found by. */
  const steps = $derived.by((): { key?: string; title: string; note: string }[] => {
    const look = form?.look;
    if (look) {
      const said = (s: OwnTaskLookStep, key?: string) => ({ key, title: s.title, note: [...s.systems, ...(s.each || []), ...(s.if || [])].join(" · ") });
      // The steps for each thing of a list follow the step that goes through it.
      return look.steps.flatMap((s, i) => (s.off ? [] : [said(s, look.task.steps[i]?.key), ...(s.steps || []).filter((x) => !x.off).map((x) => said(x))]));
    }
    return (form?.steps_by_system || []).flatMap((s) => s.steps.filter((x) => x.on).map((x) => ({ key: s.stage, title: x.title, note: s.system })));
  });

  // What it asks for first is asked on its own page.
  const asks = $derived(!!form && !row.routine && (form.inputs.some((i) => i.required && i.default === undefined) || !!form.tables?.some((x) => x.given) || !!form.choose));

  let plan = $state.raw<TaskPlan>();
  let checking = $state<{ checked: number; of: number }>();
  let busy = $state(false);
  let checkedAgain = $state(false);
  let undoThings = $state.raw<UndoThings>();
  const progress = follow();
  const revert = takeBack(progress, (message) => (error = message));
  // A new check puts the run before it aside.
  let aside = $state.raw<TaskRun>();
  const run = $derived(progress.run && progress.run.id !== aside?.id ? progress.run : undefined);
  const running = $derived(!!run && !over(run));
  const blocked = $derived(!!plan?.brake || !!plan?.blocked?.length);
  const nothing = $derived(!!plan && !plan.report && !plan.changes);
  $effect(() => {
    if (run && over(run)) untrack(() => onchange?.());
  });

  async function read(): Promise<boolean> {
    const first = row.routine
      ? await post<TaskPlan>(`/api/routines/${encodeURIComponent(row.routine)}/check`, {})
      : await post<TaskPlan>(`/api/tasks/${encodeURIComponent(row.task!)}/preview`, { inputs: {} });
    const p = await planOf(first, (c) => (checking = c), () => gone);
    checking = undefined;
    if (p) plan = p;
    return !!p;
  }
  async function doing(f: () => Promise<void>) {
    if (busy) return;
    busy = true;
    error = "";
    try {
      await f();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
      checking = undefined;
    }
  }
  const check = () => doing(async () => {
    checkedAgain = false;
    revert.clear();
    plan = undefined;
    aside = progress.run;
    await read();
  });
  const start = () => doing(async () => {
    if (!plan || blocked) return;
    if (isOld(plan)) {
      // What is there now was not seen yet, so the yes was not for it.
      await read();
      checkedAgain = true;
      return;
    }
    progress.start(await post<TaskRun>("/api/tasks/run", { plan: plan.id }));
  });

  /** changed is how many things a step makes, changes or takes away, in a plan or a run. */
  function changed(key: string | undefined, systems: TaskSystemView[] | null | undefined): number | undefined {
    const mine = key ? (systems || []).filter((s) => s.stage === key && !s.off && !s.left_out) : [];
    if (!mine.length) return undefined;
    const states = ["will_make", "will_change", "made", "changed", "running"];
    return mine.reduce((n, s) => n + (s.things
      ? s.things.counts.filter((c) => states.includes(c.state)).reduce((m, c) => m + c.n, 0)
      : (s.steps || []).filter((x) => x.changes).flatMap((x) => x.items || []).filter((i) => !i.unchanged).length), 0);
  }

  /** halts says the task stopped at step i and waits. */
  const halts = (i: number) => !!row.stopped && !!row.approval && !plan && i === steps.length - 1;

  let on = $derived(row.on);
  async function flip(value: boolean) {
    error = "";
    on = value;
    try {
      await api("PUT", `/api/routines/${encodeURIComponent(row.routine!)}/on`, { on: value });
      onchange?.();
    } catch (e) {
      on = !value;
      error = (e as Error).message;
    }
  }

  const brakes = $derived.by(() => {
    const own = routine?.routine.do.find((d) => d.task?.id === row.task)?.task?.stop_if;
    return own?.length ? own.map(ruleWords) : (brake?.rules || []).map(ruleWords);
  });
  const works = $derived([...new Set([...(form?.steps_by_system || []).map((s) => s.system), ...(form?.look?.systems || []).map((s) => s.chosen || s.name)])].filter(Boolean));
  const result = $derived.by(() => {
    const said: string[] = [];
    for (const d of routine?.routine.do || []) {
      const r = d.result;
      if (r?.save) said.push(t("Saved in {folder}", { folder: r.save }));
      if (r?.email || d.tell?.email) said.push(t("By email to {people}", { people: recipients(r?.to || d.tell?.to, routine?.routine.inputs) || t("you") }));
      if (d.tell?.here) said.push(t("A notice in the app"));
    }
    return [...new Set(said)].join(" · ") || t("On its page, for 30 days");
  });
  const change = $derived(row.routine ? to("routine", row.routine) : row.own && row.task ? to("own-task", ownId(row.task)) : "");
  const n = (x: number) => x.toLocaleString(locale());
</script>

<Pane id="task-pane" title={row.name} bind:open>
  <p class="from">{row.script ? t("Took over from {script}", { script: row.script }) : row.own || row.routine ? t("Made in the app, without a script") : t("Comes with your systems")}</p>
  {#if row.problem}<p class="problem"><Dot state="bad" />{row.problem}</p>{/if}
  {#if row.approval}<p class="problem"><Dot state="warn" /><span>{row.stopped ? t("It stopped itself and waits for you.") : t("It waits for your OK.")} <a href={to("approvals", row.approval)}>{t("Look")}</a></span></p>{/if}

  <div class="buttons">
    {#if asks}<Button kind="primary" href={to("task", row.task!)}>{t("Fill in and check")}</Button>
    {:else if !row.problem && !running}
      {#if plan && !run && !blocked && !nothing}
        <Button kind="primary" disabled={busy} onclick={start}>{busy ? t("Starting…") : plan.report ? t("Run it") : tn(plan.changes, "Do this change", "Do these {n} changes", { n: n(plan.changes) })}</Button>
      {:else if row.task || row.routine}
        <Button kind={plan ? "secondary" : "primary"} disabled={busy || !loaded} onclick={check}>{busy ? t("Checking…") : plan ? t("Check again") : t("Check now")}</Button>
      {/if}
    {/if}
    {#if !asks && !row.routine && row.task && (row.task.startsWith("recipe:") || form?.routines?.length)}
      <Button href={to("task", row.task)}>{t("Open the task")}</Button>
    {/if}
    {#if change && keeps()}<Button href={change}>{t("Change")}</Button>{/if}
    {#if row.script && row.own && row.task && keeps()}<Button href={to("beside", ownId(row.task))}>{t("Beside the old script")}</Button>{/if}
  </div>
  {#if error}<ErrorBox text={error} />{/if}

  {#if run}
    <span class="sr" role="status">{progress.speech}</span>
    {#if lists(run.systems).length}<RunThings {run} bind:undo={undoThings} onrun={progress.start} />{/if}
    <RunSteps live={progress.live} systems={run.systems} onundothings={over(run) || run.state === "paused" ? (what) => (undoThings = what) : undefined} />
    <LeftOut of={run} />
    {#if over(run)}
      <p class="said">{run.state === "undone" ? t("Undone.") : run.summary}</p>
      {#if run.passwords && run.state !== "undone"}<MadePasswords {run} />{/if}
      {#if revert.asked}
        <div class="confirm" role="group" aria-label={t("Undo")}>
          <UndoPlan undo={revert.asked.answer} />
          <div class="buttons">
            <Button onclick={revert.keep}>{t("Keep the changes")}</Button>
            <Button kind="primary" disabled={revert.busy} onclick={revert.go}>{t("Undo them")}</Button>
          </div>
        </div>
      {/if}
      <UndoLeft undone={revert.done} />
      <div class="buttons">
        {#if run.can_undo && !revert.asked && !lists(run.systems).length}<Button disabled={revert.busy} onclick={() => revert.ask()}>{t("Take back")}</Button>{/if}
        <Button kind="quiet" href={runHref(run)}>{t("See all it did")}</Button>
      </div>
    {:else if run.state === "asked"}<p class="problem"><Dot state="warn" />{run.waits_for || t("It waits for your OK.")}</p>{/if}
  {:else}
    {#if steps.length}
      <ol class="steplist">
        {#each steps as s, i (i)}
          {@const got = changed(s.key, plan?.systems)}
          <li class={{ go: !!plan }}>
            <Slab state={halts(i) ? "wait" : busy ? "run" : "done"} />
            <span class="step"><span class="title">{s.title}</span>{#if s.note}<span class="note">{s.note}</span>{/if}{#if halts(i)}<span class="stop">{t("It stopped here, before any change.")}</span>{/if}</span>
            {#if got !== undefined}<span class="got">{n(got)}</span>{/if}
          </li>
        {/each}
      </ol>
    {/if}
    {#if checking?.of}<p class="quiet">{t("{n} of {of} checked", { n: n(checking.checked), of: n(checking.of) })}</p>{/if}
    <Wait on={busy && !checking?.of} what={t("Checking what would change. Nothing changes yet.")} kinds={["plan", "task"]} />
    {#if plan}
      <div class="said" role="status">
        {#if checkedAgain}<p>{t("The preview was older than 30 minutes, so incentru checked again.")}</p>{/if}
        {#if plan.brake}<p class="problem"><Dot state="warn" />{plan.brake}</p><p>{t("Nothing has changed.")}{#if row.task && !row.routine}{" "}<a href={to("task", row.task)}>{t("See what it would change")}</a>{/if}</p>
        {:else if nothing}<p>{t("Nothing needs to change.")}</p>
        {:else}<p>{plan.summary}{#if !plan.report}{" "}{t("Nothing has changed yet.")}{/if}</p>{/if}
      </div>
      {#each plan.blocked || [] as b, i (i)}<p class="problem"><Dot state="bad" />{b}</p>{/each}
      <LeftOut of={plan} />
    {/if}
  {/if}

  <dl class="kv">
    <dt>{t("Runs")}</dt><dd class="runs"><span>{row.when}</span>{#if row.routine && keeps()}<Switch label={t("{name} runs by itself", { name: row.name })} {on} onchange={flip} />{/if}</dd>
    {#if row.last?.run}<dt>{t("Last time")}</dt><dd><a href={to("run", row.last.run)}>{row.last.words} · {when(row.last.at)}</a></dd>{/if}
    {#if row.task}<dt>{t("Brake")}</dt><dd>{#each brakes as b, i (i)}<span>{b}</span>{:else}<span>{t("None")}</span>{/each}</dd>{/if}
    {#if works.length}<dt>{t("Works on")}</dt><dd>{works.join(", ")}</dd>{/if}
    <dt>{t("Result")}</dt><dd>{result}</dd>
  </dl>
</Pane>

<style>
  .from{margin-top:-8px;color:var(--t3)}
  .said{color:var(--t2)}
  .step{display:flex;flex-direction:column;min-width:0}
  .title{font-weight:500}
  .stop{color:var(--wa);font-size:var(--f-2)}
  .note{color:var(--t3);font-size:var(--f-2)}
  .got{font-weight:500;font-variant-numeric:tabular-nums;animation:ic-fade var(--in) both}
  .kv :global(.switch){margin:-5px 0}
  .kv{display:grid;grid-template-columns:72px minmax(0,1fr);gap:7px 10px;margin:0;padding-top:16px;border-top:1px solid var(--ln)}
  dt:has(+ .runs){align-self:center}
  dt{color:var(--t3)}
  dd{display:flex;flex-direction:column;margin:0;min-width:0;overflow-wrap:anywhere}
  .runs{flex-direction:row;align-items:center;justify-content:space-between;gap:10px}
</style>
