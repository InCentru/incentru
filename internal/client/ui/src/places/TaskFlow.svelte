<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount, tick } from "svelte";
  import { get, post } from "../lib/api";
  import { saveFile } from "../lib/copies";
  import { setDraft, setMade } from "../lib/draft";
  import { type Chosen, filled, sent, sentEach, slotFor, takeFilled, takeGroup, takePicked } from "../lib/picked";
  import { t, tn, locale } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, client, shownSystems, toast } from "../lib/store.svelte";
  import type { CopyFile, OwnTask, ReadyRoutine, TaskForm, TaskFormSystem, TaskPlan, TaskInput, TaskRun, TaskSuggestion, TaskUndo } from "../lib/types";
  import { placed } from "../lib/within";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import Input from "../parts/Input.svelte";
  import PickSystems from "../parts/PickSystems.svelte";
  import MadePasswords from "../parts/MadePasswords.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import RunSteps from "../parts/RunSteps.svelte";
  import ReportPage from "../parts/ReportPage.svelte";
  import Shown from "../parts/Shown.svelte";
  import Steps from "../parts/Steps.svelte";
  import TaskLook from "../parts/TaskLook.svelte";
  import Welcome from "../parts/Welcome.svelte";
  import { A_FEW, byPerson, changes, choosing, clientOf, chosen, count, csv, fillIn, leftOut, needed, over, overPeriod, ownId, permanent, perSystem, PICK, reportClient, routineFrom, routineSystems, runState, stages, systemKey, undoing } from "./tasks";

  type Stage = ReturnType<typeof stages>[number];
  type ChangeRow = ReturnType<typeof changes>[number];
  const id = app.route.arg || "";
  // The page the person came from, to go back to.
  const back = (() => {
    const [screen, name] = app.from.slice(1).split("/");
    if (screen === "find") return { href: app.from, label: t("Back to results") };
    if (screen === "person" || screen === "thing" || screen === "home" || screen === "people" || screen === "review") return { href: app.from, label: t("Back") };
    if (screen === "connections" && name) return { href: app.from, label: t("Back to {name}", { name: decodeURIComponent(name) }) };
    return { href: "#tasks", label: t("All tasks") };
  })();
  let form = $state.raw<TaskForm>();
  let missing = $state(false);
  let error = $state("");
  let busy = $state(false);
  let step = $state(0);

  let values = $state<Record<string, unknown>>({});
  /** The people the task runs for, when it was started for several. */
  const places = placed(() => id, () => form?.inputs || [], { get: (key) => values[key], set: (key, v) => (values[key] = v) });
  let group = $state.raw<Chosen[]>([]);
  let later = $state(false);
  let at = $state("");
  let stepsOn = $state<Record<string, boolean>>({});
  let systemsOn = $state<Record<string, boolean>>({});
  let plan = $state.raw<TaskPlan>();
  let checkedAgain = $state(false);
  let run = $state.raw<TaskRun>();
  let undo = $state.raw<TaskUndo>();
  let undone = $state.raw<TaskUndo>();
  let ready = $state.raw<ReadyRoutine>();
  let top = $state<HTMLElement>();
  let results = $state<HTMLElement>();
  let moreOpen = $state(false);

  onMount(async () => {
    const picked = takePicked(id);
    const given = takeFilled(id);
    const several = takeGroup(id);
    try {
      form = await get<TaskForm>(`/api/tasks/${encodeURIComponent(id)}`);
      app.title = form.title;
      for (const i of form.inputs) if (i.default !== undefined && !i.pick) values[i.key] = i.default;
      for (const i of form.inputs) if (given[i.key] !== undefined) values[i.key] = given[i.key];
      // Started from a person's or a thing's page: the first input that takes them is them.
      const slot = picked && slotFor(form.inputs, picked);
      if (picked && slot) {
        values[slot.key] = slot.many ? [picked] : picked;
        if (slot.more) moreOpen = true;
      }
      if (form.many) group = several;
      for (const s of form.steps_by_system) {
        systemsOn[systemKey(s)] = !form.choose;
        if (s.stage_optional) stepsOn["@" + s.stage] = !!s.stage_on;
        for (const st of s.steps) stepsOn[st.id] = st.on;
      }
      // Under a client, the task starts with that client's systems.
      await Promise.all([ask("connections", "/api/connections"), ask("clients", "/api/clients")]).catch(() => {});
      const shown = shownSystems();
      if (shown && !form.choose && !ownId(id) && systems.length > 1 && systems.some((s) => shown.has(s))) for (const s of systems) systemsOn[s] = shown.has(s);
      if (straight) step = 1;
      await places.start();
      // With nothing left to ask, the answer is there at once.
      if (onePage && canGoOn && (!form.inputs.length || slot)) find(false);
    } catch (e) {
      missing = true;
      error = (e as Error).message;
    }
    get<ReadyRoutine[] | null>("/api/routines/ready").then((r) => (ready = (r || []).find((x) => x.task === id && x.available)), () => {});
  });

  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => {
    clearTimeout(timer);
    clearTimeout(asking);
  });

  // A login and an address are suggested while the person types a name, and what they wrote
  // themselves is checked. A suggestion never replaces what they wrote.
  let suggestion = $state.raw<TaskSuggestion>();
  let suggested = $state.raw<Record<string, string>>({});
  let asked = "";
  let asking: ReturnType<typeof setTimeout> | undefined;
  /** typed are the inputs without the suggestions still standing in them. */
  const typed = () => {
    const all = inputs();
    for (const [key, v] of Object.entries(suggested)) if (all[key] === v) delete all[key];
    return all;
  };
  $effect(() => {
    if (!form?.suggests) return;
    const now = JSON.stringify(typed());
    if (now === asked) return;
    clearTimeout(asking);
    asking = setTimeout(suggest, 350);
  });
  async function suggest() {
    clearTimeout(asking);
    if (!form?.suggests) return;
    const body = typed();
    const now = JSON.stringify(body);
    if (now === asked) return;
    asked = now;
    try {
      const s = await post<TaskSuggestion>(`/api/tasks/${encodeURIComponent(id)}/suggest`, { inputs: body });
      if (now !== asked) return;
      // A system where the colleague has no account is left out, until the person ticks it.
      for (const name of suggestion?.missing || []) if (!s.missing?.includes(name)) systemsOn[name] = true;
      for (const name of s.missing || []) if (!suggestion?.missing?.includes(name)) systemsOn[name] = false;
      suggestion = s;
      suggested = fillIn(values, suggested, { login: s.login, email: s.email });
    } catch {
      asked = ""; // the check before the run says what is wrong
    }
  }
  function noteFor(i: TaskInput): { text: string; state: "ok" | "warn" } | undefined {
    if (!suggestion || (i.key !== "login" && i.key !== "email") || !filled(values[i.key])) return;
    const where = (suggestion.taken || []).filter((x) => x.input === i.key).map((x) => x.system);
    if (where.length) return { state: "warn", text: t("Already in use in {systems}", { systems: where.join(", ") }) };
    return { state: "ok", text: t("Free in all your systems") };
  }

  const who = $derived(form?.inputs.some((i) => i.pick === "person"));
  const chooses = $derived(!!form && choosing(form));
  /** Something that only looks and leaves nothing to choose: its form and its results on one page. */
  const optional = $derived((form ? stages(form) : []).filter((g) => g.optional));
  const onePage = $derived(!!form && !form.changes && !chooses && !optional.length);
  /** Something that only looks and asks nothing starts with which systems to look at. */
  const straight = $derived(!!form && chooses && !form.changes && !form.inputs.length && !optional.length);
  // The step at each place: 1, choosing what happens, is there only when something can be chosen.
  const stops = $derived(straight ? [1, 2] : chooses ? [0, 1, 2, 3] : [0, 2, 3]);
  const names = $derived([who ? t("Who") : t("Details"), t("What happens"), t("Check"), t("Done")]);
  // Making the same new person's accounts again helps nobody: only the ready-made routine, which
  // takes each new person from another system, does.
  const repeats = $derived((!form?.suggests || !!ready) && !group.length && !form?.written);
  const canGoOn = $derived(!!form && form.inputs.every((i) => !i.required || !needed(i, stepsOn) || filled(values[i.key]) || (i.key === form!.many && group.length > 0)) && (!later || !!at));
  const shownInputs = $derived((form?.inputs || []).filter((i) => !i.more && needed(i, stepsOn) && !(group.length && i.key === form?.many)));
  const moreInputs = $derived((form?.inputs || []).filter((i) => i.more && needed(i, stepsOn)));
  // An action picks people and things from its own system only.
  const system = $derived(id.startsWith("action:") ? form?.steps_by_system[0]?.system : undefined);
  const own = ownId(id);
  /** The systems of a task nobody made, by name, and the ticked ones. */
  const systems = $derived(own || !form ? [] : form.steps_by_system.map((s) => s.system));
  const ticked = $derived(systems.filter((s) => systemsOn[s]));
  const clientIds = $derived(new Map((answers().connections || []).map((c) => [c.name, c.client])));
  const clientOn = $derived(systems.length > 1 ? clientOf(ticked, systems, answers().clients || [], (s) => clientIds.get(s)) : "");
  const manyToPick = $derived(systems.length > PICK);
  /** The optional steps of many systems, each once for all the systems that have it. */
  const steps = $derived.by(() => {
    const out: { title: string; final: boolean; ids: string[] }[] = [];
    for (const st of manyToPick ? form!.steps_by_system.flatMap((s) => s.steps) : []) {
      if (!st.optional) continue;
      const row = out.find((x) => x.title === st.title);
      if (row) row.ids.push(st.id);
      else out.push({ title: st.title, final: st.changes && st.undo === "no", ids: [st.id] });
    }
    return out;
  });
  /**
   * where is which systems the request names: only the ticked ones, so one added in the meantime is
   * out. A report also tells of people, whom systems without a part in it list: it takes the client.
   */
  const where = () => {
    if (overPeriod(form!)) {
      const whose = reportClient(ticked, systems, clientOn, client(), shownSystems());
      return whose ? { client: whose } : {};
    }
    if (systems.length < 2) return {};
    return { only: ticked };
  };
  const groupsOf = $derived(form ? stages(form) : []);
  /** offIn says a system's steps are left out. */
  const offIn = (g: Stage, sys: TaskFormSystem) => g.systems.length > 1 && !systemsOn[systemKey(sys)];
  const rows = $derived(plan ? byPerson(plan.systems).map((g) => ({ ...g, rows: oneLine(changes(g.systems)) })).filter((g) => g.rows.length) : []);
  const notOn = $derived((plan?.systems || []).filter((s) => s.left_out));
  const left = $derived(plan ? leftOut(plan.systems) : []);
  const whenText = $derived(plan?.at ? new Date(plan.at).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" }) : at ? new Date(at).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" }) : "");

  /** oneLine is a line for each system once there are more than a few. */
  function oneLine(list: ChangeRow[]): ChangeRow[] {
    return !own && new Set(list.map((r) => r.system)).size > A_FEW ? perSystem(list) : list;
  }

  const inputs = () => Object.fromEntries((form?.inputs || []).filter((i) => filled(values[i.key]) && needed(i, stepsOn)).map((i) => [i.key, sent(i, values[i.key])]));

  async function show(n: number) {
    step = n;
    error = "";
    await tick();
    top?.scrollIntoView({ block: "start" });
  }

  async function check(): Promise<boolean> {
    busy = true;
    error = "";
    try {
      plan = await post<TaskPlan>(`/api/tasks/${encodeURIComponent(id)}/preview`, { inputs: inputs(), steps: stepsOn, systems: systemsOn, each: group.length ? sentEach(group) : undefined, ...where() });
      return true;
    } catch (e) {
      error = (e as Error).message;
      // A problem names its field: one under More options must be in sight.
      if (moreInputs.some((i) => error.includes(i.label))) moreOpen = true;
      return false;
    } finally {
      busy = false;
    }
  }
  async function toCheck() {
    if (await check()) show(2);
  }
  /** nowhere are the systems the picked person has no account in, for a task that asks for the systems. */
  let nowhere = $state.raw(new Set<string>());
  let lookedFor = "";
  /** place finds where the picked person has an account, so that only those systems can be ticked. */
  async function place() {
    const input = form?.choose && !group.length && form.inputs.find((i) => i.pick === "person" && i.required);
    const person = (input && (values[input.key] as { id?: string } | undefined)?.id) || "";
    if (!form?.choose || person === lookedFor) return;
    // The systems ticked for one person are not ticked for the next.
    if (lookedFor) for (const s of systems) systemsOn[s] = false;
    lookedFor = person;
    nowhere = new Set();
    if (!person) return;
    try {
      const p = await get<{ accounts: { system: string }[] | null }>(`/api/people/${encodeURIComponent(person)}`);
      const there = new Set((p.accounts || []).map((a) => a.system));
      const left = systems.filter((s) => there.has(s));
      if (!left.length) return;
      nowhere = new Set(systems.filter((s) => !there.has(s)));
      for (const s of nowhere) systemsOn[s] = false;
      if (left.length === 1) systemsOn[left[0]] = true;
    } catch {
      /* the check before the run says where there is no account */
    }
  }
  /** find shows the results under the form, and goes to them when the person asked for them. */
  async function find(go = true) {
    if (!(await check()) || !go) return;
    await tick();
    results?.focus({ preventScroll: true });
    results?.scrollIntoView({ block: "nearest" });
  }
  async function next(e: SubmitEvent) {
    e.preventDefault();
    if (busy || !canGoOn) return;
    await suggest();
    if (onePage) find();
    else if (chooses) {
      await place();
      show(1);
    }
    else toCheck();
  }

  async function start() {
    if (!plan) return;
    busy = true;
    error = "";
    try {
      // A plan is kept for 30 minutes: an older one is checked again first.
      if (new Date(plan.expires).getTime() <= Date.now()) {
        if (!(await check())) return;
        checkedAgain = true;
        busy = true;
        if (rows.length || plan.blocked?.length) return;
      }
      run = await post<TaskRun>("/api/tasks/run", { plan: plan.id, at: later && at ? new Date(at).toISOString() : undefined });
      show(3);
      follow();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  // While steps run, the run is read again until it is over; a step waiting for an OK is read less often.
  function follow() {
    clearTimeout(timer);
    if (!run || over(run) || run.state === "scheduled") return;
    timer = setTimeout(async () => {
      try {
        run = await get<TaskRun>(`/api/runs/${encodeURIComponent(run!.id)}`);
      } catch {
        /* tried again next time */
      }
      follow();
    }, run.state === "waiting" ? 5000 : 1500);
  }

  async function askUndo() {
    if (!run) return;
    busy = true;
    try {
      undo = await post<TaskUndo>(`/api/runs/${encodeURIComponent(run.id)}/undo`, { preview: true });
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function doUndo(steps: string[] = []) {
    if (!run) return;
    busy = true;
    try {
      undone = await post<TaskUndo>(`/api/runs/${encodeURIComponent(run.id)}/undo`, { steps });
      run = undone.run;
      undo = undefined;
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  async function routine() {
    if (!form) return;
    if (ready && !ready.on && !(ready.inputs || []).some((i) => i.required && i.default === undefined)) {
      try {
        await post("/api/routines", { ready: ready.key, ask_first: true });
        toast(t("{name} is on. It will ask you before it changes anything.", { name: ready.name }));
        location.hash = "#routines";
      } catch (e) {
        error = (e as Error).message;
      }
      return;
    }
    if (ready?.on && ready.id) {
      location.hash = to("routine", ready.id);
      return;
    }
    if (ready) {
      location.hash = "#routines";
      return;
    }
    setDraft(routineFrom(form, inputs(), new Date(), chosen(form, stepsOn), routineSystems(form, systemsOn, clientOn)));
    location.hash = to("routine", "new");
  }

  /** keep makes a task of the person's own of what just ran. */
  async function keep() {
    if (!run) return;
    busy = true;
    error = "";
    try {
      setMade(await post<OwnTask>("/api/own-tasks/from-runs", { runs: [run.id] }));
      location.hash = to("own-task", "new");
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  /** saveReport saves the report's page as a file, with people's details replaced. */
  async function saveReport(format: "pdf" | "xlsx") {
    if (!plan) return;
    busy = true;
    error = "";
    try {
      const f = await post<CopyFile>("/api/copies", { source: { report: plan.id }, format });
      saveFile(f);
      toast(t("Saved in Downloads: {name}", { name: f.name }));
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  /** save writes the report's tables to a file the person keeps. */
  function save() {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([csv(plan?.results || [])], { type: "text/csv" }));
    a.download = `${(form?.title || "report").replace(/[^\p{L}\p{N} _-]+/gu, "")}.csv`;
    a.click();
    URL.revokeObjectURL(a.href);
  }
</script>

{#snippet stopped(p: TaskPlan)}
  {#each p.cut || [] as c, i (i)}<p class="problem"><Dot state="warn" />{c}</p>{/each}
  {#each p.blocked || [] as b, i (i)}<p class="problem"><Dot state="bad" />{b}</p>{/each}
  {#if notOn.length > A_FEW}
    <details class="more">
      <summary>{tn(notOn.length, "Not on {n} system", "Not on {n} systems")}</summary>
      <ul class="inner">{#each notOn as s, i (i)}<li class="quiet">{s.for ? s.for.name + " · " : ""}{s.system}: {s.left_out}</li>{/each}</ul>
    </details>
  {:else}
    {#each notOn as s, i (i)}<p class="quiet">{s.for ? s.for.name + " · " : ""}{s.system}: {s.left_out}</p>{/each}
  {/if}
{/snippet}
{#snippet found(p: TaskPlan)}
  {#if !onePage}<h2>{t("Here is what incentru found.")}</h2>{/if}
  {#if p.page}
    <ReportPage page={p.page} />
  {:else}
    {#each p.results || [] as r, i (i)}<Shown shown={r} named={!(p.results?.length === 1 && r.label === form?.title)} />{/each}
  {/if}
  {@render stopped(p)}
{/snippet}
{#snippet keepIt(p: TaskPlan)}
  {#if p.page}
    <Button disabled={busy} onclick={() => saveReport("pdf")}>{t("Save as PDF")}</Button>
    <Button disabled={busy} onclick={() => saveReport("xlsx")}>{t("Save as a spreadsheet")}</Button>
  {:else if p.results?.length}
    <Button onclick={save}>{t("Save as a file")}</Button>
  {/if}
  {#if !form?.written}<Button onclick={routine}>{t("Make it a routine")}</Button>{/if}
{/snippet}
{#snippet replaced(p: TaskPlan)}
  {#if p.page}<p class="quiet">{t("Names and email addresses in the file are replaced. You can put them back on this computer from Copy safely.")}</p>{/if}
{/snippet}

{#if missing}
  <PageHeader title={t("This task is not here")} line={t("The system that offered it may be gone, or no longer offers it.")} />
  <ErrorBox text={error} />
  <div class="buttons"><Button href="#tasks">{t("All tasks")}</Button></div>
{:else if form}
  <div class="top" bind:this={top}>
    <a class="back" href={back.href}><Icon name="back" size={18} />{back.label}</a>
    <PageHeader title={form.title} line={form.description || (form.changes ? t("Nothing changes until you say yes.") : "")} />
    {#if form.written && step === 0}
      <p class="quiet">{t("Your AI tool wrote this. Save it to keep it and run it again without an AI tool.")}</p>
      {#if form.look}<section class="panel"><TaskLook look={form.look} /></section>{/if}
      <div class="buttons"><Button href={to("own-task", id)}>{t("Save it as your task")}</Button></div>
    {/if}
    {#if own && step === 0}<div class="buttons"><Button href={to("own-task", own)}>{t("Change this task")}</Button></div>{/if}
    {#if !onePage}<Steps steps={stops.map((s) => names[s])} now={stops.indexOf(step)} />{/if}
  </div>

  {#if error}<ErrorBox text={error} />{/if}

  {#if step === 0}
    {#if !onePage || form.inputs.length}
    <form class="panel" onsubmit={next}>
      {#if group.length}
        <div class="group">
          <h3>{tn(group.length, "For {n} person", "For {n} people")}</h3>
          <ul>
            {#each group as p (p)}
              <li>
                <span>{p.item.title}{#if p.systems}<span class="note">{p.systems.join(", ")}</span>{/if}</span>
                {#if group.length > 1}<Button kind="quiet" label={t("Leave out {name}", { name: p.item.title })} onclick={() => (group = group.filter((x) => x !== p))}>{t("Leave out")}</Button>{/if}
              </li>
            {/each}
          </ul>
        </div>
      {/if}
      {#if optional.length}
        <fieldset>
          <legend>{t("What should happen?")}</legend>
          {#each groupsOf as g, n (g.key)}
            <label class="choice" class:off={!g.optional}><input type="checkbox" bind:checked={() => !g.optional || stepsOn["@" + g.key], (on) => (stepsOn["@" + g.key] = on)} disabled={!g.optional} />
              <span class="what"><span>{n + 1}. {g.title}</span><span class="note">{g.systems.map((s) => s.system).join(", ")}</span></span></label>
          {/each}
        </fieldset>
      {/if}
      {#each shownInputs as input (input.key)}
        <Input {input} system={input.system || system} note={noteFor(input)} id={"in-" + input.key} task={id} place={values[input.within || ""]} onchange={() => places.changed(input.key)} bind:value={values[input.key]} />
      {/each}
      {#if moreInputs.length}
        <details class="more" bind:open={moreOpen}>
          <summary>{t("More options")}</summary>
          <div class="inner">
            {#each moreInputs as input (input.key)}
              <Input {input} system={input.system || system} id={"in-" + input.key} task={id} place={values[input.within || ""]} onchange={() => places.changed(input.key)} bind:value={values[input.key]} />
            {/each}
          </div>
        </details>
      {/if}
      {#if !form.inputs.length}
        <p class="quiet">{t("This task needs nothing from you. Go on to see what it will do.")}</p>
      {/if}
      {#if form.can_schedule && !onePage && !form.starts}
        <fieldset>
          <legend>{t("When?")}</legend>
          <label class="choice"><input type="radio" name="when" checked={!later} onchange={() => (later = false)} />{t("Now")}</label>
          <label class="choice"><input type="radio" name="when" checked={later} onchange={() => (later = true)} />{t("Later: pick a date and time")}</label>
          {#if later}<input class="in at" type="datetime-local" bind:value={at} aria-label={t("Date and time")} />{/if}
        </fieldset>
      {/if}
      <div class="buttons">
        <Button kind="primary" size="large" type="submit" disabled={!canGoOn || busy}>
          {onePage ? (busy ? t("Looking…") : t("Show")) : chooses ? t("Next") : form.report ? t("Next: see the results") : t("Next: check the changes")}
        </Button>
        {#if form.for_list && !group.length}<Button href={to("task-list", id)}>{t("Do it for a list")}</Button>{/if}
        {#each group.length ? [] : form.lists || [] as l (l.id)}<Button href={to("task-list", l.id)}>{t("Do it for a list in {system}", { system: l.system })}</Button>{/each}
      </div>
    </form>
    {/if}
    {#if onePage && plan}
      <section class="panel results" tabindex="-1" bind:this={results} aria-label={t("Results")} aria-busy={busy}>
        {@render found(plan)}
        <div class="buttons">{@render keepIt(plan)}</div>
        {@render replaced(plan)}
      </section>
    {:else if onePage && !form.inputs.length}
      <p class="quiet" role="status">{busy ? t("Looking…") : ""}</p>
    {/if}
  {:else if step === 1}
    <section class="panel">
      <h2>{manyToPick || form.choose ? t("On which systems?") : t("What should happen?")}</h2>
      {#if manyToPick}
        <PickSystems systems={systems.filter((s) => !nowhere.has(s))} bind:on={systemsOn} clients={answers().clients || []} of={(s) => clientIds.get(s)} />
        {#if steps.length}
          <fieldset>
            <legend>{t("What should happen?")}</legend>
            {#each steps as st (st.title)}
              <label class="choice"><input type="checkbox" checked={st.ids.every((i) => stepsOn[i])} onchange={(e) => { for (const i of st.ids) stepsOn[i] = e.currentTarget.checked; }} />
                <span class="what"><span>{st.title}</span>{#if st.final}<span class="note">{t("Can't be undone")}</span>{/if}</span></label>
            {/each}
          </fieldset>
        {/if}
      {/if}
      {#each manyToPick ? [] : groupsOf as g, n (g.key)}
      {#if !g.optional || stepsOn["@" + g.key]}
      {@const several = g.systems.length > 1}
      {#if g.key}<h3 class="stage">{n + 1}. {g.title}{#if !several}<span class="note">{g.systems[0].system}</span>{/if}</h3>{/if}
      <!-- A step of a person's own task that leaves nothing to choose is said by its title alone. -->
      {#each g.key && !several && !g.systems[0].steps.some((s) => s.optional) ? [] : g.systems as sys (sys.system)}
        <fieldset class="system">
          {#if several}
            <label class="choice head"><input type="checkbox" bind:checked={systemsOn[systemKey(sys)]} disabled={nowhere.has(sys.system)} />{sys.system}</label>
            {#if nowhere.has(sys.system)}<p class="quiet">{t("No account here")}</p>{/if}
          {:else if !g.key}
            <legend class="head">{sys.system}</legend>
          {/if}
          {#if several && suggestion?.missing?.includes(sys.system)}<p class="quiet">{t("The colleague has no account here.")}</p>{/if}
          {#each sys.steps as st (st.id)}
            <label class="choice" class:off={offIn(g, sys)}>
              <input type="checkbox" bind:checked={stepsOn[st.id]} disabled={!st.optional || offIn(g, sys)} />
              <span class="what">
                <span>{st.title}</span>
                {#if st.wait_days}<span class="note">{tn(st.wait_days, "After {n} day", "After {n} days")}</span>{/if}
                {#if st.changes && st.undo === "no"}<span class="note">{t("Can't be undone")}</span>{/if}
              </span>
            </label>
          {/each}
        </fieldset>
      {/each}
      {/if}
      {/each}
      <div class="buttons">
        {#if !straight}<Button onclick={() => show(0)}>{t("Back")}</Button>{/if}
        <Button kind="primary" size="large" disabled={busy || (systems.length > 1 && !ticked.length)} onclick={toCheck}>{form.report ? t("Next: see the results") : t("Next: check the changes")}</Button>
      </div>
    </section>
  {:else if step === 2 && plan}
    <section class="panel">
      {#if !plan.report}<h2>{plan.summary || count(plan)}</h2>{/if}
      {#if checkedAgain}<p class="quiet">{t("The preview was older than 30 minutes, so incentru checked again.")}</p>{/if}
      {#if plan.report}
        {@render found(plan)}
      {:else}
        <p class="quiet">{t("Nothing has changed yet. incentru checked each one with the system first.")}</p>
        {#if rows.length}
          <div class="scroll">
            <table>
              <thead><tr><th scope="col">{t("System")}</th><th scope="col">{t("What")}</th><th scope="col">{t("Now")}</th><th scope="col">{t("After")}</th></tr></thead>
              <tbody>
                {#each rows as g (g.n)}
                {#if g.name}<tr class="who"><th scope="rowgroup" colspan="4">{g.name}</th></tr>{/if}
                {#each g.rows as r, i (i)}
                  <tr>
                    <td data-label={t("System")}>{r.system}</td>
                    <td data-label={t("What")}>{r.what}{#if r.problem}<span class="problem"><Dot state="warn" />{r.problem}</span>{/if}</td>
                    <td data-label={t("Now")}>{r.now}</td>
                    <td data-label={t("After")}>{r.after}</td>
                  </tr>
                {/each}
                {/each}
              </tbody>
            </table>
          </div>
        {:else}
          <p>{t("Nothing needs to change.")}</p>
        {/if}
        {#if plan.at}<p>{t("It runs on {when}, while incentru is open.", { when: whenText })}</p>{/if}
        {#each left as l, i (i)}<p class="quiet">{t("Left out in {system}: administrator rights ({names})", { system: l.system, names: l.names })}</p>{/each}
        {#each plan.results || [] as r, i (i)}<Shown shown={r} />{/each}
        {@render stopped(plan)}
      {/if}
      {#if !plan.report && permanent(plan.systems)}<p class="problem"><Dot state="warn" />{t("Can't be undone")}</p>{/if}
      {#if !plan.report}
        {@const undo = undoing(plan.systems)}
        {#if undo === "all"}<p class="quiet">{t("You can undo each change from Activity for 30 days.")}</p>
        {:else if undo === "some"}<p class="quiet">{t("You can undo some of the changes from Activity for 30 days. The others can't be undone from here.")}</p>
        {:else if !permanent(plan.systems) && plan.changes}<p class="quiet">{t("These changes can't be undone from here.")}</p>{/if}
      {/if}
      <div class="buttons">
        <Button onclick={() => show(chooses ? 1 : 0)}>{t("Back")}</Button>
        {#if plan.report}
          {@render keepIt(plan)}
          <Button kind="primary" size="large" href={back.href}>{t("Done")}</Button>
        {:else}
          <Button kind="primary" size="large" disabled={busy || !!plan.blocked?.length || !plan.changes} onclick={start}>
            {plan.at || (later && at) ? t("Schedule for {when}", { when: whenText }) : tn(plan.changes, "Make the change", "Make the {n} changes")}
          </Button>
        {/if}
      </div>
      {@render replaced(plan)}
    </section>
  {:else if step === 3 && run}
    <section class="panel">
      <h2>
        {#if run.state === "scheduled"}{t("Planned for {when}.", { when: whenText || new Date(run.at || "").toLocaleString(locale()) })}
        {:else if run.state === "running"}{t("Working on it…")}
        {:else if runState(run) === "failed"}{t("Some changes didn't work.")}
        {:else if run.state === "waiting"}{t("Some changes wait for your OK.")}
        {:else if run.state === "undone"}{t("Undone.")}
        {:else}{t("Done.")} {run.summary}{/if}
      </h2>
      {#if run.state === "waiting"}<p><a href="#approvals">{t("See what waits for your OK")}</a></p>{/if}
      {#if run.passwords && run.state !== "undone"}<MadePasswords {run} />{/if}
      {#each run.cut || [] as c, i (i)}<p class="problem"><Dot state="warn" />{c}</p>{/each}
      <RunSteps systems={run.systems} />
      {#if run.welcome}<Welcome welcome={run.welcome} id={run.id} />{/if}
      {#each (!form.own && run.results) || [] as r, i (i)}<Shown shown={r} />{/each}
      {#if undo}
        <div class="confirm" role="group" aria-label={t("Undo")}>
          <h3>{t("Undo will do this:")}</h3>
          <ul>{#each undo.steps || [] as s (s.id)}<li>{s.for ? s.for.name + " · " : ""}{s.system} · {s.preview?.summary || s.title}{#if s.message} <span class="quiet">{s.message}</span>{/if}</li>{/each}</ul>
          <div class="buttons">
            <Button onclick={() => (undo = undefined)}>{t("Keep the changes")}</Button>
            <Button kind="primary" disabled={busy} onclick={() => doUndo()}>{t("Undo them")}</Button>
          </div>
        </div>
      {/if}
      <!-- The steps above already say which were undone: only what could not be undone is repeated here. -->
  {#if undone?.steps?.some((s) => !s.ok)}
        <ul class="undone">{#each undone.steps.filter((s) => !s.ok) as s (s.id)}<li><Dot state="bad" />{s.for ? s.for.name + " · " : ""}{s.system} · {s.title}: {s.message || t("Couldn't undo it")}</li>{/each}</ul>
      {/if}
      {#if repeats && over(run) && run.state !== "undone"}
        <p class="quiet">{ready && !ready.on ? t("Next time, should incentru prepare this by itself? It will still ask you first.") : t("Should incentru do this by itself next time? It will still ask you first.")}</p>
      {/if}
      <div class="buttons">
        {#if repeats && over(run) && run.state !== "undone"}<Button onclick={routine}>{t("Make it a routine")}</Button>{/if}
        {#if form.written}<Button href={to("own-task", id)}>{t("Save it as your task")}</Button>{/if}
        {#if !form.own && !group.length && !form.alone && over(run) && run.state !== "undone"}<Button disabled={busy} onclick={keep}>{t("Save as a task")}</Button>{/if}
        {#if run.can_undo && !undo}<Button disabled={busy} onclick={askUndo}>{tn(plan?.changes || 0, "Undo the change", "Undo the {n} changes")}</Button>{/if}
        {#if run.state === "scheduled"}<Button href={to("run", run.id)}>{t("See or cancel it")}</Button>{/if}
        <Button kind="primary" size="large" href="#home">{t("Back to Home")}</Button>
      </div>
    </section>
  {/if}
{/if}

<style>
  .top{display:flex;flex-direction:column;gap:22px;scroll-margin-top:24px}
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  h2{font-size:20px;font-weight:600}
  h3{font-size:16px;font-weight:600}
  fieldset{display:flex;flex-direction:column;gap:12px;margin:0;padding:0;border:0}
  legend{margin-bottom:12px;font-size:16px;font-weight:500}
  .system{padding:18px 20px;border:1px solid var(--border);border-radius:14px}
  .head{font-weight:600}
  .stage{display:flex;align-items:baseline;gap:14px}
  .stage .note{font-weight:400}
  .more > summary{width:fit-content;min-height:44px;padding:10px 0;font-weight:500;cursor:pointer}
  .more .inner{display:flex;flex-direction:column;gap:18px;padding-top:8px}
  .results{scroll-margin-top:24px}
  .results:focus{outline:none}
  .choice{display:flex;align-items:flex-start;gap:14px;font-size:16px;cursor:pointer}
  .choice.off{opacity:.55}
  .what{display:flex;flex-direction:column;gap:2px}
  .note{color:var(--text-2);font-size:14px}
  .at{max-width:320px}
  .scroll{overflow-x:auto;border:1px solid var(--border);border-radius:12px}
  table{width:100%;border-collapse:collapse;font-size:15px}
  th,td{padding:12px 16px;text-align:left;vertical-align:top;border-top:1px solid var(--border);overflow-wrap:anywhere}
  th{border-top:0;color:var(--text-2);font-weight:500;background:var(--surface-2)}
  @media (max-width:640px){
    .scroll{overflow:visible}
    thead{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
    tr{display:block;padding:8px 0;border-top:1px solid var(--border)}
    tbody tr:first-child{border-top:0}
    td{display:grid;grid-template-columns:96px 1fr;gap:12px;padding:4px 16px;border-top:0}
    td::before{content:attr(data-label);color:var(--text-2)}
  }
  .who th{border-top:1px solid var(--border);color:var(--text);font-weight:600}
  @media (max-width:640px){
    .who{padding:0}
    .who th{display:block;border-top:0}
  }
  .group{display:flex;flex-direction:column;gap:8px}
  .group ul{display:flex;flex-direction:column;max-height:320px;overflow-y:auto;border:1px solid var(--border);border-radius:14px}
  .group li{display:flex;align-items:center;justify-content:space-between;gap:12px;min-height:52px;padding:4px 16px}
  .group li + li{border-top:1px solid var(--border)}
  .group .note{display:block}
  .problem{display:flex;align-items:center;gap:8px;margin-top:4px;color:var(--text-2);font-size:14px}
  .confirm{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border-strong);border-radius:14px;background:var(--surface-2)}
  .confirm ul{display:flex;flex-direction:column;gap:6px;padding-left:4px}
  .undone{display:flex;flex-direction:column;gap:8px}
  .undone li{display:flex;align-items:center;gap:8px}
</style>
