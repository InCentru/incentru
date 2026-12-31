<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script module lang="ts">
  import { holds } from "../lib/unsaved";

  let unsavedTask = () => false;
  holds(() => unsavedTask());
</script>

<script lang="ts">
  import { onDestroy, onMount, tick } from "svelte";
  import { api, get, post } from "../lib/api";
  import { ruleWords } from "../lib/brake";
  import { saveText } from "../lib/copies";
  import { takeMade, takeSteps } from "../lib/draft";
  import { addRun, blank, count, MOST_STEPS, tidy } from "../lib/edit";
  import { Editing, PANE } from "../lib/editing.svelte";
  import { changes, type Change, type Seen, type Word } from "../lib/editwords";
  import { N_, t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import type { OwnTable, OwnTask, OwnTaskFile, OwnTaskShared, OwnTaskWords, StopRule } from "../lib/types";
  import EditPane from "../edit/EditPane.svelte";
  import Row from "../edit/Row.svelte";
  import { said } from "../edit/say.svelte";
  import Steps from "../edit/Steps.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Offer from "../parts/Offer.svelte";
  import Plus from "../edit/Plus.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import TaskLook from "../parts/TaskLook.svelte";
  import Wait from "../parts/Wait.svelte";

  const arg = app.route.arg || "";
  /** The task an AI tool wrote that this one is made of, or "". */
  let written = $state(arg.startsWith("written:") ? arg.slice(8) : "");
  const id = arg === "new" || arg.startsWith("written:") ? "" : arg;
  const path = `/api/own-tasks/${encodeURIComponent(id)}`;
  let own = $state.raw<OwnTask>();
  let e = $state.raw<Editing>();
  /** The task of the person that a written one is a newer version of. */
  let over = $state.raw<OwnTask["over"]>();
  let error = $state("");
  let busy = $state(false);
  let deleting = $state(false);
  let shared = $state.raw<OwnTaskShared>();
  let offering = $state(false);
  let saved = $state("");
  let shareBox = $state<HTMLElement>();
  /** The task as it was before an AI tool changed it, with the one it wrote. */
  let answer = $state.raw<{ was: Seen; written: string }>();

  onMount(async () => {
    try {
      if (id) own = await get<OwnTask>(path);
      const start = own || (written ? await get<OwnTask>(`/api/written-tasks/${encodeURIComponent(written)}`) : takeMade());
      over = start?.over;
      const made = new Editing(start?.task || blank(), !!own?.file);
      if (!start) for (const f of takeSteps()) {
        const form = await made.form(f);
        if (form) made.change((task) => {
          addRun(task, form, made.forms);
          made.suggest(task, form);
        });
      }
      await made.check();
      if (start) made.reveal();
      saved = id ? now(made.task) : "";
      if (made.task.steps.length || made.task.tables?.length) made.choose("", "name");
      else made.add({});
      e = made;
      unsavedTask = () => changed;
    } catch (err) {
      error = (err as Error).message;
    }
  });
  onDestroy(() => {
    e?.stop();
    said.text = "";
    unsavedTask = () => false;
  });

  const now = (task: OwnTaskFile) => JSON.stringify(tidy(task));
  const readOnly = $derived(!!own?.file);
  const changed = $derived(!!e && !readOnly && (id ? now(e.task) !== saved || !!written : !!written || now(e.task) !== now(blank())));
  const wrongs = (n: number) => tn(n, "{n} thing to put right", "{n} things to put right");
  const problems = $derived(e?.problems || []);
  const news = $derived<Change[] | undefined>(answer && e ? changes(answer.was, e) : undefined);
  const cannot = $derived(busy || !!answer || !e?.checked || problems.length > 0);
  const standing = $derived(readOnly ? "" : !e?.checked ? t("checking…") : problems.length ? wrongs(problems.length) : changed ? t("not saved") : id ? t("saved") : "");

  /** save keeps the task as one of the person's own; place is the id of the one whose place it takes. */
  async function save(place = "") {
    if (!e || busy) return;
    busy = true;
    error = "";
    try {
      await e.check();
      e.reveal();
      if (e.failed) return;
      if (e.problems.length) {
        toast(wrongs(e.problems.length));
        return;
      }
      const k = await post<OwnTask>("/api/own-tasks", { id: place || id, written, task: tidy(e.task) });
      saved = now(e.task);
      written = "";
      toast(t("Saved."));
      if (place || !id) location.hash = to(place ? "beside" : "task", "own:" + k.id);
      else own = k;
    } catch (err) {
      error = (err as Error).message;
    } finally {
      busy = false;
    }
  }
  async function checkNow() {
    if (!e) return;
    await e.check(true);
    if (e.failed) return;
    e.reveal();
    toast(e.problems.length ? wrongs(e.problems.length) : e.draft?.warnings?.[0] || t("Nothing is wrong. It can run."));
  }

  /** put makes the task another one, as one change. */
  const put = (task: OwnTaskFile) => e?.change((x) => {
    for (const k of Object.keys(x)) delete (x as unknown as Record<string, unknown>)[k];
    Object.assign(x, structuredClone(task));
  });
  function back(a: OwnTaskWords) {
    if (!e || !a.task || !a.written) return;
    const was: Seen = { task: e.task, draft: e.draft, forms: e.forms };
    const { script, left_out } = was.task;
    put({ ...a.task, ...(script ? { script } : {}), ...(left_out ? { left_out } : {}) });
    answer = { was, written: a.written };
  }
  $effect(() => {
    if (e) e.marked = (news || []).filter((c) => c.now).map((c) => c.step);
  });
  function keep() {
    written = answer?.written || written;
    answer = undefined;
    e?.choose("", "name");
  }
  function discard() {
    if (!answer) return;
    const { was, written: gone } = answer;
    put(was.task);
    answer = undefined;
    e?.choose("", "name");
    api("DELETE", "/api/written-tasks/" + encodeURIComponent(gone)).catch(() => {}); // it also goes away by itself
  }

  function keys(ev: KeyboardEvent) {
    if (!e || readOnly || answer || ev.altKey || !(ev.ctrlKey || ev.metaKey) || (ev.target as HTMLElement).closest?.("input:not([type=checkbox]),textarea")) return;
    const key = ev.key.toLowerCase();
    if (key === "z" && !ev.shiftKey) e.undo();
    else if ((key === "z" && ev.shiftKey) || key === "y") e.redo();
    else return;
    ev.preventDefault();
  }

  async function share() {
    busy = true;
    error = "";
    try {
      shared = await post<OwnTaskShared>(path + "/share", {});
      await tick();
      shareBox?.focus({ preventScroll: true });
      shareBox?.scrollIntoView({ block: "nearest" });
    } catch (err) {
      error = (err as Error).message;
    } finally {
      busy = false;
    }
  }
  function saveShared() {
    if (!shared) return;
    saveText(shared.name, shared.text, "application/json");
    toast(t("Saved in Downloads: {name}", { name: shared.name }));
    shared = undefined;
  }
  async function drop() {
    busy = true;
    try {
      await api("DELETE", path);
      saved = e ? now(e.task) : "";
      toast(t("{name} is deleted.", { name: own?.task.name || "" }));
      location.hash = "#tasks";
    } catch (err) {
      error = (err as Error).message;
      deleting = false;
    } finally {
      busy = false;
    }
  }

  const tableLine = (x: OwnTable): { text: string; parts: Record<string, Word> } => {
    const list = { part: "label", words: x.label || t("Choose…") };
    const from = e?.draft?.tables[x.key];
    if (x.from?.result) return { text: N_("Take {list} from what a task did"), parts: { list } };
    if (x.from) return { text: N_("Read {list} from {system}"), parts: { list, system: { part: "from", words: from?.system || e?.task.systems?.[x.from.system || ""]?.name || t("Choose…") } } };
    return { text: N_("Take the rows of {list} from me"), parts: { list } };
  };
  const rows = (key: string) => {
    const n = e?.countOf({ table: key });
    return n === undefined ? "" : tn(n, "{n} row", "{n} rows", { n: n.toLocaleString() });
  };
  const stopParts = (all: StopRule[]) => ({ rules: { part: "stop_if", words: all.map(ruleWords).join(", ") } });
</script>

<svelte:window onkeydown={keys} />

{#snippet plus(words: string, on: boolean, act: () => void)}
  <button type="button" class="add" aria-controls={PANE} aria-expanded={on} data-add onclick={act}><Plus />{words}</button>
{/snippet}

{#if e}
  <PageHeader back={id || arg.startsWith("written:") ? { href: id ? to("task", "own:" + id) : to("task", arg), label: t("Tasks") } : undefined} title={e.task.name || (id ? t("Your task") : t("New task"))} line={readOnly ? t("This task is written in a file on this computer. Change it there.") : undefined}>
    {#snippet after()}<span class="standing" role="status">{standing}</span>{/snippet}
    {#if !readOnly}
      <Button kind="quiet" disabled={!e.canUndo || !!answer} onclick={() => e?.undo()}>{t("Undo")}</Button>
      <Button kind="quiet" disabled={!e.canRedo || !!answer} onclick={() => e?.redo()}>{t("Redo")}</Button>
      <Button onclick={checkNow}>{t("Check now")}</Button>
      {#if over}
        <Button disabled={cannot} onclick={() => save()}>{t("Save as another task")}</Button>
        <Button kind="primary" disabled={cannot} onclick={() => save(over?.id)}>{t("Save over {name}", { name: over.name })}</Button>
      {:else}
        <Button kind="primary" disabled={cannot || !changed} onclick={() => save()}>{t("Save")}</Button>
      {/if}
    {/if}
  </PageHeader>
  <div class="split edit">
    <div class="main">

      {#if own?.problem}<p class="problem"><Dot state="bad" />{own.problem}</p>{/if}
      {#if error || e.failed}<ErrorBox text={error || e.failed} />{/if}

      <div class="steps">
        <Row {e} step="" text={N_("This task is called {name}")} parts={{ name: { part: "name", words: e.task.name || t("give it a name") } }} first="name" title={t("Name")} />
        {#each e.task.inputs || [] as q (q.key)}
          <Row {e} step="" text={N_("Ask for: {question}")} parts={{ question: { part: "ask." + q.key, words: q.label || t("Choose…") } }} first={"ask." + q.key} title={t("The question")} count={q.required ? "" : t("optional")} />
        {/each}
        {#each e.task.tables || [] as x (x.key)}
          {@const says = tableLine(x)}
          <Row {e} step={x.key} text={says.text} parts={says.parts} first="label" title={x.label} count={rows(x.key)} unread={e.unreadAt({ table: x.key })} />
        {/each}
        <Steps {e} steps={e.task.steps} />
        {#if !readOnly && count(e.task) < MOST_STEPS}{@render plus(t("Add a step"), !!e.adding && !Object.keys(e.adding).length, () => e?.add({}))}{/if}
        {#if e.task.stop_if?.length}
          <Row {e} step="" text={"{rules}"} parts={stopParts(e.task.stop_if)} first="stop_if" title={t("When it is too much")} />
        {:else if !readOnly && e.task.steps.length}
          {@render plus(t("Stop when it is too much"), e.chosen?.part === "stop_if", () => e?.choose("", "stop_if"))}
        {/if}
        {#if e.task.result?.columns.length}
          <Row {e} step="" text={N_("Show {columns} in the result")} parts={{ columns: { part: "result", words: e.task.result.columns.map((c) => c.name || "…").join(", ") } }} first="result" title={t("Result")} />
        {:else if !readOnly && e.task.steps.length}
          {@render plus(t("Show a table once it ran"), e.chosen?.part === "result", () => e?.choose("", "result"))}
        {/if}
        {#each e.draft?.warnings || [] as warning, i (i)}<p class="problem"><Dot state="warn" />{warning}</p>{/each}
        {#each problems.filter((p) => !p.step && ["steps", "tables", "stop"].includes(p.part || "")) as p, i (i)}<p class="problem"><Dot state="warn" />{p.says}</p>{/each}
      </div>

      {#if id}
        <div class="buttons">
          {#if !own?.problem}<Button disabled={busy || changed} onclick={() => { offering = false; share(); }}>{t("Save to a file")}</Button>
            <Button disabled={busy || changed} onclick={() => { shared = undefined; offering = true; }}>{t("Offer it to everybody")}</Button>{/if}
          {#if !readOnly}<Button kind="quiet" onclick={() => (deleting = true)}>{t("Delete")}</Button>{/if}
          {#if changed && !own?.problem}<span class="quiet">{t("Save your changes before you save it to a file or offer it.")}</span>{/if}
        </div>
        {#if deleting}
          <div class="confirm" role="group" aria-label={t("Delete")}>
            <p>{t("Delete {name}? What it did stays in Activity.", { name: own?.task.name || "" })}</p>
            <div class="buttons"><Button onclick={() => (deleting = false)}>{t("Keep it")}</Button><Button kind="primary" disabled={busy} onclick={drop}>{t("Delete it")}</Button></div>
          </div>
        {/if}
        {#if offering && !changed}<Offer kind="task" {id} onclose={() => (offering = false)} />{/if}
        {#if shared}
          <section class="confirm" tabindex="-1" bind:this={shareBox} aria-labelledby="share">
            <h2 id="share">{t("This is all the file will hold")}</h2>
            <p>{t("Anyone you give it to can add this task and run it on their own systems. It names none of your systems and holds no passwords.")}</p>
            {#if shared.asked.length}<p>{t("These hold something of yours, so whoever opens the file is asked for them: {details}.", { details: shared.asked.join(", ") })}</p>{/if}
            {#if shared.reworded}<p>{t("Names and addresses in the task's texts are replaced.")}</p>{/if}
            <TaskLook look={shared.look} />
            <div class="buttons"><Button onclick={() => (shared = undefined)}>{t("Cancel")}</Button><Button kind="primary" onclick={saveShared}>{t("Save the file")}</Button></div>
          </section>
        {/if}
      {/if}
      <p class="sr" aria-live="polite">{said.text}</p>
    </div>
    <EditPane {e} {id} {news} onback={back} onkeep={keep} ondiscard={discard} />
  </div>
{:else if error}
  <PageHeader title={t("This task is not here")} line={t("It may have been deleted.")} />
  <ErrorBox text={error} />
{/if}

<Wait on={!e && !error} what={t("Opening this task")} />

<style>
  .standing{margin-left:4px;color:var(--t3)}
  .edit{--pane-w:420px;margin-top:calc(-1 * var(--gap))}
  .main{padding-top:18px}
  .main{display:flex;flex-direction:column;gap:20px;min-width:0}
  .steps{display:flex;flex-direction:column;width:100%;max-width:700px}
  .add{display:flex;align-items:center;gap:12px;align-self:flex-start;min-height:34px;padding:0 10px 0 11px;border:0;border-radius:7px;background:none;color:var(--t3);font:inherit;cursor:pointer;transition:color .12s,background .12s}
  .add:hover,.add[aria-expanded="true"]{color:var(--t1);background:var(--hov)}
  .confirm:focus{outline:none}
  @media (max-width:1140px){.edit{--pane-w:340px}}
  @media (pointer:coarse){.add{min-height:44px}}
</style>
