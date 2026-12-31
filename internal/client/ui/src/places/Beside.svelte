<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // A task beside the script it replaces: compare the two until they agree, then let the task take over.
  import { onDestroy, onMount } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { copyText, readFile, saveFile } from "../lib/copies";
  import { setDraft } from "../lib/draft";
  import { locale, t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import { sure } from "../lib/sure.svelte";
  import type { Beside, BesideGiven, Besides, CopyFile, RoutineSummary, TaskForm } from "../lib/types";
  import { when } from "../lib/when";
  import BesideGroup from "../parts/BesideGroup.svelte";
  import BesideMarks from "../parts/BesideMarks.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Given from "../parts/Given.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Seg from "../parts/Seg.svelte";
  import Slab from "../parts/Slab.svelte";
  import Steps from "../parts/Steps.svelte";
  import { chosenColumns, countWords, ENOUGH, forAITool, givenTables, kindWords, toFix, verdictWords, working } from "./beside";
  import { routineFrom } from "./tasks";
  import Wait from "../parts/Wait.svelte";

  const id = app.route.arg || "";
  const path = `/api/tasks/${encodeURIComponent(id)}/beside`;
  let all = $state.raw<Besides>();
  let form = $state.raw<TaskForm>();
  let now = $state.raw<Beside>();
  let missing = $state(false);
  let error = $state("");
  let busy = $state(false);
  let at = $state("");
  let minutes = $state<number>();
  /** The way that is chosen, when there is no comparison to show or the person starts another. */
  let way = $state<Beside["kind"]>("file");
  let fresh = $state(false);
  let given = $state.raw<BesideGiven>();
  /** The file, to read another sheet of it. */
  let source = $state.raw<{ name?: string; data?: string; text?: string }>();
  let sheets = $state.raw<string[]>([]);
  let pasted = $state("");
  let by = $state("");
  /** The script's column for each of the task's. */
  let pairs = $state<Record<string, string>>({});
  let byHand = $state("");

  const script = $derived(all?.script || t("the script"));
  const starting = $derived(!now || fresh);
  const asks = $derived(!!form && (form.inputs.length > 0 || givenTables(form).length > 0));
  const day = (iso: string) => new Date(iso).toLocaleDateString(locale(), { day: "numeric", month: "long" });

  let timer: ReturnType<typeof setTimeout> | undefined;
  let gone = false;
  onDestroy(() => {
    gone = true;
    clearTimeout(timer);
  });
  onMount(async () => {
    try {
      const [a, f] = await Promise.all([get<Besides>(path), get<TaskForm>(`/api/tasks/${encodeURIComponent(id)}`)]);
      all = a;
      form = f;
      at = a.night?.at || "";
      minutes = a.night?.minutes;
      way = a.changes ? "change" : "file";
      app.title = t("Beside the script");
      show(a.now);
    } catch (e) {
      missing = true;
      error = (e as Error).message;
    }
  });

  // A page left open overnight follows the next comparison without interrupting a manual one.
  $effect(() => {
    if (!all?.night || fresh || (now && (working(now) || (!now.script_at && now.state === "waiting")))) return;
    const refresh = setInterval(async () => {
      if (busy || document.hidden) return;
      const previous = all;
      try {
        const next = await get<Besides>(path);
        if (!gone && !busy && all === previous && !fresh && now?.id === previous?.now?.id) {
          all = next;
          show(next.now);
        }
      } catch (e) {
        error = (e as Error).message;
      }
    }, 60000);
    return () => clearInterval(refresh);
  });

  /** show puts a comparison on the page, and follows it while it goes on. */
  function show(b: Beside | undefined) {
    clearTimeout(timer);
    timer = undefined;
    if (gone) return;
    now = b;
    if (!b) return;
    fresh = false;
    if (b.kind === "file" && b.state === "waiting") pair(b);
    if (!working(b)) return;
    const mine = setTimeout(async () => {
      try {
        const next = await get<Beside>(`/api/beside/${encodeURIComponent(b.id)}`);
        if (timer !== mine) return; // stopped meanwhile
        show(next);
        if (!working(next)) all = await get<Besides>(path);
      } catch (e) {
        if (timer === mine) error = (e as Error).message;
      }
    }, 700);
    timer = mine;
  }
  function pair(b: Beside) {
    by = b.by || "";
    pairs = Object.fromEntries((b.task_columns || []).map((c) => [c, Object.entries(b.columns || {}).find(([, to]) => to === c)?.[0] || ""]));
    if (!by && !b.task_columns?.length && b.script_columns?.length === 1) by = b.script_columns[0];
  }
  async function act(fn: () => Promise<unknown>) {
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
  const on = (b: Beside, what: string, body: unknown = {}) => post<Beside>(`/api/beside/${encodeURIComponent(b.id)}/${what}`, body);

  const read = (from: NonNullable<typeof source>, sheet = "") => act(async () => {
    const b = await post<Beside>(path + "/read", { ...from, sheet });
    source = from;
    sheets = b.sheets || [];
    show(b);
  });
  async function choose(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = "";
    if (!file || busy) return;
    if (file.size > 10 << 20) {
      error = t("The file is too large: at most 10 MB.");
      return;
    }
    await read({ name: file.name, data: await readFile(file) });
  }
  const compare = (b: Beside) => act(async () => {
    const columns = b.task_columns?.length ? chosenColumns(b, pairs) : {};
    show(await post<Beside>(path + "/file", { id: b.id, by, columns, ...given }));
  });
  const nightly = (on: boolean) => act(async () => {
    all = on ? await put<Besides>(path + "/night", { at, minutes }) : await api<Besides>("DELETE", path + "/night");
    if (now?.script_at && !fresh) show(all.now);
  });
  const before = () => act(async () => show(await post<Beside>(path + "/before", given || { inputs: {} })));
  const stop = (b: Beside) => act(async () => {
    clearTimeout(timer);
    timer = undefined;
    try {
      await on(b, "stop");
    } catch (e) {
      show(b); // it goes on
      throw e;
    }
    // What was read before the script ran is gone when that was stopped halfway.
    all = await get<Besides>(path);
    show(all.now);
  });
  const select = (b: Beside, group: number, choice: string) => act(async () => {
    now = await on(b, "choice", { group, choice });
    all = await get<Besides>(path);
  });
  const save = (b: Beside) => act(async () => {
    const f = await post<CopyFile>(`/api/beside/${encodeURIComponent(b.id)}/save`, { format: "xlsx" });
    saveFile(f);
    toast(t("Saved in Downloads: {name}", { name: f.name }));
  });
  async function drop(b: Beside) {
    if (!(await sure(t("Delete what this comparison read? How it ended stays."), t("Delete")))) return;
    await act(async () => {
      await api("DELETE", `/api/beside/${encodeURIComponent(b.id)}`);
      all = await get<Besides>(path);
      show(all.now);
    });
  }
  async function copy() {
    const text = forAITool(all?.script || "");
    if (await copyText(text)) toast(t("Copied. Paste it in your AI tool."));
    else byHand = text;
  }
  function again(kind: Beside["kind"]) {
    way = kind;
    fresh = true;
    error = "";
    given = undefined;
  }

  /** byHandOnly says the task needs rows each time, which a routine has nowhere to get from. */
  const byHandOnly = $derived(!!form && givenTables(form).length > 0);
  /** say is the one sentence of the page: how the comparison ended. */
  function say(b: Beside): string {
    if (all!.in_a_row > 1 && b.verdict === "same") return tn(all!.in_a_row, "Both gave the same result {n} time in a row.", "Both gave the same result {n} times in a row.");
    if (b.verdict === "different" && b.of > 0) return t("{same} of {of} came out the same.", { same: b.same.toLocaleString(locale()), of: b.of.toLocaleString(locale()) });
    return b.verdict === "unsure" ? t("Not sure") : verdictWords(b.verdict);
  }
  const runsIt = $derived(all?.routines.find((r) => r.on));
  /** takeOver turns on the routine that runs the task, or opens a new one that is filled in. */
  const takeOver = () => act(async () => {
    const r = all!.routines[0];
    if (r) {
      await put<RoutineSummary>(`/api/routines/${encodeURIComponent(r.id)}/on`, { on: true });
      all = await get<Besides>(path);
      return;
    }
    setDraft(routineFrom(form!, given?.inputs || {}));
    location.hash = to("routine", "new");
  });
</script>

{#snippet file(primary: boolean)}
  <label class={["pickfile", { primary }]}>
    <input type="file" accept=".csv,.tsv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={choose} disabled={busy} />
    <span>{primary ? t("Choose a file") : t("Choose another file")}</span>
  </label>
{/snippet}
{#snippet turnOff()}{t("Now turn off {script} where it runs, such as in Task Scheduler or cron, so that the two don't both make the changes.", { script })}{/snippet}

{#if missing}
  <PageHeader title={t("This task is not here")} line={t("Only a task of your own can be compared with a script.")} />
  <ErrorBox text={error} />
  <div class="buttons"><Button href="#tasks">{t("All tasks")}</Button></div>
{:else if all && form}
  <PageHeader back={{ href: "#tasks", label: t("Tasks") }} title={t("Beside {script}", { script })}>
    <Button kind="quiet" href={to("task", id)}>{t("Open the task")}</Button>
  </PageHeader>
  <article class="page">
  <p class="intro">{t("See whether the task does the same as {script}. incentru only reads here: the task changes nothing.", { script })}</p>

  {#if all.rewritten}
    <section class="confirm" aria-label={t("A new version of the task")}>
      <p>{all.rewritten_by ? t("{tool} wrote a new version of this task.", { tool: all.rewritten_by }) : t("Your AI tool wrote a new version of this task.")}</p>
      <div class="buttons"><Button kind="primary" href={to("own-task", all.rewritten)}>{t("Look at it")}</Button></div>
    </section>
  {/if}
  {#if error}<ErrorBox text={error} />{/if}

  {#if all.changes || all.night}
    {#if all.night_problem}
      <p class="quiet">{all.night_problem}</p>
    {/if}
    {#if !all.night_problem || all.night}
      <details class="fold">
        <summary>{all.night ? t("Comparing every night at {time} for a script that runs about {minutes} min", { time: all.night.at, minutes: all.night.minutes }) : t("Compare every night")}</summary>
        <p class="quiet">{t("Keep this computer and incentru on. Before starts 5 minutes early. After starts 2 minutes after the expected end. The task uses its own lists and default inputs.")}</p>
        <div class="buttons">
          {#if !all.night_problem}
            <label class="field">{t("Script starts (local time)")}<input class="in" type="time" bind:value={at} /></label>
            <label class="field">{t("Minutes it usually takes")}<input class="in" type="number" min="1" max="1320" bind:value={minutes} /></label>
            <Button disabled={busy || !at || !minutes || !Number.isInteger(minutes) || minutes < 1 || minutes > 1320 || (all.night?.at === at && all.night.minutes === minutes)} onclick={() => nightly(true)}>{all.night ? t("Save") : t("Compare every night")}</Button>
          {/if}
          {#if all.night}<Button disabled={busy} onclick={() => nightly(false)}>{t("Stop comparing every night")}</Button>{/if}
        </div>
      </details>
    {/if}
  {/if}
  {#if all.past[0]?.missed}
    <p class="problem"><Dot state="warn" />{when(all.past[0].at)} · {all.past[0].missed}</p>
  {/if}

  {#if starting}
    <section class="panel" aria-labelledby="way">
      <h2 id="way">{t("What does the script do?")}</h2>
      {#if all.changes}
        <div><Seg label={t("What does the script do?")} value={way} options={[{ value: "change", label: t("It changes something") }, { value: "file", label: t("It writes a file") }]} onpick={(v) => (way = v as Beside["kind"])} /></div>
      {/if}
      {#if way === "change"}
        <Steps steps={[t("Before"), t("Run the script"), t("After")]} now={0} />
        <p class="quiet">{t("Press Before, run the script, then press After. incentru compares what the script changed with what the task would have changed.")}</p>
        {#if asks}
          <h3>{t("Give the task what the script gets")}</h3>
          <Given {form} bind:given />
        {/if}
        <div class="buttons">
          {#if now}<Button onclick={() => (fresh = false)}>{t("Back")}</Button>{/if}
          <Button kind="primary" disabled={busy || (asks && !given)} onclick={before}>{t("Before")}</Button>
        </div>
      {:else}
        <p class="quiet">{t("Give incentru the file the script wrote: Excel or CSV, with the names of the columns in the first row. It is compared with the table the task gives now.")}</p>
        <div class="buttons">
          {#if now}<Button onclick={() => (fresh = false)}>{t("Back")}</Button>{/if}
          {@render file(true)}
        </div>
        <details class="fold">
          <summary>{t("Paste the rows instead")}</summary>
          <div class="field wide">
            <label for="paste">{t("The rows, with the names of the columns first")}</label>
            <textarea class="in" id="paste" rows="6" bind:value={pasted}></textarea>
          </div>
          <div class="buttons"><Button disabled={busy || !pasted.trim()} onclick={() => read({ text: pasted })}>{t("Use these rows")}</Button></div>
        </details>
      {/if}
    </section>
  {:else if now}
    {@const b = now}
    {#if b.state === "reading" || b.state === "checking"}
      <section class="panel">
        {#if b.kind === "change"}<Steps steps={[t("Before"), t("Run the script"), t("After")]} now={b.state === "reading" ? 0 : 2} />{/if}
        <h2 class="says" role="status"><Slab state="run" />{b.state === "reading" ? t("Reading what the task would change…") : t("Comparing…")}</h2>
        <progress max={b.count || 1} value={b.count ? b.checked : undefined} aria-label={t("Progress")}></progress>
        {#if b.state === "reading" && !b.script_at}<p class="quiet">{t("Don't run the script yet.")}</p>{/if}
        <div class="buttons"><Button disabled={busy} onclick={() => stop(b)}>{t("Stop")}</Button></div>
      </section>
    {:else if b.state === "waiting" && b.script_at}
      <section class="panel">
        <h2 class="says"><Slab state="wait" />{t("Before is done. After will run automatically.")}</h2>
        <div class="buttons"><Button disabled={busy} onclick={() => drop(b)}>{t("Delete what was read")}</Button></div>
      </section>
    {:else if b.state === "waiting" && b.kind === "change"}
      <section class="panel">
        <Steps steps={[t("Before"), t("Run the script"), t("After")]} now={1} />
        <h2 class="says"><Slab state="wait" />{t("Run {script} now, the way it always runs", { script })}</h2>
        <p class="quiet">{t("incentru has read what the task would change. Press After right after the script ends, so that nobody else changes something in between.")}</p>
        {@render remarks(b)}
        <div class="buttons">
          <Button kind="primary" disabled={busy} onclick={() => act(async () => show(await on(b, "after")))}>{t("After")}</Button>
          <Button onclick={() => again("change")}>{t("Start again")}</Button>
        </div>
      </section>
    {:else if b.state === "waiting"}
      <section class="panel" aria-labelledby="columns">
        <h2 id="columns">{t("Which column says which row is which?")}</h2>
        {#if b.file}<p class="quiet">{b.file}</p>{/if}
        {#if b.problem}<p class="problem"><Dot state="bad" />{b.problem}</p>{/if}
        {#if sheets.length > 1 && source}
          <div class="field">
            <label for="sheet">{t("Sheet")}</label>
            <select class="in" id="sheet" value={b.sheet} disabled={busy} onchange={(e) => read(source!, e.currentTarget.value)}>
              {#each sheets as s (s)}<option value={s}>{s}</option>{/each}
            </select>
          </div>
        {/if}
        <div class="field">
          <label for="by">{t("The column that names a row")}</label>
          <select class="in" id="by" bind:value={by}>
            <option value="">{t("Choose…")}</option>
            {#each (b.task_columns?.length ? b.task_columns : b.script_columns) || [] as c (c)}<option value={c}>{c}</option>{/each}
          </select>
          <span class="quiet">{t("Such as a login or a number, that no two rows share.")}</span>
        </div>
        {#if b.task_columns?.length}
          <table class="t small">
            <thead><tr><th scope="col">{t("The task's column")}</th><th scope="col">{t("The script's column")}</th></tr></thead>
            <tbody>
              {#each b.task_columns as c, i (c)}
                <tr><td id={"pair-" + i}>{c}</td><td>
                  <select class="in" aria-labelledby={"pair-" + i} value={pairs[c]} onchange={(e) => {
                    const v = e.currentTarget.value;
                    // A column of the script goes with one of the task's.
                    pairs = { ...Object.fromEntries(Object.entries(pairs).map(([k, x]) => [k, v && x === v ? "" : x])), [c]: v };
                  }}>
                    <option value="">{t("Not compared")}</option>
                    {#each b.script_columns || [] as s (s)}<option value={s}>{s}</option>{/each}
                  </select>
                </td></tr>
              {/each}
            </tbody>
          </table>
        {:else}
          <p class="quiet">{t("Columns with the same name are compared with each other.")}</p>
        {/if}
        {#if asks}
          <h3>{t("Give the task what the script gets")}</h3>
          <Given {form} bind:given />
        {/if}
        <div class="buttons">
          <Button onclick={() => again("file")}>{t("Back")}</Button>
          <Button kind="primary" disabled={busy || !by || (!!b.task_columns?.length && !pairs[by]) || (asks && !given)} onclick={() => compare(b)}>{t("Compare")}</Button>
          {#if by && b.task_columns?.length && !pairs[by]}<span class="quiet">{t("Choose the script's column for {column}.", { column: by })}</span>{/if}
        </div>
      </section>
    {:else if b.state === "failed"}
      <section class="panel">
        <h2 class="says"><Slab state="wait" />{t("The comparison stopped")}</h2>
        {#if b.problem}<p class="problem"><Dot state="bad" />{b.problem}</p>{/if}
        <div class="buttons"><Button kind={b.script_at ? undefined : "primary"} onclick={() => again(b.kind)}>{t("Start again")}</Button></div>
      </section>
    {:else}
      <section class="result" aria-labelledby="result">
        {#if b.script_at}<p class="quiet">{t("Nightly comparison")} · {when(b.script_at)}</p>{/if}
        <h2 id="result" class="key">{say(b)}</h2>
        {#if b.marks}<BesideMarks marks={b.marks} of={b.of} same={b.same} />{/if}
        <p class="quiet">{countWords(b, b.kind).join(" · ")}</p>
        {#if !b.current}<p class="problem"><Dot state="warn" />{t("The task was changed after this comparison. Compare again.")}</p>{/if}
        {#if b.unseen_values}<p class="problem"><Dot state="warn" />{tn(b.unseen_values, "incentru can't see {n} of the changes, such as a password or a message. Check it yourself.", "incentru can't see {n} of the changes, such as a password or a message. Check those yourself.")}</p>{/if}
        {@render remarks(b)}
        {#if b.kind === "change"}
          <dl class="sides">
            <div><dt>{t("The script")}</dt><dd>{kindWords(b.by_script)}</dd></div>
            <div><dt>{t("The task would")}</dt><dd>{kindWords(b.by_task)}</dd></div>
          </dl>
        {/if}
        {#if b.script_only?.length}<p class="quiet">{t("Only the script's file has: {columns}.", { columns: b.script_only.join(", ") })}</p>{/if}
        {#if b.task_only?.length}<p class="quiet">{t("Only the task has: {columns}.", { columns: b.task_only.join(", ") })}</p>{/if}
        {#if b.groups.length}
          <table class="t differs">
            <thead><tr><th scope="col">{t("What differs")}</th><th scope="col">{t("The script")}</th><th scope="col">{t("The task")}</th><th scope="col"><span class="sr">{t("What to do about these differences")}</span></th></tr></thead>
            {#each b.groups as g (`${b.id} ${b.finished} ${g.n}`)}<BesideGroup of={b} group={g} {busy} onchoose={(c) => select(b, g.n, c)} />{/each}
          </table>
        {/if}
        <div class="buttons">
          {#if b.kind === "file"}
            <Button disabled={busy} onclick={() => act(async () => show(await on(b, "again")))}>{t("Compare the same file again")}</Button>
            <Button onclick={() => again("file")}>{t("Compare another file")}</Button>
          {:else}
            <Button onclick={() => again("change")}>{t("Compare again")}</Button>
          {/if}
          {#if b.verdict !== "nothing" && toFix(b)}<Button kind="primary" onclick={copy}>{t("Copy for your AI tool")}</Button>{/if}
          {#if b.groups.length}<Button kind="quiet" disabled={busy} onclick={() => save(b)}>{t("Save as a spreadsheet")}</Button>{/if}
        </div>
        {#if b.verdict !== "nothing" && toFix(b)}<p class="quiet">{t("Your AI tool gets the task, the counts and a few examples, with a placeholder for every value.")}</p>{/if}
        {#if byHand}<div class="field wide"><label for="by-hand">{t("Copy this text")}</label><textarea class="in" id="by-hand" rows="4" readonly value={byHand}></textarea></div>{/if}
      </section>
    {/if}
  {/if}

  {#if all.in_a_row > 0}
    <section class="over" aria-labelledby="over">
      <h2 id="over" class="sr">{t("Let the task take over")}</h2>
      {#if runsIt && !byHandOnly}
        <p class="problem"><Dot state="ok" />{t("The routine {name} runs the task.", { name: runsIt.name })}</p>
        <p>{@render turnOff()}</p>
        <div class="buttons"><Button href={to("routine", runsIt.id)}>{t("Open the routine")}</Button></div>
      {:else if byHandOnly}
        <p>{t("The task needs its rows each time, so a routine can't run it. Run the task yourself in place of {script}, and turn off {script} where it runs, such as in Task Scheduler or cron.", { script })}</p>
        <div class="buttons"><Button kind={all.in_a_row >= ENOUGH ? "primary" : "secondary"} href={to("task", id)}>{t("Open the task")}</Button></div>
      {:else}
        <p class="quiet">{all.in_a_row < ENOUGH
          ? t("The two agree. Compare them on a few more days before you turn the script off.")
          : t("The two agreed {n} times in a row.", { n: all.in_a_row })}
          {all.routines.length ? t("The routine {name} then runs the task by itself.", { name: all.routines[0].name }) : t("Choose when the task runs by itself. When the routine is on, turn off {script} where it runs, such as in Task Scheduler or cron, so that the two don't both make the changes.", { script })}</p>
        <div class="buttons"><Button kind={all.in_a_row >= ENOUGH ? "primary" : "secondary"} disabled={busy} onclick={takeOver}>{all.routines.length ? t("Turn on {name}", { name: all.routines[0].name }) : t("Let the task take over")}</Button></div>
      {/if}
    </section>
  {/if}

  {#if all.past.length}
    <table class="t past" aria-label={t("Past comparisons")}>
      <thead><tr><th scope="col">{t("Compared")}</th><th scope="col">{t("How")}</th><th scope="col">{t("Result")}</th><th scope="col">{t("The same")}</th></tr></thead>
      <tbody>
        {#each all.past as p (p.id + p.at)}
          <tr>
            <td><span class="when"><Slab state={p.verdict === "same" ? "done" : p.verdict === "nothing" ? "dim" : "wait"} /><strong>{when(p.at)}</strong></span></td>
            <td class="quiet">{p.script_at ? t("Nightly comparison") : p.kind === "file" ? t("the script's file") : t("before and after")}</td>
            <td class="quiet">{p.missed || (p.verdict === "unsure" ? t("Not sure") : countWords(p, p.kind).join(" · ") || verdictWords(p.verdict))}</td>
            <td class={{ off: p.verdict !== "same" }}>{p.of ? t("{same} of {of}", { same: p.same.toLocaleString(locale()), of: p.of.toLocaleString(locale()) }) : ""}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
  {#if now?.state === "done" && !starting}
    {@const b = now}
    <p class="quiet kept">{t("What was read is kept encrypted until {date}.", { date: day(b.kept) })} <Button kind="quiet" size="small" disabled={busy} onclick={() => drop(b)}>{t("Delete what was read")}</Button></p>
  {/if}
  </article>
{/if}

{#snippet remarks(b: Beside)}
  {#if b.problem}<p class="problem"><Dot state="bad" />{b.problem}</p>{/if}
  {#each b.why || [] as w, i (i)}<p class="problem"><Dot state="warn" />{w}</p>{/each}
  {#each b.notes || [] as n, i (i)}<p class="quiet">{n}</p>{/each}
{/snippet}

<Wait on={!(all && form) && !missing} what={t("Opening this task")} />

<style>
  .field{display:flex;flex-direction:column;gap:4px;align-items:flex-start;max-width:460px}
  .field > label{font-weight:500}
  .wide{max-width:none;align-items:stretch;margin-top:8px}
  .says{display:flex;align-items:center;gap:10px}
  .page{display:flex;flex-direction:column;gap:24px;max-width:940px;padding:10px 12px 0;animation:ic-in var(--in) var(--ease) both}
  .intro{color:var(--t3)}
  .result{display:flex;flex-direction:column;gap:14px}
  .key{margin-top:-18px;font-size:var(--f-k);font-weight:500;line-height:1.35;text-wrap:balance}
  .over{display:flex;flex-direction:column;gap:8px}
  .when{display:flex;align-items:center;gap:12px}
  .when strong{font-weight:500}
  .off{color:var(--wa)}
  .differs,.past{table-layout:auto}
  .differs thead th:first-child{width:30%}
  .differs thead th:nth-child(2),.differs thead th:nth-child(3){width:22%}
  @media (max-width:640px){.differs{display:block}.differs thead{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}.past th:nth-child(2),.past td:nth-child(2){display:none}.page{padding-inline:0}}
  .sides{display:flex;flex-direction:column;gap:4px;margin:0}
  .sides > div{display:flex;flex-wrap:wrap;gap:0 10px}
  .sides dt{min-width:130px;color:var(--t2)}
  .sides dd{margin:0}
  .kept{display:flex;flex-wrap:wrap;align-items:center;gap:2px 6px;padding-top:10px;border-top:1px solid var(--ln)}
  progress{width:100%;height:6px}
  details > .buttons{margin-top:8px;align-items:end}
  details input{max-width:12em}
</style>
