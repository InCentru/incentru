<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount, tick } from "svelte";
  import { get, post } from "../lib/api";
  import { need, pageOf } from "../lib/parts.svelte";
  import { yours } from "../lib/own";
  import type { BrakeRun } from "../lib/approvals";
  import { saveFile } from "../lib/copies";
  import { setDraft, setMade } from "../lib/draft";
  import { type Chosen, filled, sent, sentEach, slotFor, takeFilled, takeGroup, takePicked } from "../lib/picked";
  import { t, tn, locale } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, client, shownSystems, toast } from "../lib/store.svelte";
  import { sure } from "../lib/sure.svelte";
  import type { CopyFile, OwnTask, OwnTaskLook, ReadyRoutine, TaskBrake, TaskForm, TaskFormStep, TaskFormSystem, TaskPlan, TaskInput, TaskRun, TaskSuggestion, UndoThings } from "../lib/types";
  import { placed } from "../lib/within";
  import { keeps } from "../lib/target.svelte";
  import { names as listed } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import ChangeLines from "../parts/ChangeLines.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Input from "../parts/Input.svelte";
  import PickSystems from "../parts/PickSystems.svelte";
  import RunChart from "../parts/RunChart.svelte";
  import LeftOut from "../parts/LeftOut.svelte";
  import MadePasswords from "../parts/MadePasswords.svelte";
  import Offer from "../parts/Offer.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import { isOld, planOf, takeBack } from "./doing.svelte";
  import { follow } from "./follow.svelte";
  import RunSteps from "../parts/RunSteps.svelte";
  import RunThings from "../parts/RunThings.svelte";
  import Things from "../parts/Things.svelte";
  import ReportPage from "../parts/ReportPage.svelte";
  import Shown from "../parts/Shown.svelte";
  import Steps from "../parts/Steps.svelte";
  import TableRows from "../parts/TableRows.svelte";
  import TaskLook from "../parts/TaskLook.svelte";
  import UndoLeft from "../parts/UndoLeft.svelte";
  import UndoPlan from "../parts/UndoPlan.svelte";
  import Welcome from "../parts/Welcome.svelte";
  import { givenRows, type Rows } from "./tables";
  import { already, changes, csv, perSystem } from "./changes";
  import { A_FEW, byPerson, choosing, clientOf, chosen, count, fillIn, foundAfter, lacking, leftOut, lists, made, needed, over, overPeriod, ownId, permanent, PICK, reportClient, routineFrom, routineSystems, runState, stages, systemKey, undoable, undoing } from "./tasks";
  import Wait from "../parts/Wait.svelte";

  type Stage = ReturnType<typeof stages>[number];
  type ChangeRow = ReturnType<typeof changes>[number];
  const id = app.route.arg || "";
  /** The action, as "<system>:<action>", when it is one the person added. */
  const added = /^action:.*:own_[^:]*$/.test(id) ? id.slice("action:".length) : "";
  let offering = $state(false);
  // The page the person came from, to go back to.
  const back = (() => {
    const [screen, name] = app.from.slice(1).split("/");
    if (screen === "find") return { href: app.from, label: t("Back to results") };
    if (screen === "person" || screen === "thing" || screen === "people" || screen === "review") return { href: app.from, label: t("Back") };
    if (screen === "connections" && name) return { href: app.from, label: decodeURIComponent(name) };
    return { href: "#tasks", label: t("All tasks") };
  })();
  let form = $state.raw<TaskForm>();
  let missing = $state(false);
  let error = $state("");
  let busy = $state(false);
  let step = $state(0);

  let values = $state<Record<string, unknown>>({});
  const places = placed(() => id, () => form?.inputs || [], { get: (key) => values[key], set: (key, v) => (values[key] = v) });
  /** The people the task runs for, when it was started for several. */
  let group = $state.raw<Chosen[]>([]);
  /** The rows given for the task's tables, by the table's key. */
  let rowsFor = $state.raw<Record<string, Rows | undefined>>({});
  /** The tables read from a system that take a file this time. */
  let byFile = $state<Record<string, boolean>>({});
  /** Which things of its lists the task takes. */
  let which = $state<"all" | "first" | "one" | "failed">("all");
  let rowID = $state("");
  let later = $state(false);
  let at = $state("");
  let stepsOn = $state<Record<string, boolean>>({});
  let systemsOn = $state<Record<string, boolean>>({});
  let plan = $state.raw<TaskPlan>();
  /** Things are being left out of the plan or taken back, so it is about to change. */
  let leaving = $state(false);
  /** What its last runs were to change, when the plan is over the task's rules. */
  let lastRuns = $state.raw<BrakeRun[]>([]);
  let checking = $state.raw<TaskPlan["checking"]>();
  let undoThings = $state.raw<UndoThings>();
  let checkedAgain = $state(false);
  /** Things were left out of the plan before this one, which has them again. */
  let backIn = $state(false);
  /** The person tried the task with one thing. */
  let triedOne = $state(false);
  const progress = follow();
  const revert = takeBack(progress, (message) => (error = message));
  const run = $derived(progress.run);
  let ready = $state.raw<ReadyRoutine>();
  const recipe = id.startsWith("recipe:") ? id.slice(7) : "";
  /** Its steps are what differs, so they are known, and can be chosen, once it was checked. */
  const upToDate = recipe === "up_to_date";
  const builtIn = recipe === "someone_joining" || recipe === "administrators" || upToDate;
  let reading = $state(false);
  let file = $state.raw<OwnTaskLook>();
  let opening = $state(false);
  let openError = $state("");

  async function how() {
    reading = !reading;
    if (!reading || builtIn || file || opening) return;
    opening = true;
    openError = "";
    try {
      file = await get<OwnTaskLook>("/api/ready-tasks/" + encodeURIComponent(recipe));
    } catch (e) {
      openError = (e as Error).message;
    } finally {
      opening = false;
    }
  }

  function copy(look: OwnTaskLook) {
    setMade({ id: "", task: look.task, forms: [] });
    location.hash = to("own-task", "new");
  }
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
      if (form.routines?.length) void need("ready", () => !gone);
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
      if (shown && !form.choose && !fixed && systems.length > 1 && systems.some((s) => shown.has(s))) for (const s of systems) systemsOn[s] = shown.has(s);
      if (straight) step = 1;
      await places.start();
      // With nothing left to ask, the answer is there at once.
      if (onePage && canGoOn && (!form.inputs.length || slot)) find(false);
      if (upToDate && given.right && canGoOn) await toCheck();
    } catch (e) {
      missing = true;
      error = (e as Error).message;
    }
    get<ReadyRoutine[] | null>("/api/routines/ready").then((r) => (ready = (r || []).find((x) => x.task === id && x.available)), () => {});
  });

  let gone = false;
  onDestroy(() => {
    gone = true;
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
  const tables = $derived(form?.tables || []);
  /** The tables whose rows the person gives for this run. */
  const given = $derived(tables.filter((x) => x.given || byFile[x.key]));
  /** Without its rows by hand the task can't start, so no routine can run it. */
  const byHand = $derived(tables.some((x) => x.given));
  const onePage = $derived(!!form && !form.changes && !chooses && !optional.length);
  /** Something that only looks and asks nothing starts with which systems to look at. */
  const straight = $derived(!!form && chooses && !form.changes && !form.inputs.length && !tables.length && !form.pick_one && !optional.length);
  // The step at each place: 1, choosing what happens, is there only when something can be chosen.
  const stops = $derived(straight ? [1, 2] : chooses ? [0, 1, 2, 3] : [0, 2, 3]);
  const names = $derived([who ? t("Who") : t("Details"), t("What happens"), t("Check"), t("Done")]);
  // Making the same new person's accounts again helps nobody: only the ready-made routine, which
  // takes each new person from another system, does.
  const repeats = $derived((!form?.suggests || !!ready) && !group.length && !form?.written && !byHand);
  const canGoOn = $derived(!!form && form.inputs.every((i) => !i.required || !needed(i, stepsOn) || filled(values[i.key]) || (i.key === form!.many && group.length > 0)) && given.every((x) => givenRows(x, rowsFor[x.key])) && (which !== "one" || !!rowID.trim()) && (!later || !!at));
  const shownInputs = $derived((form?.inputs || []).filter((i) => !i.more && needed(i, stepsOn) && !(group.length && i.key === form?.many)));
  const moreInputs = $derived((form?.inputs || []).filter((i) => i.more && needed(i, stepsOn)));
  // An action picks people and things from its own system only.
  const system = $derived(id.startsWith("action:") ? form?.steps_by_system[0]?.system : undefined);
  const own = ownId(id);
  const Ready = $derived(pageOf("ready"));
  /** It is made of steps, a person's own or an AI tool's job, and each runs on the systems it names. */
  const fixed = !!own || id.startsWith("written:");
  /** The systems of a task nobody made, by name, and the ticked ones. */
  const systems = $derived(!form || fixed ? [] : form.steps_by_system.map((s) => s.system));
  const ticked = $derived(systems.filter((s) => systemsOn[s]));
  const clientIds = $derived(new Map((answers().connections || []).map((c) => [c.name, c.client])));
  const clientOn = $derived(systems.length > 1 ? clientOf(ticked, systems, answers().clients || [], (s) => clientIds.get(s)) : "");
  const manyToPick = $derived(systems.length > PICK);
  /** The optional steps of many systems, each once for all the systems that have it. */
  const steps = $derived.by(() => {
    const out: { title: string; final: boolean; ids: string[] }[] = [];
    for (const st of manyToPick ? form!.steps_by_system.flatMap((s) => s.steps) : []) {
      if (!st.optional || isLacking(st)) continue;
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
  const rows = $derived(plan ? byPerson(plan.systems).map((g) => ({ ...g, rows: oneLine(changes(g.systems).filter((r) => !r.same)) })).filter((g) => g.rows.length) : []);
  /** What already is as the task would make it, with who it is about when it is for several. */
  const same = $derived(plan ? byPerson(plan.systems).flatMap((g) => changes(g.systems).filter((r) => r.same).map((r) => ({ ...r, note: [g.name, already(r)].filter(Boolean).join(" · "), rows: [] }))) : []);
  const through = $derived(plan ? lists(plan.systems) : []);
  const nothing = $derived(!!plan && !plan.report && !plan.changes && !plan.brake);
  /** isLacking says a step is about someone or something left empty before, so it does not run. */
  const isLacking = (st: TaskFormStep) => lacking(st, (k) => filled(values[k]));
  const notOn = $derived((plan?.systems || []).filter((s) => s.left_out));
  /** The one reason why nothing changes, said in the heading. With several, or with things to show, they stand below it. */
  const reason = $derived.by(() => {
    if (!nothing || rows.length || same.length || through.length || plan!.cut?.length) return "";
    const all = new Set([...notOn.map((s) => s.left_out!), ...(plan!.blocked || []), ...(plan!.not_known || [])]);
    return all.size === 1 ? [...all][0] : "";
  });
  const left = $derived(plan ? leftOut(plan.systems) : []);
  /** The steps the task leaves out by itself, and those the person ticked. */
  const choices = $derived((plan?.systems || []).filter((s) => !s.off && !s.left_out).flatMap((s) => (s.steps || []).filter((x) => x.optional && (!x.on || stepsOn[x.id])).map((x) => ({ id: x.id, on: x.on, title: x.title, system: s.system }))));
  const whenText = $derived(plan?.at ? new Date(plan.at).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" }) : at ? new Date(at).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" }) : "");

  /** oneLine is a line for each system once there are more than a few. */
  function oneLine(list: ChangeRow[]): ChangeRow[] {
    return !fixed && new Set(list.map((r) => r.system)).size > A_FEW ? perSystem(list) : list;
  }

  const inputs = () => Object.fromEntries((form?.inputs || []).filter((i) => filled(values[i.key]) && needed(i, stepsOn)).map((i) => [i.key, sent(i, values[i.key])]));

  async function show(n: number) {
    step = n;
    error = "";
    await tick();
    top?.scrollIntoView({ block: "start" });
  }

  /** some is what the person gives for the tables, and which things of the lists to take. */
  const some = () => ({
    tables: given.length ? Object.fromEntries(given.map((x) => [x.key, givenRows(x, rowsFor[x.key])])) : undefined,
    pick: which === "one" ? { ids: [rowID.trim()] }
      : which === "first" ? { first: 1 }
      : which === "failed" ? { failed_last: true } : undefined,
  });

  async function check(): Promise<boolean> {
    busy = true;
    error = "";
    try {
      const first = await post<TaskPlan>(`/api/tasks/${encodeURIComponent(id)}/preview`, { inputs: inputs(), steps: stepsOn, systems: systemsOn, each: group.length ? sentEach(group) : undefined, ...where(), ...some() });
      // A long list is checked in the background: this asks until it is done, or the person leaves.
      const p = await planOf(first, (c) => (checking = c), () => gone);
      if (!p) return false;
      const had = !!plan && lists(plan.systems).some((s) => s.things!.left_out);
      plan = p;
      backIn = had && lists(p.systems).length > 0;
      lastRuns = [];
      if (p.brake) get<TaskBrake>(`/api/tasks/${encodeURIComponent(id)}/brake`).then((b) => (lastRuns = b.runs || []), () => {});
      return true;
    } catch (e) {
      error = (e as Error).message;
      // The rows are kept for 30 minutes: after that the person gives them again.
      if (given.length && error === t("The file is no longer in memory. Choose it again.")) {
        rowsFor = {};
        step = 0;
      }
      // A problem names its field: one under More options must be in sight.
      if (moreInputs.some((i) => error.includes(i.label))) moreOpen = true;
      return false;
    } finally {
      busy = false;
      checking = undefined;
    }
  }
  async function toCheck() {
    checkedAgain = false;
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

  /** all checks everything the task goes through, after it ran for one. */
  function all() {
    which = "all";
    revert.clear();
    toCheck();
  }

  /** anyway runs a plan that is over the task's rules, after a yes to what it changes. */
  async function anyway() {
    if (!plan?.brake) return;
    const of = plan;
    const text = of.changes
      ? tn(of.changes, "Do it anyway? This makes {n} change.", "Do it anyway? This makes {n} changes.")
      : t("Do it anyway? {why}", { why: of.brake! });
    // The yes is to the plan the person saw, and to no other.
    if ((await sure(text, t("Do it anyway"))) && plan === of) start(true);
  }

  async function start(over = false) {
    if (!plan || busy || leaving) return;
    busy = true;
    error = "";
    try {
      // A plan is kept for 30 minutes: an older one is checked again first.
      if (isOld(plan)) {
        if (!(await check())) return;
        checkedAgain = true;
        busy = true;
        // What is there now was not seen yet, so an earlier yes is not for it.
        if (over || plan.brake || rows.length || through.length || plan.blocked?.length) return;
      }
      if (!plan.changes && !over) return;
      const one = which === "first" || which === "one";
      progress.start(await post<TaskRun>("/api/tasks/run", { plan: plan.id, at: later && at ? new Date(at).toISOString() : undefined, over_brake: over || undefined }));
      triedOne = one;
      show(3);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  const goesThrough = $derived(!!run && lists(run.systems).length > 0);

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
  <LeftOut of={p} />
  {#each p.blocked || [] as b, i (i)}<p class="problem"><Dot state="bad" />{b}</p>{/each}
  {#if notOn.length > A_FEW}
    <details class="fold more">
      <summary>{tn(notOn.length, "Not on {n} system", "Not on {n} systems")}</summary>
      <ul class="inner">{#each notOn as s, i (i)}<li class="quiet">{[s.for?.name, s.stage_title, s.system].filter(Boolean).join(" · ")}: {s.left_out}</li>{/each}</ul>
    </details>
  {:else}
    {#each notOn as s, i (i)}<p class="quiet">{[s.for?.name, s.stage_title, s.system].filter(Boolean).join(" · ")}: {s.left_out}</p>{/each}
  {/if}
{/snippet}
{#snippet found(p: TaskPlan)}
  {#if !onePage}<h2>{t("Here is what incentru found.")}</h2>{/if}
  {#if p.page}
    <ReportPage page={p.page} />
  {:else}
    {#each p.results || [] as r, i (i)}<Shown shown={r} named={!(p.results?.length === 1 && r.label === form?.title)} />{/each}
  {/if}
  {#each lists(p.systems) as s, i (i)}
    <h3>{s.stage_title}</h3>
    <Things sum={s.things!} label={s.stage_title || t("Results")} />
  {/each}
  {@render stopped(p)}
{/snippet}
{#snippet keepIt(p: TaskPlan)}
  {#if p.page}
    <Button disabled={busy} onclick={() => saveReport("pdf")}>{t("Save as PDF")}</Button>
    <Button disabled={busy} onclick={() => saveReport("xlsx")}>{t("Save as a spreadsheet")}</Button>
  {:else if p.results?.length}
    <Button onclick={save}>{t("Save as a file")}</Button>
  {/if}
  {#if !form?.written && !byHand}<Button onclick={routine}>{t("Make it a routine")}</Button>{/if}
{/snippet}
{#snippet replaced(p: TaskPlan)}
  {#if p.page}<p class="quiet">{t("Names and email addresses in the file are replaced. You can put them back on this computer from Copy safely.")}</p>{/if}
{/snippet}

{#if missing}
  <PageHeader title={t("This task is not here")} line={t("The system that offered it may be gone, or no longer offers it.")} />
  <ErrorBox text={error} />
  <div class="buttons"><Button href="#tasks">{t("All tasks")}</Button></div>
{:else if form}
  <PageHeader {back} title={form.title} line={form.description || (form.changes && step !== 3 && !(step === 2 && nothing) ? t("Nothing changes until you say yes.") : "")}>
    {#if recipe && step === stops[0]}<Button onclick={how}>{reading ? t("Close") : t("How it works")}</Button>{/if}
    {#if own && step === 0}<Button href={to("own-task", own)}>{t("Change this task")}</Button>{/if}
    {#if added && keeps() && !offering && (step === 0 || (step === 2 && plan?.report) || (step === 3 && run && over(run)))}<Button onclick={() => (offering = true)}>{t("Offer it to everybody")}</Button>{/if}
  </PageHeader>
  {#if added && offering}<Offer kind="action" id={added} onclose={() => (offering = false)} />{/if}
  <div class="top" bind:this={top}>
    {#if reading && step === stops[0]}
      <section class="panel">
        <h2>{t("How it works")}</h2>
        {#if builtIn}
          {#each form.steps_by_system as sys, i (i)}
            <h3>{sys.system}</h3>
            <ol>
              {#each sys.steps as st (st.id)}
                <li>{st.title}{#if !st.on}{" · "}{t("left out, unless you turn it on")}{/if}</li>
              {/each}
            </ol>
          {/each}
        {:else if file}
          <TaskLook look={file} named={false} />
          {#if file.problem}<ErrorBox text={file.problem} />{/if}
          {#if keeps()}<div class="buttons"><Button onclick={() => copy(file!)}>{t("Make it mine")}</Button></div>{/if}
        {:else if openError}<ErrorBox text={openError} />
        {:else}<Wait what={t("Opening this task")} />{/if}
      </section>
    {/if}
    {#if !form.written && form.look && step === 0}<section class="panel">
      <TaskLook look={form.look} />
      {#if own && form.look.task.script}<div class="buttons"><Button href={to("beside", id)}>{t("Try it beside the script")}</Button></div>{/if}
    </section>{/if}
    {#if form.written && step === 0}
      <p class="quiet">{t("Your AI tool wrote this. Save it to keep it and run it again without an AI tool.")}</p>
      {#if form.look}<section class="panel"><TaskLook look={form.look} /></section>{/if}
      <div class="buttons"><Button href={to("own-task", id)}>{t("Save it as your task")}</Button></div>
    {/if}
    {#if step === stops[0] && own && form.routines?.length && Ready && !byHand}
      <Ready suggestions={form.routines} />
    {/if}
    {#if !onePage}<Steps steps={stops.map((s) => names[s])} now={stops.indexOf(step)} />{/if}
  </div>

  {#if error}<ErrorBox text={error} />{/if}
  {#if checking?.of}
    <div class="far">
      <progress max={checking.of || 1} value={checking.checked} aria-label={t("Progress")}></progress>
      <p class="quiet">{t("Checking everything in the list: {n} of {of}. Nothing changes yet.", { n: checking.checked.toLocaleString(locale()), of: checking.of.toLocaleString(locale()) })}</p>
    </div>
  {/if}
  <Wait on={busy && !run} what={form.report || onePage ? (systems.length ? t("Looking in {systems}", { systems: listed(ticked.length ? ticked : systems) }) : t("Looking in your systems")) : systems.length ? t("Checking what would change in {systems}. Nothing changes yet.", { systems: listed(ticked.length ? ticked : systems) }) : t("Checking what would change. Nothing changes yet.")} kinds={["plan", "search", "task"]} />

  {#if step === 0}
    {#if !onePage || form.inputs.length || tables.length || form.pick_one}
    <form class="panel" onsubmit={next}>
      {#if group.length}
        <div class="group">
          <h3>{tn(group.length, "For {n} person", "For {n} people")}</h3>
          <ul class="lines one">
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
        <details class="fold more" bind:open={moreOpen}>
          <summary>{t("More options")}</summary>
          <div class="inner">
            {#each moreInputs as input (input.key)}
              <Input {input} system={input.system || system} id={"in-" + input.key} task={id} place={values[input.within || ""]} onchange={() => places.changed(input.key)} bind:value={values[input.key]} />
            {/each}
          </div>
        </details>
      {/if}
      {#each tables as x (x.key)}
        {#if x.given || byFile[x.key]}
          <TableRows task={id} table={x} bind:rows={() => rowsFor[x.key], (r) => (rowsFor = { ...rowsFor, [x.key]: r })} />
          {#if !x.given}
            <div class="buttons"><Button kind="quiet" onclick={() => (byFile[x.key] = false)}>{x.from ? t("Read it from {place} again", { place: x.from }) : t("Read it from the system again")}</Button></div>
          {:else if own}
            <p class="quiet"><a href={to("own-task", own)}>{t("Read it from a system each time")}</a></p>
          {/if}
        {:else}
          <div class="group">
            <h3>{x.label}</h3>
            <p class="quiet">{t("Read from: {place}", { place: x.from || "" })}</p>
            <div class="buttons"><Button onclick={() => (byFile[x.key] = true)}>{t("Use a file this time")}</Button></div>
          </div>
        {/if}
      {/each}
      {#if form.pick_one || form.through}
        <fieldset>
          <legend>{t("Which ones?")}</legend>
          <label class="choice"><input type="radio" name="which" checked={which === "all"} onchange={() => (which = "all")} />{t("All of them")}</label>
          {#if form.through}<label class="choice"><input type="radio" name="which" checked={which === "first"} onchange={() => (which = "first")} />{t("Try it with one")}</label>{/if}
          {#if form.pick_one}
            <label class="choice"><input type="radio" name="which" checked={which === "one"} onchange={() => (which = "one")} />{t("Only for one")}</label>
            {#if which === "one"}
              <label class="one">{t("Value that identifies the row, such as a login or email address")}
                <input class="in" bind:value={rowID} required />
              </label>
            {/if}
          {/if}
          {#if form.failed_last}<label class="choice"><input type="radio" name="which" checked={which === "failed"} onchange={() => (which = "failed")} />{tn(form.failed_last, "Only the one that didn't work last time", "Only the {n} that didn't work last time")}</label>{/if}
        </fieldset>
      {/if}
      {#if !form.inputs.length && !tables.length && !form.pick_one}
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
        {#if form.for_list && !group.length && form.look?.reads}<Button kind="primary" href={to("task-list", id)}>{t("Do it for {file}", { file: form.look.reads })}</Button>{/if}
        <Button kind="primary" type="submit" disabled={!canGoOn || busy}>
          {onePage ? (busy ? t("Looking…") : t("Show")) : chooses ? t("Next") : form.report ? t("Next: see the results") : t("Next: check the changes")}
        </Button>
        {#if form.for_list && !group.length && !form.look?.reads}<Button href={to("task-list", id)}>{t("Do it for a list")}</Button>{/if}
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
          {#each sys.steps.filter((s) => !isLacking(s)) as st (st.id)}
            <label class="choice" class:off={offIn(g, sys)}>
              <input type="checkbox" bind:checked={stepsOn[st.id]} disabled={!st.optional || offIn(g, sys)} />
              <span class="what">
                <span>{st.title}</span>
                {#if st.own}<span class="note">{yours()}</span>{/if}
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
        <Button kind="primary" disabled={busy || (systems.length > 1 && !ticked.length)} onclick={toCheck}>{form.report ? t("Next: see the results") : t("Next: check the changes")}</Button>
      </div>
    </section>
  {:else if step === 2 && plan}
    <section class="panel">
      {#if plan.brake}<h2 class="problem"><Dot state="warn" />{plan.brake}</h2>
      {:else if nothing}<h2>{reason ? t("Nothing will change: {reason}", { reason }) : t("Nothing will change")}</h2>
      {:else if !plan.report}<h2>{plan.summary || count(plan)}</h2>{/if}
      {#if checkedAgain}<p class="quiet">{t("The preview was older than 30 minutes, so incentru checked again.")}</p>{/if}
      {#if backIn}<p class="quiet">{t("What you left out is in the list again.")}</p>{/if}
      {#if plan.report}
        {@render found(plan)}
      {:else}
        {#if plan.brake}
          <p class="quiet">{through.length ? t("Nothing has changed. Leave some out below, or read the list again.") : t("Nothing has changed.")}</p>
          {#if plan.over}<RunChart over={plan.over} earlier={lastRuns} />{/if}
        {:else if !nothing}<p class="quiet">{t("Nothing has changed yet. incentru checked each one with the system first.")}</p>{/if}
        {#if rows.length}
          {#each rows as g (g.n)}
            {#if g.name}<h3>{g.name}</h3>{/if}
            <ChangeLines rows={g.rows} label={g.name || t("What changes")} />
          {/each}
        {/if}
        {#each through as s, i (i)}
          <h3>{s.stage_title}</h3>
          <Things sum={s.things!} label={s.stage_title || t("What changes")} plan={plan.id} {busy} bind:leaving onplan={(p) => { if (p.id === plan?.id) plan = p; }} />
        {/each}
        {#if same.length}
          {#if !nothing}<h3>{t("Already so")}</h3>{:else}<p class="quiet">{t("It already is as this task would make it.")}</p>{/if}
          <ChangeLines rows={same} label={t("Already so")} />
        {/if}
        {#if plan.at && !nothing}<p>{t("It runs on {when}, while incentru is open.", { when: whenText })}</p>{/if}
        {#if upToDate && choices.length}
          <h3>{t("Only when you tick it")}</h3>
          {#each choices as c (c.id)}
            <label class="also"><input type="checkbox" checked={c.on} disabled={busy || leaving} onchange={(e) => { stepsOn[c.id] = e.currentTarget.checked; toCheck(); }} /><span>{c.system}: {c.title}</span></label>
          {/each}
        {/if}
        {#each left as l, i (i)}<p class="quiet">{t("Left out in {system}: administrator rights ({names})", { system: l.system, names: l.names })}</p>{/each}
        {#if through.length && plan.results?.length}
          <details class="fold more">
            <summary>{t("What the steps before it read")}</summary>
            <div class="inner">{#each plan.results as r, i (i)}<Shown shown={r} />{/each}</div>
          </details>
        {:else}
          {#each plan.results || [] as r, i (i)}<Shown shown={r} />{/each}
        {/if}
        {#if !reason}{@render stopped(plan)}{/if}
      {/if}
      {#if !plan.report && plan.changes && permanent(plan.systems)}<p class="problem"><Dot state="warn" />{t("Can't be undone")}</p>{/if}
      {#if !plan.report && plan.changes}
        {@const undo = undoing(plan.systems)}
        {#if undo === "all"}<p class="quiet">{t("You can undo each change from Activity for 30 days.")}</p>
        {:else if undo === "some"}<p class="quiet">{t("You can undo some of the changes from Activity for 30 days. The others can't be undone from here.")}</p>
        {:else if !permanent(plan.systems)}<p class="quiet">{t("These changes can't be undone from here.")}</p>{/if}
      {/if}
      <div class="buttons">
        <Button disabled={busy || leaving} onclick={() => show(chooses ? 1 : 0)}>{t("Back")}</Button>
        {#if plan.report}
          {@render keepIt(plan)}
          <Button kind="primary" href={back.href}>{t("Done")}</Button>
        {:else if plan.brake}
          <Button disabled={busy || leaving} onclick={toCheck}>{busy ? t("Reading…") : t("Read the list again")}</Button>
          <Button kind="quiet" disabled={busy || leaving || !!plan.blocked?.length} onclick={anyway}>{t("Do it anyway")}</Button>
        {:else if !nothing}
          <Button kind="primary" disabled={busy || leaving || !!plan.blocked?.length} onclick={() => start()}>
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
        {:else if run.state === "asked"}{t("It waits for an OK.")}
        {:else if run.state === "running"}{t("Working on it…")}
        {:else if run.state === "paused"}{t("Paused.")}
        {:else if run.state === "undoing"}{t("Undoing it…")}
        {:else if runState(run) === "failed"}{t("Some changes didn't work.")}
        {:else if run.state === "waiting"}{t("A step will run later.")}
        {:else if run.state === "undone"}{t("Undone.")}
        {:else if revert.done?.steps?.some((s) => s.ok)}{t("Partly undone.")}
        {:else}{t("Done.")} {run.summary}{/if}
      </h2>
      {#if run.waits_for}<p class="quiet">{t("It starts after an OK from: {who}.", { who: run.waits_for })}</p>{/if}
      {#if run.passwords && run.state !== "undone"}<MadePasswords {run} />{/if}
      <LeftOut of={run} />
      {#if goesThrough}<RunThings {run} bind:undo={undoThings} onrun={progress.start} />{/if}
      <span class="sr" role="status">{progress.speech}</span>
      <RunSteps live={progress.live} systems={run.systems} onundothings={over(run) || run.state === "paused" ? (what) => (undoThings = what) : undefined} />
      {#if run.welcome}<Welcome welcome={run.welcome} id={run.id} />{/if}
      {#each form.own ? [] : foundAfter(run) as r, i (i)}<Shown shown={r} />{/each}
      {#if revert.asked && run.state !== "undoing"}
        <div class="confirm" role="group" aria-label={t("Undo")}>
          <UndoPlan undo={revert.asked.answer} />
          <div class="buttons">
            <Button onclick={revert.keep}>{t("Keep the changes")}</Button>
            <Button kind="primary" disabled={revert.busy} onclick={revert.go}>{t("Undo them")}</Button>
          </div>
        </div>
      {/if}
      <!-- The steps above already say which were undone: only what was not is repeated here. -->
      <UndoLeft undone={revert.done} />
      {#if repeats && over(run) && run.state !== "undone" && !revert.done}
        <p class="quiet">{ready && !ready.on ? t("Next time, should incentru prepare this by itself? It will still ask you first.") : t("Should incentru do this by itself next time? It will still ask you first.")}</p>
      {/if}
      {#if byHand && over(run) && run.state !== "undone" && !form.written}
        <p class="quiet">{t("You give its rows each time, so it can't run by itself.")}{#if own}{" "}<a href={to("own-task", own)}>{t("Read it from a system each time")}</a>{/if}</p>
      {/if}
      {#if !progress.working}
        <div class="buttons">
          {#if triedOne && over(run) && !revert.asked}<Button kind="primary" disabled={busy} onclick={all}>{t("Now check all of them")}</Button>{/if}
          {#if repeats && over(run) && run.state !== "undone" && !revert.done}<Button onclick={routine}>{t("Make it a routine")}</Button>{/if}
          {#if form.written && keeps()}<Button href={to("own-task", id)}>{t("Save it as your task")}</Button>{/if}
          {#if !form.own && !group.length && !form.alone && keeps() && over(run) && run.state !== "undone"}<Button disabled={busy} onclick={keep}>{t("Save as a task")}</Button>{/if}
          {#if run.can_undo && !revert.asked && !goesThrough}
            {@const some = undoable(run)}
            {@const all = made(run)}
            <Button disabled={busy || revert.busy} onclick={() => revert.ask()}>{some < all
              ? tn(all, "Undo the change", "Undo {some} of the {n} changes", { some })
              : tn(some, "Undo the change", "Undo the {n} changes")}</Button>
          {/if}
          {#if run.state === "scheduled" || run.state === "asked"}<Button href={to("run", run.id)}>{t("See or cancel it")}</Button>{/if}
          <Button kind={triedOne ? undefined : "primary"} href="#tasks">{t("Back to Tasks")}</Button>
        </div>
      {/if}
    </section>
  {/if}
{/if}

<Wait on={!form && !missing} what={t("Opening this task")} />

<style>
  .also{display:flex;align-items:flex-start;gap:9px;padding:6px 0}
  .top{display:flex;flex-direction:column;gap:14px;scroll-margin-top:calc(var(--head) + 12px)}
  fieldset{display:flex;flex-direction:column;gap:6px;margin:0;padding:0;border:0}
  legend{margin-bottom:6px;font-weight:500}
  .system{padding:6px 0}
  .head{font-weight:500}
  .stage .note{margin-left:7px;font-weight:400}
  .more .inner{display:flex;flex-direction:column;gap:12px;padding-top:6px}
  .results:focus{outline:none}
  .choice{display:flex;align-items:flex-start;gap:8px;min-height:var(--ctl-s);padding-top:2px;cursor:pointer}
  .choice.off{opacity:.55}
  .what{display:flex;flex-direction:column}
  .note{color:var(--t2);font-size:var(--f-2)}
  .at{max-width:240px}
  .one{max-width:460px}
  .group{display:flex;flex-direction:column;gap:6px}
  .group ul{max-height:300px;overflow-y:auto}
  .group li{justify-content:space-between}
  .group .note{display:block}
  .far{display:flex;flex-direction:column;gap:6px}
  .far progress{width:100%;height:6px}
</style>
