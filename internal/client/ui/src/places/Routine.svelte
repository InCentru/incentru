<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { bounded, brakeProblem } from "../lib/brake";
  import { takeDraft } from "../lib/draft";
  import { N_, t } from "../lib/i18n";
  import { blank, foundIn, recipients, setRecipients, resultProblem, taskBefore, toModel, toRoutine, type Model } from "../lib/routine";
  import { ACCESS, to } from "../lib/router";
  import { answers, app, ask, refreshOverview, toast } from "../lib/store.svelte";
  import type { Do, ReachView, ReachWay, RoutineDetail, RoutineRun, RoutineSummary, TaskBrake, TaskForm, TaskSummary, WatchInfo } from "../lib/types";
  import { when as ago } from "../lib/when";
  import Brake from "../parts/Brake.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import DoTask from "../parts/DoTask.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import ReportPage from "../parts/ReportPage.svelte";
  import ClientReports from "../parts/ClientReports.svelte";
  import ResultStep from "../parts/ResultStep.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Section from "../parts/Section.svelte";
  import Switch from "../parts/Switch.svelte";
  import { dot } from "./tasks";
  import { filterName } from "./access";
  import Wait from "../parts/Wait.svelte";

  const id = app.route.arg === "new" ? "" : app.route.arg || "";
  let model = $state<Model>();
  let detail = $state.raw<RoutineDetail>();
  let watches = $state.raw<WatchInfo[]>([]);
  let tasks = $state.raw<TaskSummary[]>([]);
  let error = $state("");
  let busy = $state(false);
  let ran = $state.raw<RoutineRun>();
  let deleting = $state(false);

  onMount(async () => {
    refreshOverview().catch(() => {});
    ask("connections", "/api/connections").catch(() => {});
    ask("clients", "/api/clients").catch(() => {});
    get<WatchInfo[] | null>("/api/watches").then((w) => (watches = w || []), () => {});
    get<ReachView>("/api/settings/reach").then((r) => (ways = r.ways), () => {});
    ask("tasks", "/api/tasks").then((k) => (tasks = k.filter((x) => !x.problem)), () => {});
    try {
      if (id) {
        detail = await get<RoutineDetail>(`/api/routines/${encodeURIComponent(id)}`);
        model = toModel(detail.routine);
        app.title = detail.name;
      } else {
        model = toModel(takeDraft() || blank());
      }
    } catch (e) {
      error = (e as Error).message;
    }
  });

  const readOnly = $derived(!!detail?.file);
  const reports = $derived(tasks.filter((k) => k.id.startsWith("recipe:") && k.family === "reports"));
  const hasItem = $derived(model?.when === "change" || model?.when === "found");
  const changeWatches = $derived(watches.filter((w) => w.change));
  const foundWatches = $derived(watches.filter((w) => !w.change));
  // A topic such as "site_down" stands for the checks about it on every system.
  const topics = $derived((model?.found.watches || []).filter((r) => foundWatches.some((w) => w.topic === r && w.ref !== r)));
  let topicsShown = $state<string[]>([]);
  $effect(() => {
    const more = topics.filter((r) => !topicsShown.includes(r));
    if (more.length) topicsShown = [...topicsShown, ...more];
  });
  const lasts = $derived(foundWatches.some((w) => w.lasts && (model?.found.watches || []).some((r) => r === w.ref || r === w.topic)));
  const systems = $derived((answers().connections || []).map((c) => c.name));
  const watchName = (w: WatchInfo) => (w.system ? `${w.title} · ${w.system}` : w.title);

  const EVERY: [string, string][] = [["day", N_("Every day")], ["weekdays", N_("On weekdays")], ["week", N_("On these days")], ["month", N_("Every month")], ["quarter", N_("Every quarter")], ["hours", N_("Every few hours")]];
  const DAYS: [string, string][] = [["mon", N_("Mon")], ["tue", N_("Tue")], ["wed", N_("Wed")], ["thu", N_("Thu")], ["fri", N_("Fri")], ["sat", N_("Sat")], ["sun", N_("Sun")]];
  const OFTEN: [string, string][] = [["15m", N_("Every 15 minutes")], ["1h", N_("Every hour")], ["4h", N_("Every 4 hours")], ["24h", N_("Once a day")]];
  const CHANGES: [string, string][] = [
    ["added", N_("Something new appears")], ["removed", N_("Something is removed")], ["state_changed", N_("Its state changes")],
    ["fact_changed", N_("One of its details changes")], ["turned_off", N_("Something is turned off")], ["turned_on", N_("Something is turned on")],
    ["admin_given", N_("Someone becomes an admin")], ["admin_taken", N_("Someone is no longer an admin")],
    ["groups_changed", N_("Someone's groups change")], ["roles_changed", N_("Someone's roles change")],
  ];
  const KINDS: [string, string][] = [
    ["person", N_("People")], ["group", N_("Groups")], ["page", N_("Pages")], ["post", N_("Posts")], ["comment", N_("Comments")],
    ["order", N_("Orders")], ["product", N_("Products")], ["ticket", N_("Tickets")], ["issue", N_("Issues")], ["task", N_("To-dos")],
    ["file", N_("Files")], ["device", N_("Devices")], ["licence", N_("Licences")], ["plugin", N_("Plugins")], ["site", N_("Websites")],
    ["domain", N_("Domains")], ["dns_record", N_("DNS records")], ["message", N_("Messages")], ["event", N_("Events")], ["other", N_("Other things")],
  ];
  const OPS: [string, string][] = [["over", N_("is at least")], ["under", N_("is at most")], ["is", N_("is")], ["contains", N_("contains")]];
  const KIND_OF_DO: Record<string, string> = { check: N_("Check"), tell: N_("Tell me"), task: N_("Run a task"), result: N_("Save or email the result"), list: N_("Save a list"), review: N_("Make an access review"), check_up: N_("Make a check-up"), reports: N_("Send each client a report") };

  // What a tell step says about how: as chosen in Settings, at once, with the rest, or by some ways only.
  let ways = $state.raw<ReachWay[]>([]);
  const howTold = (x: NonNullable<Do["tell"]>) => (x.via ? "via" : !x.here ? "no" : x.level || "settings");
  function tellBy(x: NonNullable<Do["tell"]>, how: string) {
    x.here = how !== "via" && how !== "no";
    x.level = how === "urgent" || how === "rest" ? how : undefined;
    x.via = how === "via" ? ["computer"] : undefined;
  }
  const viaChoices = (chosen: string[]) => {
    const out = [{ key: "computer", name: t("This computer") }];
    for (const w of ways) {
      const key = w.kind === "chat" ? w.name || w.connection : w.kind;
      if (!out.some((x) => x.key === key)) out.push({ key, name: w.kind === "email" ? t("Email") : w.kind === "phone" ? t("Phone") : key });
    }
    // A way that is no longer in Settings, or named another way in a file, can still be taken out.
    for (const v of chosen) if (!out.some((x) => x.key === v)) out.push({ key: v, name: v });
    return out;
  };
  const kindOf = (d: Do) => (d.check ? "check" : d.tell ? "tell" : d.task ? "task" : d.result ? "result" : d.review ? "review" : d.check_up ? "check_up" : d.reports ? "reports" : "list");
  const toggle = (list: string[], v: string, on: boolean) => (on ? [...new Set([...list, v])] : list.filter((x) => x !== v));

  function add(kind: string) {
    if (!model) return;
    const d: Do = kind === "check" ? { check: { watches: [] } } : kind === "tell" ? { tell: { here: true } } : kind === "task" ? { task: { id: "" } } : kind === "result" ? { result: {} } : kind === "review" ? { review: {} } : kind === "check_up" ? { check_up: {} } : kind === "reports" ? { reports: {} } : { list: { name: "", from: hasItem ? "found" : "index" } };
    model.do.push(d);
  }
  function move(i: number, by: number) {
    if (!model) return;
    const j = i + by;
    if (j < 0 || j >= model.do.length) return;
    [model.do[i], model.do[j]] = [model.do[j], model.do[i]];
  }

  // What each task here needs and takes away, asked for once.
  let facts = $state.raw<Record<string, { form: TaskForm; brake: TaskBrake }>>({});
  const askedFor = new Set<string>();
  $effect(() => {
    for (const d of model?.do || []) {
      const task = d.task?.id;
      if (!task || askedFor.has(task)) continue;
      askedFor.add(task);
      const at = `/api/tasks/${encodeURIComponent(task)}`;
      Promise.all([get<TaskForm>(at), get<TaskBrake>(at + "/brake")]).then(([form, brake]) => (facts = { ...facts, [task]: { form, brake } }), () => {});
    }
  });
  // The tasks the routine had when it was opened: their numbers are only changed by the person.
  const kept = $derived(new Set((detail?.routine.do || []).map((d) => d.task?.id)));

  const problem = $derived.by(() => {
    if (!model) return "";
    if (!model.name.trim()) return t("Give the routine a name.");
    if (model.when === "found" && !model.found.watches.length) return t("Pick at least one check under When.");
    if (model.when === "schedule" && model.schedule.every === "week" && !model.schedule.days.length) return t("Pick at least one day.");
    if (!model.do.length) return t("Add at least one thing to do.");
    if (model.do.some((d) => d.task && !d.task.id)) return t("Choose the task to run.");
    if (model.do.some((d) => d.task?.id.startsWith("job:") && !d.task.systems?.length)) return t("Choose the systems the task runs on.");
    if (model.do.some((d) => d.list && !d.list.name.trim())) return t("Give the list a name.");
    for (const { task } of model.do) {
      const f = task && facts[task.id];
      if (!f) continue;
      const table = f.form.tables?.find((x) => x.given);
      if (table) return t("Say in the task where “{table}” is read: a routine can't ask for its rows.", { table: table.label });
      const wrong = brakeProblem(f.brake, task.stop_if, !!f.form.through, model.when === "schedule");
      if (wrong) return wrong;
      if (task.trust_answers && !bounded(task.stop_if, f.brake.rules)) return t("Say how many changes of any kind are too many when nobody looks at the model’s answers.");
    }
    return resultProblem(model.do);
  });

  async function save() {
    if (!model || problem) return;
    busy = true;
    error = "";
    try {
      const saved = await post<RoutineSummary>("/api/routines", { routine: toRoutine($state.snapshot(model) as Model) });
      toast(id ? t("Saved.") : t("{name} is on.", { name: saved.name }));
      location.hash = to("routine", saved.id);
      if (id === saved.id) detail = await get<RoutineDetail>(`/api/routines/${encodeURIComponent(id)}`);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function flip(on: boolean) {
    if (!detail) return;
    try {
      const s = await put<RoutineSummary>(`/api/routines/${encodeURIComponent(detail.id)}/on`, { on });
      detail = { ...detail, ...s };
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  // A run that goes on by itself is looked at again until it is over.
  $effect(() => {
    if (!detail?.runs?.some((r) => r.state === "running")) return;
    const id = detail.id;
    const timer = setTimeout(() => get<RoutineDetail>(`/api/routines/${encodeURIComponent(id)}`).then((d) => (detail = d), () => (detail = { ...detail! })), 3000);
    return () => clearTimeout(timer);
  });
  async function runNow() {
    if (!detail) return;
    busy = true;
    try {
      ran = await post<RoutineRun>(`/api/routines/${encodeURIComponent(detail.id)}/run`);
      detail = await get<RoutineDetail>(`/api/routines/${encodeURIComponent(detail.id)}`);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function remove() {
    if (!detail) return;
    try {
      await api("DELETE", `/api/routines/${encodeURIComponent(detail.id)}`);
      toast(t("{name} is deleted.", { name: detail.name }));
      location.hash = "#routines";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  const last = $derived(ran || detail?.runs?.[0]);
  const runHref = (r: RoutineRun) => (r.task_run ? to("run", r.task_run) : r.approval_id ? to("approvals", r.approval_id) : "");
</script>


{#if model}
  <PageHeader title={id ? model.name || t("Routine") : t("New routine")}
    line={readOnly ? t("This routine is written in a file on this computer. Change it there.") : t("Say when it starts, what it does, and whether it asks you first.")} />

  {#if detail}
    <div class="buttons">
      <Switch label={detail.name} on={detail.on} onchange={flip} />
      <Button disabled={busy} onclick={runNow}>{t("Run it now")}</Button>
      <Wait on={busy} what={t("Working on {name}", { name: detail.name })} kinds={["task", "plan"]} />
      {#if !readOnly}<Button kind="quiet" onclick={() => (deleting = true)}>{t("Delete")}</Button>{/if}
    </div>
    {#if detail.problem}<p class="problem"><Dot state="bad" />{detail.problem}</p>{/if}
    {#if ran && (ran.did?.length || !ran.found?.length)}<p class="problem"><Dot state={dot(ran.state)} />{ran.headline}</p>{/if}
    {#if deleting}
      <div class="confirm" role="group" aria-label={t("Delete")}>
        <p>{t("Delete {name}? It stops running. What it did stays in Activity.", { name: detail.name })}</p>
        <div class="buttons"><Button onclick={() => (deleting = false)}>{t("Keep it")}</Button><Button kind="primary" onclick={remove}>{t("Delete it")}</Button></div>
      </div>
    {/if}
  {/if}

  {#if error}<ErrorBox text={error} />{/if}

  {#if last?.found?.length}
    <Section id="found" title={t("What it found")} note={ago(last.started)}>{@render findings(last)}</Section>
  {/if}

  <fieldset class="editor" disabled={readOnly}>
    <div class="panel">
      <label class="name" for="name">{t("Name")}</label>
      <input class="in" id="name" bind:value={model.name} placeholder={t("Such as Morning check")} />
      {#each detail?.answers || [] as a (a.label)}<p class="quiet">{a.label}: {a.value}</p>{/each}
    </div>

    <section class="panel" aria-labelledby="when">
      <h2 id="when"><span class="n">1</span>{t("When")}</h2>
      <div class="radios">
        <label><input type="radio" name="when" value="schedule" bind:group={model.when} />{t("On a schedule")}</label>
        <label><input type="radio" name="when" value="change" bind:group={model.when} />{t("When something changes")}</label>
        <label><input type="radio" name="when" value="found" bind:group={model.when} />{t("When a check finds something")}</label>
      </div>
      {#if model.when === "schedule"}
        <div class="row">
          <select class="in" aria-label={t("How often")} bind:value={model.schedule.every}>
            {#each EVERY as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}
          </select>
          {#if model.schedule.every === "month" || model.schedule.every === "quarter"}
            <label class="inline">{t("on day")}
              <select class="in small" bind:value={model.schedule.day}>{#each Array.from({ length: 31 }, (_, i) => i + 1) as d (d)}<option value={d}>{d}</option>{/each}</select>
            </label>
          {/if}
          {#if model.schedule.every === "hours"}
            <label class="inline">{t("every")}<input class="in small" type="number" min="1" max="24" bind:value={model.schedule.hours} />{t("hours")}</label>
          {:else}
            <label class="inline">{t("at")}<input class="in small" type="time" bind:value={model.schedule.at} /></label>
          {/if}
        </div>
        {#if model.schedule.every === "week"}
          <div class="days" role="group" aria-label={t("Days")}>
            {#each DAYS as [v, l] (v)}
              <label class:on={model.schedule.days.includes(v)}><input class="sr" type="checkbox" checked={model.schedule.days.includes(v)}
                onchange={(e) => (model!.schedule.days = toggle(model!.schedule.days, v, e.currentTarget.checked))} />{t(l)}</label>
            {/each}
          </div>
        {/if}
      {:else if model.when === "change"}
        <div class="field">
          <label for="change">{t("What changes")}</label>
          <select class="in" id="change" bind:value={model.change.watch}>
            <option value="">{t("Something in a system")}</option>
            {#each changeWatches as w (w.ref)}<option value={w.ref}>{watchName(w)}</option>{/each}
          </select>
        </div>
        {#if !model.change.watch}
          <div class="row">
            <select class="in" aria-label={t("What happens")} value={model.change.changes[0] || ""} onchange={(e) => (model!.change.changes = e.currentTarget.value ? [e.currentTarget.value] : [])}>
              <option value="">{t("Anything changes")}</option>
              {#each CHANGES as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}
            </select>
            <label class="inline">{t("in")}
              <select class="in" value={model.change.systems[0] || ""} onchange={(e) => (model!.change.systems = e.currentTarget.value ? [e.currentTarget.value] : [])}>
                <option value="">{t("any system")}</option>
                {#each systems as s (s)}<option value={s}>{s}</option>{/each}
              </select>
            </label>
            <label class="inline">{t("among")}
              <select class="in" value={model.change.kinds[0] || ""} onchange={(e) => (model!.change.kinds = e.currentTarget.value ? [e.currentTarget.value] : [])}>
                <option value="">{t("everything")}</option>
                {#each KINDS as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}
              </select>
            </label>
          </div>
        {/if}
      {:else}
        <fieldset class="checks">
          <legend>{t("Which checks")}</legend>
          {#each topicsShown as r (r)}
            <label><input type="checkbox" checked={model.found.watches.includes(r)}
              onchange={(e) => (model!.found.watches = toggle(model!.found.watches, r, e.currentTarget.checked))} />{foundWatches.find((w) => w.topic === r)?.title} · {t("all your systems")}</label>
          {/each}
          {#each foundWatches as w (w.ref)}
            <label><input type="checkbox" checked={model.found.watches.includes(w.ref)}
              onchange={(e) => (model!.found.watches = toggle(model!.found.watches, w.ref, e.currentTarget.checked))} />{watchName(w)}</label>
          {:else}
            <p class="quiet">{t("Your systems offer no checks yet.")}</p>
          {/each}
        </fieldset>
        <label class="inline">{t("How often")}
          <select class="in" bind:value={model.found.every}>{#each OFTEN as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}</select>
        </label>
        {#if lasts}
          <label class="inline"><input type="checkbox" bind:checked={model.found.back} />{t("Also tell me when it's over")}</label>
        {/if}
      {/if}
    </section>

    {#if hasItem || model.only.kind === "raw"}
      <section class="panel" aria-labelledby="only">
        <h2 id="only"><span class="n">2</span>{t("Only if")}</h2>
        {#if model.only.kind === "raw"}
          <p>{t("A condition written by hand:")}</p>
          <code>{model.only.text}</code>
          <div class="buttons">
            <span class="quiet">{t("It is kept as it is.")}</span>
            <Button kind="quiet" onclick={() => (model!.only = { kind: "none" })}>{t("Remove it")}</Button>
          </div>
        {:else}
          <div class="radios">
            <label><input type="radio" name="only" checked={model.only.kind === "none"} onchange={() => (model!.only = { kind: "none" })} />{t("Always")}</label>
            <label><input type="radio" name="only" checked={model.only.kind === "rule"} onchange={() => (model!.only = { kind: "rule", fact: "", op: "over", value: "" })} />{t("Only when a detail matches")}</label>
          </div>
          {#if model.only.kind === "rule"}
            <div class="row">
              <input class="in" aria-label={t("Detail")} placeholder={t("A detail, such as Total")} bind:value={model.only.fact} />
              <select class="in" aria-label={t("How it compares")} bind:value={model.only.op}>{#each OPS as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}</select>
              <input class="in" aria-label={t("Value")} type={model.only.op === "over" || model.only.op === "under" ? "number" : "text"} bind:value={model.only.value} />
            </div>
          {/if}
        {/if}
      </section>
    {/if}

    <section class="panel" aria-labelledby="do">
      <h2 id="do"><span class="n">{hasItem || model.only.kind === "raw" ? 3 : 2}</span>{t("Do")}</h2>
      <ol class="dos">
        {#each model.do as d, i (i)}
          <li>
            <div class="do-head">
              <strong>{i + 1}. {t(KIND_OF_DO[kindOf(d)])}</strong>
              <div class="buttons">
                <Button kind="quiet" disabled={i === 0} onclick={() => move(i, -1)}>{t("Move up")}</Button>
                <Button kind="quiet" disabled={i === model.do.length - 1} onclick={() => move(i, 1)}>{t("Move down")}</Button>
                <Button kind="quiet" onclick={() => model!.do.splice(i, 1)}>{t("Remove")}</Button>
              </div>
            </div>
            {#if d.check}
              <fieldset class="checks">
                <legend class="sr">{t("Which checks")}</legend>
                {#each foundWatches as w (w.ref)}
                  <label><input type="checkbox" checked={d.check.watches.includes(w.ref)}
                    onchange={(e) => (d.check!.watches = toggle(d.check!.watches, w.ref, e.currentTarget.checked))} />{watchName(w)}</label>
                {:else}
                  <p class="quiet">{t("Your systems offer no checks yet.")}</p>
                {/each}
              </fieldset>
            {:else if d.tell}
              <div class="checks">
                <label class="told">{t("Tell me")}
                  <select class="in" value={howTold(d.tell)} onchange={(e) => tellBy(d.tell!, e.currentTarget.value)}>
                    <option value="settings">{t("The way chosen in Settings")}</option>
                    <option value="urgent">{t("At once: it can't wait")}</option>
                    <option value="rest">{t("With the rest: it can wait")}</option>
                    <option value="via">{t("Only in these ways")}</option>
                    <option value="no">{t("Don't")}</option>
                  </select>
                </label>
                {#if d.tell.via}
                  {#each viaChoices(d.tell.via) as v (v.key)}
                    <label><input type="checkbox" checked={d.tell.via.includes(v.key)}
                      onchange={(e) => (d.tell!.via = toggle(d.tell!.via!, v.key, e.currentTarget.checked))} />{v.name}</label>
                  {/each}
                {:else if d.tell.here}
                  <p class="quiet"><a href="#notifications">{t("How to reach you")}</a></p>
                {/if}
                <label><input type="checkbox" bind:checked={d.tell.summary} />{t("In the morning summary")}</label>
                <label><input type="checkbox" bind:checked={d.tell.email} />{t("By email")}</label>
                {#if d.tell.email}
                  <input class="in" aria-label={t("Email addresses")} placeholder={t("Addresses, separated by commas. Empty: the addresses in Settings.")}
                    value={recipients(d.tell.to, model.base.inputs)} onchange={(e) => setRecipients(d.tell!, e.currentTarget.value, model!.base.inputs)} />
                {/if}
              </div>
            {:else if d.task}
              <DoTask bind:task={d.task} {tasks} {hasItem} n={i} />
              {@const f = facts[d.task.id]}
              {#if f}<Brake bind:task={d.task} brake={f.brake} through={!!f.form.through} scheduled={model.when === "schedule"} fresh={!kept.has(d.task.id)} asks={model.ask} n={i} />{/if}
            {:else if d.result}
              {@const of = taskBefore(model.do, i)}
              <ResultStep bind:result={d.result} inputs={model.base.inputs} n={i} none={!!of && !!facts[of.id] && !facts[of.id].form.through} />
            {:else if d.review}
              <div class="row">
                <select class="in" aria-label={t("Whose access")} value={d.review.filter || ""} onchange={(e) => (d.review!.filter = e.currentTarget.value || undefined)}>
                  {#each ["", ...ACCESS] as f (f)}<option value={f}>{filterName(f)}</option>{/each}
                </select>
                <select class="in" aria-label={t("System")} value={d.review.systems?.[0] || ""} onchange={(e) => (d.review!.systems = e.currentTarget.value ? [e.currentTarget.value] : undefined)}>
                  <option value="">{t("All systems")}</option>
                  {#each systems as s (s)}<option value={s}>{s}</option>{/each}
                </select>
              </div>
              <p class="quiet">{t("It tells you here when the review is ready. Nothing is taken away before you go through it.")}</p>
            {:else if d.check_up}
              <select class="in" aria-label={t("System")} value={d.check_up.systems?.[0] || ""} onchange={(e) => (d.check_up!.systems = e.currentTarget.value ? [e.currentTarget.value] : undefined)}>
                <option value="">{t("All systems")}</option>
                {#each systems as s (s)}<option value={s}>{s}</option>{/each}
              </select>
              <p class="quiet">{t("It tells you here when something was fixed or is new, and says nothing otherwise.")}</p>
            {:else if d.reports}
              <select class="in" aria-label={t("Report")} value={d.reports.report || "recipe:report"} onchange={(e) => (d.reports!.report = e.currentTarget.value)}>
                {#each reports as k (k.id)}<option value={k.id}>{k.title}</option>{/each}
              </select>
              <select class="in" aria-label={t("Client")} value={d.reports.clients?.[0] || ""} onchange={(e) => (d.reports!.clients = e.currentTarget.value ? [e.currentTarget.value] : undefined)}>
                <option value="">{t("All clients")}</option>
                {#each answers().clients || [] as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
              </select>
              <p class="quiet">{t("Each report is about one client's systems and goes to that client's addresses. Without one, it comes to you.")}</p>
            {:else if d.list}
              <div class="row">
                <input class="in" aria-label={t("List name")} placeholder={t("List name")} bind:value={d.list.name} />
                <select class="in" aria-label={t("What goes in it")} bind:value={d.list.from}>
                  <option value="found">{t("What the checks found")}</option>
                  <option value="index">{t("Things in your systems")}</option>
                </select>
              </div>
              {#if d.list.from === "index"}
                <div class="row">
                  <select class="in" aria-label={t("Kind")} value={d.list.kinds?.[0] || ""} onchange={(e) => (d.list!.kinds = e.currentTarget.value ? [e.currentTarget.value] : undefined)}>
                    <option value="">{t("everything")}</option>
                    {#each KINDS as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}
                  </select>
                  <select class="in" aria-label={t("System")} value={d.list.systems?.[0] || ""} onchange={(e) => (d.list!.systems = e.currentTarget.value ? [e.currentTarget.value] : undefined)}>
                    <option value="">{t("any system")}</option>
                    {#each systems as s (s)}<option value={s}>{s}</option>{/each}
                  </select>
                  <input class="in" aria-label={t("Words to look for")} placeholder={t("Words to look for")} bind:value={d.list.text} />
                </div>
              {/if}
              <p class="quiet">{t("People's details are replaced by stand-ins in the list.")}</p>
            {/if}
          </li>
        {/each}
      </ol>
      <div class="buttons">
        <span class="quiet">{t("Add:")}</span>
        {#each Object.entries(KIND_OF_DO).filter(([k]) => k !== "result" || model!.do.some((d) => d.task)) as [k, l] (k)}<Button onclick={() => add(k)}>{t(l)}</Button>{/each}
      </div>
    </section>

    <section class="panel" aria-labelledby="ask">
      <h2 id="ask"><span class="n">{hasItem || model.only.kind === "raw" ? 4 : 3}</span>{t("Ask me first")}</h2>
      <div class="switch"><Switch label={t("Ask me first")} bind:on={model.ask} /><span>{model.ask ? t("Changes wait for your OK.") : t("Changes are made without asking.")}</span></div>
      {#if answers().overview?.approve_changes && !model.ask}<p class="quiet">{t("You asked to approve every change, so it will still ask you.")}</p>{/if}
    </section>

    {#if !readOnly}
      <div class="buttons">
        <Button kind="primary" disabled={busy || !!problem} onclick={save}>{id ? t("Save") : t("Save and turn on")}</Button>
        {#if problem}<span class="quiet">{problem}</span>{/if}
      </div>
    {/if}
  </fieldset>

  {#if detail?.runs?.length}
    <Section id="runs" title={t("Lately")}>
      <ul class="runs lines">
        {#each detail.runs as r (r.id)}
          {@const href = runHref(r)}
          <li>
            {#snippet inside()}
              <span>{r.headline}</span>
              <span class="quiet"><Dot state={dot(r.state)} />{r.state_words} · {ago(r.started)}</span>
            {/snippet}
            {#if href}<a {href} class="run whole">{@render inside()}</a>{:else}<div class="run whole">{@render inside()}</div>{/if}
            {#if r.found?.length && r.id !== last?.id}
              <details class="list fold">
                <summary>{t("What it found")}</summary>
                {@render findings(r)}
              </details>
            {/if}
            {#if r.list_copy}<div class="list"><SaveCopy source={{ list: r.list_copy }} label={t("Save a copy without names")} /></div>{/if}
            {#if r.page}
              <details class="list fold">
                <summary>{t("See the report")}</summary>
                <ReportPage page={r.page} />
              </details>
            {/if}
            {#if r.reports?.length}<div class="list"><ClientReports run={r} /></div>{/if}
            {#if r.report_copy}<div class="list"><SaveCopy source={{ list: r.report_copy }} label={t("Save the report without names")} /></div>{/if}
          </li>
        {/each}
      </ul>
    </Section>
  {/if}
{:else if error}
  <PageHeader title={t("This routine is not here")} line={t("It may have been deleted.")} />
  <ErrorBox text={error} />
{/if}

{#snippet findings(r: RoutineRun)}
  <ul class="runs lines one">
    {#each foundIn(r) as f, i (i)}
      <li><a class="run whole" href={f.href}><span>{f.says}</span>{#if f.names}<span class="quiet">{f.names}</span>{/if}</a></li>
    {/each}
  </ul>
{/snippet}

<Wait on={!model && !error} what={t("Opening this routine")} />

<style>
  #name{max-width:560px}
  .run > span:first-child{flex:1 1 300px;min-width:0;overflow-wrap:anywhere}
  .list{flex:1 0 100%;padding:0 var(--gut) 8px}
  .dos > li + li{padding-top:12px;border-top:1px solid var(--ln)}
  .editor{display:flex;flex-direction:column;gap:20px;margin:0;padding:0;border:0;min-width:0}
  .editor:disabled{opacity:.75}
  h2{display:flex;align-items:center;gap:8px}
  .n{display:grid;place-items:center;width:20px;height:20px;border-radius:50%;background:var(--btn);color:var(--t2);font-size:var(--f-2);font-weight:500}
  .name{font-weight:500}
  .field{display:flex;flex-direction:column;gap:4px;max-width:420px}
  .field label{font-weight:500}
  .radios,.checks{display:flex;flex-direction:column;gap:7px;margin:0;padding:0;border:0}
  .radios label,.checks label{display:flex;align-items:center;gap:8px;cursor:pointer}
  .checks .told{flex-wrap:wrap;cursor:default}
  .told .in{flex:0 1 280px;width:auto;min-width:0}
  .checks legend{margin-bottom:6px;font-weight:500}
  .row{display:flex;flex-wrap:wrap;align-items:center;gap:8px}
  .row .in{flex:0 1 260px;width:auto;min-width:0}
  .inline{display:flex;align-items:center;gap:8px;white-space:nowrap}
  .inline .in{width:auto}
  .small{max-width:140px}
  .days{display:flex;flex-wrap:wrap;gap:4px}
  .days label{display:grid;place-items:center;min-height:var(--ctl-s);padding:0 9px;border-radius:var(--r-s);background:var(--btn);font-size:12.5px;font-weight:500;cursor:pointer}
  .days label.on{background:var(--sel);color:var(--acl)}
  .days label:focus-within{outline:2px solid var(--ac);outline-offset:1px}
  .dos{display:flex;flex-direction:column}
  .dos > li{display:flex;flex-direction:column;gap:9px;padding:0 0 14px}
  .do-head{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px}
  .switch{display:flex;align-items:center;gap:8px}
  code{overflow-wrap:anywhere}
  .run .quiet{display:flex;align-items:center;gap:7px}
</style>
