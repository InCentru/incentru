<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { tick } from "svelte";
  import { canMove, move, remove, runs, spot, type Where } from "../lib/edit";
  import { PANE, type Editing } from "../lib/editing.svelte";
  import { detailWords, eachSentence, ifWords, listName, sentence, stepName, type Change } from "../lib/editwords";
  import { toField, toValue } from "../lib/fields";
  import { t } from "../lib/i18n";
  import type { OwnTaskFileStep, OwnTaskWords, TaskInput } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import Input from "../parts/Input.svelte";
  import Pane from "../parts/Pane.svelte";
  import AddPart from "./AddPart.svelte";
  import { announce } from "./say.svelte";
  import StepPart from "./StepPart.svelte";
  import TablePart from "./TablePart.svelte";
  import TaskPart from "./TaskPart.svelte";
  import Words from "./Words.svelte";

  /** The part of the task that is chosen, the other parts of its step, and what an AI tool changed. */
  let { e, id, news, onback, onkeep, ondiscard }: {
    e: Editing;
    id: string;
    /** What an AI tool changed, until the person keeps or discards it. */
    news?: Change[];
    onback: (answer: OwnTaskWords) => void;
    onkeep: () => void;
    ondiscard: () => void;
  } = $props();

  const at = $derived(e.chosen);
  const step = $derived(at?.step ? e.stepOf(at.step) : undefined);
  const table = $derived(at?.step ? e.task.tables?.find((x) => x.key === at.step) : undefined);
  const q = $derived(at && !at.step && at.part.startsWith("ask.") ? e.task.inputs?.find((x) => "ask." + x.key === at.part) : undefined);
  const form = $derived(step ? e.forms[e.formOf(step)] : undefined);
  const inside = $derived(step ? spot(e.task, step.key)?.over.at(-1) : undefined);
  const input = $derived(at?.part.startsWith("input.") ? form?.inputs.find((i) => "input." + i.key === at.part) : undefined);

  const title = $derived.by(() => {
    if (news) return t("What changed");
    if (e.adding) return e.task.steps.length ? t("What should happen next?") : t("What should happen first?");
    if (table) return table.label || t("List");
    if (q) return t("The question");
    if (step) {
      if (input) return input.label;
      if (at!.part.startsWith("each")) return t("What it goes through");
      if (at!.part === "if") return t("Only if");
      if (step.list) return t("What it does with the list");
      if (step.ask_model) return t("Ask a model");
      return stepName(e, step.key);
    }
    return at?.part === "stop_if" ? t("When it is too much") : at?.part === "result" ? t("Result") : t("Name");
  });
  const line = $derived.by(() => {
    if (!step || news) return "";
    const system = e.draft?.steps[step.key]?.system || e.task.systems?.[step.system || ""]?.name;
    const what = input ? stepName(e, step.key) : "";
    const list = inside ? listName(e, inside.each) : step.each && runs(step) ? listName(e, step.each) : "";
    return [what, system && t("in {system}", { system }), list && t("for each of {list}", { list })].filter(Boolean).join(", ");
  });
  /** What is wrong here and has no place of its own in the pane. */
  const wrong = $derived.by(() => {
    if (!at?.step) return at?.part.startsWith("ask.") ? e.problemsOf("", at.part) : [];
    const own = (part: string) => /^(if|each\.where)\.\d/.test(part) || (!!table && part.startsWith("input."));
    if (table) return e.problemsOf(table.key).filter((p) => !own(p.part || ""));
    return e.problemsOf(at.step, at.part.startsWith("list") ? "list" : at.part).filter((p) => !own(p.part || ""));
  });
  const warnings = $derived(at?.step ? e.warningsOf(at.step, at.part) : []);
  const elsewhere = $derived(at?.step && step ? e.problemsOf(at.step).filter((p) => !wrong.includes(p) && !((p.part || "") + ".").startsWith(at.part + ".")) : []);

  /** The parts of the step, as a name and what it is now. */
  const parts = $derived.by((): { part: string; label: string; words: string }[] => {
    const s = step;
    if (!s || s.list) return s ? [{ part: "if", label: t("Only if"), words: conditions(s) }] : [];
    const out: { part: string; label: string; words: string }[] = [];
    const all = sentence(e, s).parts;
    if (runs(s)) {
      out.push({ part: "run", label: t("Does"), words: all.action.words });
      if (all.system) out.push({ part: "system", label: t("System"), words: all.system.words });
    }
    if (s.ask_model) out.push({ part: "ask_model", label: t("Asks"), words: all.question.words });
    if (s.watch) out.push({ part: "run", label: t("Does"), words: all.topics.words });
    if (s.each || (runs(s) && !inside)) out.push({ part: "each", label: t("For each of"), words: s.each ? Object.values(eachSentence(e, s).parts).map((w) => w.words).join(" · ") : t("Once") });
    out.push({ part: "if", label: t("Only if"), words: conditions(s) });
    return out;
  });
  const conditions = (s: OwnTaskFileStep) => (s.if || []).map((c) => ifWords(e, s.key, c)).join(t(" and ")) || t("Always");
  const details = $derived(runs(step || ({} as OwnTaskFileStep)) ? form?.inputs || [] : []);
  const usual = $derived(details.filter((i) => !i.more || i.required || step?.input?.[i.key]));
  const more = $derived(details.filter((i) => !usual.includes(i)));

  const edit = (f: (x: NonNullable<typeof q>) => void, what?: string) => e.change((task) => {
    const x = task.inputs?.find((i) => i.key === q?.key);
    if (x) f(x);
  }, what);
  const asInput = $derived<TaskInput | undefined>(q && { key: q.key, label: t("Filled in beforehand"), type: q.type || "text", required: false });

  function shift(by: -1 | 1) {
    e.change((task) => move(task, step!.key, by));
    announce(by < 0 ? t("Moved up") : t("Moved down"));
  }
  function out() {
    const key = at!.step;
    const isStep = !!step; // closing the pane lets go of the step
    e.close();
    e.change((task) => {
      if (isStep) remove(task, key);
      else task.tables = task.tables!.filter((x) => x.key !== key);
    });
    announce(t("Taken out. Undo brings it back."));
  }
  const after = $derived<Where | undefined>(step ? { after: step.key } : undefined);

  // Chosen with the keyboard, or from something that is gone now, the pane gets the focus.
  let keyed = false;
  let before = "";
  $effect(() => {
    const now = JSON.stringify([e.chosen, e.adding, !!news]);
    if (now === before) return;
    const first = !before;
    before = now;
    if (first || (!e.chosen && !e.adding && !news)) return;
    // Where the pane follows the page, it comes into view.
    if (window.matchMedia?.("(max-width:900px)").matches) void tick().then(() => document.getElementById(PANE)?.scrollIntoView?.({ block: "start" }));
    if (!keyed && document.activeElement && document.activeElement !== document.body) return;
    void tick().then(() => {
      const pane = document.getElementById(PANE);
      const part = e.chosen?.part || "";
      const place = pane?.querySelector<HTMLElement>(`[data-focus="${part}"]`) || pane?.querySelector<HTMLElement>(`[data-focus-in="${part}"] :is(select,button)`);
      (place || pane?.querySelector<HTMLElement>("h2"))?.focus();
    });
  });
  const back = () => {
    const last = e.last;
    return last.step || last.part ? `[data-step="${last.step}"] [data-part="${last.part}"], [data-step="${last.step}"] button` : "";
  };
