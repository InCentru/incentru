<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount, tick } from "svelte";
  import { get, post } from "../lib/api";
  import { readFile } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { filled, sent } from "../lib/picked";
  import { to } from "../lib/router";
  import { app } from "../lib/store.svelte";
  import type { ListDraft, ListView, TaskForm } from "../lib/types";
  import { placed } from "../lib/within";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import Input from "../parts/Input.svelte";
  import ListRows from "../parts/ListRows.svelte";
  import ListRun from "../parts/ListRun.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Steps from "../parts/Steps.svelte";
  import { asideLine, asked, column, columnOf, type Fill, fillsFrom, FULL, give, matched, matchOf, permanentRows, SAME, samples, TURNS } from "./lists";
  import { needed, stages, systemKey } from "./tasks";

  const id = app.route.arg || "";
  let form = $state.raw<TaskForm>();
  let missing = $state(false);
  let error = $state("");
  let busy = $state(false);
  let step = $state(0);
  let top = $state<HTMLElement>();

  let source = $state.raw<{ name?: string; data?: string; text?: string }>();
  let pasted = $state("");
  let over = $state(false);
  let draft = $state.raw<ListDraft>();
  let fills = $state.raw<Record<string, Fill>>({});
  let turns = $state(false);
  let values = $state<Record<string, unknown>>({});
  let stepsOn = $state<Record<string, boolean>>({});
  let systemsOn = $state<Record<string, boolean>>({});
  let list = $state.raw<ListView>();
  let without = $state.raw(new Set<number>());

  onMount(async () => {
    try {
      form = await get<TaskForm>(`/api/tasks/${encodeURIComponent(id)}`);
      app.title = form.title;
      for (const i of form.inputs) if (i.default !== undefined && !i.pick) values[i.key] = i.default;
      for (const s of form.steps_by_system) {
        systemsOn[systemKey(s)] = true;
        if (s.stage_optional) stepsOn["@" + s.stage] = !!s.stage_on;
        for (const st of s.steps) stepsOn[st.id] = st.on;
      }
    } catch (e) {
      missing = true;
      error = (e as Error).message;
    }
  });

  let timer: ReturnType<typeof setTimeout> | undefined;
  let gone = false;
  onDestroy(() => {
    gone = true;
    clearTimeout(timer);
  });

  // What is the same for all the rows; what a column fills in is looked up row by row.
  const places = placed(() => id, () => form?.inputs || [], {
    get: (key) => (fills[key] === SAME ? values[key] : undefined),
    set: (key, v) => {
      if (columnOf(fills[key]) !== undefined) return;
      if (v !== undefined) fills = { ...fills, [key]: SAME };
      values[key] = v;
    },
  });
  const inputs = $derived((form?.inputs || []).filter((i) => needed(i, stepsOn)));
  const canCheck = $derived(!!draft && matched(inputs, fills, values));
  // A step that waits some days is not done for a list.
  const optional = $derived((form?.steps_by_system || []).map((s) => ({ s, steps: s.steps.filter((x) => x.optional && !x.wait_days) })));
  const parts = $derived((form ? stages(form) : []).filter((g) => g.optional));
  const several = $derived((form?.steps_by_system.length || 0) > 1);
  const chooses = $derived(several || parts.length > 0 || optional.some((o) => o.steps.length));
  const runs = $derived((list?.ready || 0) - without.size);
  const permanent = $derived(list?.rows ? permanentRows(list.rows, without) : 0);
  const aside = $derived(list ? asideLine(list, without.size) : "");

  async function show(n: number) {
    step = n;
    error = "";
    await tick();
    top?.scrollIntoView({ block: "start" });
  }
  async function act(fn: () => Promise<void>) {
    busy = true;
    error = "";
    try {
      await fn();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  const read = (from: NonNullable<typeof source>, sheet = "") => act(async () => {
    const d = await post<ListDraft>("/api/lists/read", { task: id, ...from, sheet });
    // The same columns keep what the person chose for them.
    if (JSON.stringify(d.columns) !== JSON.stringify(draft?.columns)) {
      fills = fillsFrom(d.match, form?.inputs || [], values);
      turns = Object.values(d.match).includes(TURNS);
    }
    source = from;
    draft = d;
    await show(1);
  });
  const readFrom = async (file: File | undefined) => {
    if (!file || busy) return;
    if (file.size > 10 << 20) {
      error = t("The file is too large: at most 10 MB.");
      return;
    }
    await read({ name: file.name, data: await readFile(file) });
  };
  function choose(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = "";
    readFrom(file);
  }
  function drop(e: DragEvent) {
    e.preventDefault();
    over = false;
    readFrom(e.dataTransfer?.files[0]);
  }

  const check = () => act(async () => {
    const same = Object.fromEntries(asked(inputs, fills).filter((i) => fills[i.key] === SAME && filled(values[i.key])).map((i) => [i.key, sent(i, values[i.key])]));
    without = new Set();
    list = await post<ListView>("/api/lists", { draft: draft!.draft, match: matchOf(draft!.columns, fills, turns), inputs: same, steps: stepsOn, systems: systemsOn });
    await show(2);
    follow();
  });
  function follow() {
    clearTimeout(timer);
    if (gone || list?.state !== "checking") return;
    timer = setTimeout(async () => {
      try {
        const path = `/api/lists/${encodeURIComponent(list!.id)}`;
        const now = await get<ListView>(path + "?rows=no");
        list = now.state === "checking" ? now : await get<ListView>(path);
      } catch (e) {
        error = (e as Error).message;
        return;
      }
      follow();
    }, 700);
  }
  const stopCheck = () => act(async () => {
    list = await post<ListView>(`/api/lists/${encodeURIComponent(list!.id)}/stop`);
    follow();
  });
  const start = () => act(async () => {
    list = await post<ListView>(`/api/lists/${encodeURIComponent(list!.id)}/run`, { without: [...without] });
    await show(3);
  });
</script>

{#snippet file(label: string, primary: boolean)}
  <label class={["pick", { primary }]}>
    <input type="file" accept=".csv,.tsv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={choose} disabled={busy} />
    <span>{label}</span>
  </label>
{/snippet}
{#snippet fill(key: string, label: string, required: boolean, columns: boolean, same: boolean)}
  <label for={"fill-" + key}>{label}{#if !required}<span class="tag">{"\u00a0· "}{t("optional")}</span>{/if}</label>
  <select class="in" id={"fill-" + key} value={fills[key] || ""} onchange={(e) => (fills = give(fills, key, e.currentTarget.value))}>
    <option value="">{required ? t("Choose…") : t("Leave empty")}</option>
    {#if same}<option value={SAME}>{t("The same for every row")}</option>{/if}
    {#if columns}<optgroup label={t("From the column")}>{#each draft!.columns as c (c)}<option value={column(c)}>{c}</option>{/each}</optgroup>{/if}
  </select>
  {@const first = samples(draft!, fills[key])}
  {#if first.length}<span class="quiet">{t("For example: {values}", { values: first.join(", ") })}</span>{/if}
{/snippet}

{#if missing}
  <PageHeader title={t("This task is not here")} line={t("The system that offered it may be gone, or no longer offers it.")} />
  <ErrorBox text={error} />
  <div class="buttons"><Button href="#tasks">{t("All tasks")}</Button></div>
{:else if form && !form.for_list}
  <PageHeader title={form.title} line={t("This task cannot be done for a list.")} />
  <div class="buttons"><Button href={to("task", id)}>{t("Back")}</Button></div>
{:else if form}
  <div class="top" bind:this={top}>
    <a class="back" href={to("task", id)}><Icon name="back" size={18} />{t("Do it once")}</a>
    <PageHeader title={form.title} line={t("For every row of a spreadsheet. Nothing changes until you say yes.")} />
    <Steps steps={[t("Rows"), t("Columns"), t("Check"), t("Done")]} now={step} />
  </div>
  {#if error}<ErrorBox text={error} />{/if}

  {#if step === 0}
    <section class={["panel", "drop", { over }]} aria-label={t("Rows")} ondragover={(e) => { e.preventDefault(); over = true; }} ondragleave={() => (over = false)} ondrop={drop}>
      <h2>{t("Choose a spreadsheet")}</h2>
      <p class="quiet">{t("An Excel or CSV file with one row for each time, and the names of the columns in the first row. Up to 1,000 rows. You can also drop it here.")}</p>
      <div class="buttons">{@render file(t("Choose a file"), true)}</div>
      <p class="quiet">{t("incentru reads the file and doesn't keep it.")}</p>
      <div class="field">
        <label for="paste">{t("Or paste the rows, with the names of the columns first")}</label>
        <textarea class="in" id="paste" rows="6" bind:value={pasted}></textarea>
      </div>
      <div class="buttons"><Button disabled={busy || !pasted.trim()} onclick={() => read({ text: pasted })}>{t("Use these rows")}</Button></div>
    </section>
  {:else if step === 1 && draft}
    <section class="panel">
      <h2>{t("Which column is what?")}</h2>
      <p class="quiet">{[source?.name, tn(draft.count, "{n} row", "{n} rows")].filter(Boolean).join(" · ")}</p>
      {#if draft.sheets.length > 1}
        <div class="field">
          <label for="sheet">{t("Sheet")}</label>
          <select class="in" id="sheet" value={draft.sheet} disabled={busy} onchange={(e) => read(source!, e.currentTarget.value)}>
            {#each draft.sheets as s (s)}<option value={s}>{s}</option>{/each}
          </select>
        </div>
      {/if}
      <!-- A name in two columns needs no question about one that has both. -->
      {#if draft.names && (fills[FULL] || !fills.first_name?.startsWith("="))}
        <div class="field">
          {@render fill(FULL, t("Full name, when it is in one column"), false, true, false)}
          {#if fills[FULL]}<label class="choice"><input type="checkbox" bind:checked={turns} />{t("The last name comes first")}</label>{/if}
        </div>
      {/if}
      {#each asked(inputs, fills) as i (i.key)}
        <div class="field">
          {@render fill(i.key, i.label, i.required, i.type !== "password", true)}
          {#if fills[i.key] === SAME}<div class="same"><Input input={{ ...i, required: true }} system={i.system || (id.startsWith("action:") ? form.steps_by_system[0]?.system : undefined)} id={"in-" + i.key} task={id} place={fills[i.within || ""] === SAME ? values[i.within || ""] : undefined} onchange={() => places.changed(i.key)} bind:value={values[i.key]} /></div>{/if}
        </div>
      {/each}
      {#if chooses}
        <fieldset>
          <legend>{t("What should happen?")}</legend>
          {#each parts as g (g.key)}<label class="choice"><input type="checkbox" bind:checked={stepsOn["@" + g.key]} />{g.title}</label>{/each}
          {#each optional as o (systemKey(o.s))}
            {#if several}<label class="choice"><input type="checkbox" bind:checked={systemsOn[systemKey(o.s)]} />{o.s.system}</label>{/if}
            {#each o.steps as st (st.id)}
              <label class={["choice", { inner: several }]}><input type="checkbox" bind:checked={stepsOn[st.id]} disabled={!systemsOn[systemKey(o.s)]} />{st.title}</label>
            {/each}
          {/each}
        </fieldset>
      {/if}
      <div class="buttons">
        <Button onclick={() => show(0)}>{t("Back")}</Button>
        <Button kind="primary" size="large" disabled={busy || !canCheck} onclick={check}>{t("Next: check every row")}</Button>
      </div>
    </section>
  {:else if step === 2 && list}
    <section class="panel">
      {#if list.state === "checking"}
        <h2 role="status">{t("Checking row {done} of {n}…", { done: Math.min(list.checked + 1, list.count), n: list.count })}</h2>
        <progress max={list.count} value={list.checked} aria-label={t("Rows checked")}></progress>
        <p class="quiet">{t("Nothing has changed yet. incentru checks each row with the system first.")}</p>
        <div class="buttons"><Button disabled={busy} onclick={stopCheck}>{t("Stop")}</Button></div>
      {:else}
        <h2>{t("{ready} of {n} rows are ready", { ready: list.ready, n: list.count })}</h2>
        {#if list.problem}<p class="problem"><Dot state="bad" />{list.problem}</p>{/if}
        <p class="quiet">{list.wrong ? t("Nothing has changed yet. Correct the rows in your spreadsheet and choose it again, or go on without them.") : t("Nothing has changed yet. incentru checked each row with the system first.")}</p>
        {#if permanent}<p class="problem"><Dot state="warn" />{permanent === runs ? t("Can't be undone") : tn(permanent, "{n} row can't be undone.", "{n} rows can't be undone.")}</p>{/if}
        <div class="buttons">
          <Button onclick={() => show(1)}>{t("Back")}</Button>
          {@render file(t("Choose the file again"), false)}
          <Button kind="primary" size="large" disabled={busy || runs < 1} onclick={start}>{tn(runs, "Do it for {n} row", "Do it for {n} rows")}</Button>
          {#if aside}<span class="quiet">{aside}</span>{/if}
        </div>
      {/if}
    </section>
    {#if list.state !== "checking" && list.rows?.length}<ListRows rows={list.rows} bind:without disabled={busy} />{/if}
  {:else if step === 3 && list}
    <ListRun bind:list buttons={[{ label: t("Back to Home"), href: "#home" }]} />
  {/if}
{/if}

<style>
  .top{display:flex;flex-direction:column;gap:22px;scroll-margin-top:24px}
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  h2{font-size:20px;font-weight:600}
  .over{border-color:var(--focus);outline:1px solid var(--focus)}
  .field{display:flex;flex-direction:column;gap:8px;align-items:flex-start;max-width:640px}
  .field > label,legend{font-size:16px;font-weight:500}
  .tag{color:var(--text-2);font-weight:400}
  .same{width:100%;padding-left:20px;border-left:2px solid var(--border)}
  fieldset{display:flex;flex-direction:column;gap:12px;margin:0;padding:0;border:0}
  legend{margin-bottom:12px}
  .choice{display:flex;align-items:flex-start;gap:14px;font-size:16px;font-weight:400;cursor:pointer}
  .inner{padding-left:34px}
  progress{width:100%;height:8px;accent-color:var(--primary)}
  .problem{display:flex;align-items:baseline;gap:8px}
  .pick{position:relative;display:inline-flex;align-items:center;justify-content:center;min-height:52px;padding:8px 24px;border:1px solid var(--border-strong);border-radius:12px;font-size:16px;font-weight:500;cursor:pointer}
  .pick:hover{background:var(--surface-2)}
  .pick.primary{border-color:transparent;background:var(--primary);color:var(--on-primary);font-weight:600}
  .pick.primary:hover{background:var(--primary-over)}
  .pick:focus-within{outline:2px solid var(--focus);outline-offset:2px}
  .pick input{position:absolute;width:1px;height:1px;opacity:0}
</style>