</script>

<svelte:window onkeydowncapture={() => (keyed = true)} onpointerdowncapture={() => (keyed = false)} />

{#snippet hole(part: string, label: string, words: string, wrong: boolean)}
  <dt>{label}</dt>
  <dd><button type="button" class={["hole", at?.part === part && "on", wrong && "wrong"]} aria-pressed={at?.part === part} onclick={() => e.choose(step!.key, part)}>{words}</button>{#if e.hidden(step!.key, part)}<span class="quiet">{" · "}{t("hidden from AI tools")}</span>{/if}</dd>
{/snippet}
{#snippet rows(all: TaskInput[])}
  {#each all as i (i.key)}{@const part = "input." + i.key}{@render hole(part, i.label, detailWords(e, step!.key, step!.input?.[i.key], i), e.problemsOf(step!.key, part).length > 0)}{/each}
{/snippet}

{#snippet say()}{#if !e.readOnly}<Words {e} {id} about={step || table ? [title, line || (step && stepName(e, step.key))].filter(Boolean).join(", ") : ""} {onback} />{/if}{/snippet}
{#snippet apart()}{#if !e.readOnly}<div class="say">{@render say()}</div>{/if}{/snippet}

{#if e.chosen || e.adding || news}
  <Pane id={PANE} {title} {back} bind:open={() => true, () => { if (news) return; e.close(); }}>
    <fieldset class="body" disabled={e.readOnly}>
      {#if line}<p class="where">{line}</p>{/if}
      {#if news}
        {#if news.length}
          <ul class="news">
            {#each news as c, n (n)}
              <li><strong>{c.part}</strong>{#if c.was}<span class="was"><span class="sr">{t("Before:")}{" "}</span>{c.was}</span>{/if}{#if c.now}<span><span class="sr">{t("Now:")}{" "}</span>{c.now}</span>{/if}</li>
            {/each}
          </ul>
        {:else}<p>{t("It is the same as before.")}</p>{/if}
        <div class="buttons"><Button kind="primary" onclick={onkeep}>{t("Keep it")}</Button><Button onclick={ondiscard}>{t("Discard")}</Button></div>
        <p class="quiet">{t("It is not saved until you save the task.")}</p>
      {:else if e.adding}
        {#key JSON.stringify(e.adding)}<AddPart {e} where={e.adding} />{/key}
        {@render apart()}
      {:else if at}
        {#each [...wrong, ...warnings] as p, i (i)}<p class="problem"><Dot state="warn" />{p.says}</p>{/each}
        {#if step}
          {#key at.step}<StepPart {e} {step} part={at.part} />{/key}
          {#each elsewhere as p, i (i)}<p class="problem"><Dot state="warn" />{p.says}</p>{/each}
          {@render say()}
          <dl>
            {#each parts as p (p.part)}{@render hole(p.part, p.label, p.words, e.problemsOf(step.key, p.part).length > 0)}{/each}
            {@render rows(usual)}
          </dl>
          {#if more.length}<details class="fold"><summary>{t("More options")}</summary><dl>{@render rows(more)}</dl></details>{/if}
          {#if !e.readOnly}
            <div class="buttons">
              <Button size="small" onclick={() => e.add(after!)}>{t("Add a step after this")}</Button>
              <Button kind="quiet" size="small" disabled={!canMove(e.task, step.key, -1)} onclick={() => shift(-1)}>{t("Move up")}</Button>
              <Button kind="quiet" size="small" disabled={!canMove(e.task, step.key, 1)} onclick={() => shift(1)}>{t("Move down")}</Button>
              <Button kind="quiet" size="small" onclick={out}>{t("Take out")}</Button>
            </div>
          {/if}
        {:else if table}
          <TablePart {e} {table} />
          {#if !e.readOnly}<div class="buttons"><Button kind="quiet" size="small" onclick={out}>{t("Take out this list")}</Button></div>{/if}
        {:else if q && asInput}
          <label class="field"><span>{t("What it asks")}</span><input class="in" data-focus={at.part} maxlength="80" autocomplete="off" value={q.label} oninput={(ev) => { const v = ev.currentTarget.value; edit((x) => (x.label = v), "ask " + q.key); }} /></label>
          <label class="check"><input type="checkbox" checked={!!q.required} onchange={(ev) => { const on = ev.currentTarget.checked; edit((x) => { if (on) x.required = true; else delete x.required; }); }} />{t("It needs an answer")}</label>
          {#if q.type === "password"}<p class="quiet">{t("Passwords are never kept: the task asks each time.")}</p>
          {:else}{#key q.key}<Input input={asInput} id="preset" bind:value={() => toField(asInput, q.default), (v) => { const to = toValue(asInput, v); edit((x) => { if (to === undefined) delete x.default; else x.default = to; }, "preset " + q.key); }} />{/key}{/if}
        {:else}
          <TaskPart {e} part={at.part} />
        {/if}
        {#if !step}{@render apart()}{/if}
      {/if}
    </fieldset>
  </Pane>
{/if}

<style>
  .body{display:flex;flex-direction:column;gap:18px;min-width:0;margin:0;padding:0;border:0}
  .where{margin-top:-14px;color:var(--t3)}
  dl{display:grid;grid-template-columns:96px minmax(0,1fr);gap:9px 12px;margin:0;padding-top:16px;border-top:1px solid var(--ln)}
  dt{color:var(--t3);overflow-wrap:anywhere}
  dd{margin:0;overflow-wrap:anywhere}
  .hole{display:inline;margin:0;padding:1px 1px 0;border:0;border-bottom:1px solid var(--ln2);background:none;color:inherit;font:inherit;font-weight:500;text-align:left;cursor:pointer}
  .hole:hover,.hole.on{border-color:var(--ac);background:var(--sel)}
  .hole.wrong{border-color:var(--wa)}
  .field{display:flex;flex-direction:column;gap:5px}
  .field > span{font-weight:500}
  .check{display:flex;align-items:center;gap:8px;cursor:pointer}
  .news{display:flex;flex-direction:column;gap:12px;margin:0;padding:0;list-style:none}
  .news li{display:flex;flex-direction:column;gap:3px;padding-bottom:12px;border-bottom:1px solid var(--ln);overflow-wrap:anywhere}
  .news strong{font-weight:500}
  .was{color:var(--t3);text-decoration:line-through}
  .say{padding-top:16px;border-top:1px solid var(--ln)}
  @media (pointer:coarse){dl{row-gap:0}.hole{padding-block:12px}dt,dd{padding-block:12px}}
</style>
