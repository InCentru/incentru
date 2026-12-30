<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { question, tidy, type Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { valueName } from "../lib/editwords";
  import { parse, parseText, paths, write, writeText, type Node as Pieces } from "../lib/formula";
  import { t, tn } from "../lib/i18n";
  import type { OwnTaskExamples, OwnTaskListAt, OwnTaskValue } from "../lib/types";
  import Dot from "../parts/Dot.svelte";
  import Node from "./Node.svelte";

  /** A value put together from pieces, the text of its formula, and what it comes to for the first things of the list. */
  let { e, step, value, all, label, side, hidden = false, formula = false, several = true, set }: {
    e: Editing;
    /** The step it is worked out in; without it there are no examples. */
    step?: string;
    value: Pick<OwnTaskValue, "text" | "formula">;
    all: Source[];
    label: string;
    /** The list a comparison takes it over. */
    side?: OwnTaskListAt;
    hidden?: boolean;
    /** It is kept as a formula, also when it is only words and values. */
    formula?: boolean;
    /** It may also be a list, or several with a name each. */
    several?: boolean;
    set: (v: { text?: string; formula?: string }, what: string) => void;
  } = $props();

  const id = $props.id();
  const node = $derived<Pieces>((value.text !== undefined ? parseText(value.text) : undefined) || parse(value.formula ?? ""));
  const text = $derived(value.formula ?? write(node));
  /** What the person is writing: it stays as it is written until they leave the box. */
  let writing = $state<string>();

  const gap = (n: Pieces) => n.is === "join" && n.parts.some((p) => p.is === "words" && !p.words);
  function use(n: Pieces, as?: string) {
    const plain = formula || gap(n) ? undefined : writeText(n);
    if (plain) set({ text: plain }, "formula " + label);
    else set({ formula: as ?? (n.is === "join" && !n.parts.length ? "" : write(n)) }, "formula " + label);
  }
  function ask(): string {
    let key = "";
    e.change((task) => (key = question(task, t("New question"))));
    return "ask." + key;
  }

  const asked = $derived([...new Set(paths(value).filter((p) => p.startsWith("ask.")).map((p) => p.split(".")[1]))].map((k) => e.task.inputs?.find((q) => q.key === k)).filter((q) => !!q));
  let tries = $state<Record<string, string>>({});
  let examples = $state.raw<OwnTaskExamples>();
  let problem = $state("");
  let last = 0;
  $effect(() => {
    if (!step || !text || text === "''") {
      examples = undefined;
      return;
    }
    const round = ++last;
    const body = { task: tidy(e.task), step, value: $state.snapshot(value), side, inputs: Object.fromEntries(asked.filter((q) => tries[q.key]).map((q) => [q.key, tries[q.key]])) };
    const timer = setTimeout(async () => {
      try {
        const got = await post<OwnTaskExamples>("/api/own-tasks/examples", body);
        if (round === last) [examples, problem] = [got, ""];
      } catch (err) {
        if (round === last) [examples, problem] = [undefined, (err as Error).message];
      }
    }, 400);
    return () => clearTimeout(timer);
  });
  const reads = $derived((examples?.reads || []).map((p) => valueName(e, step || "", p)).join(", "));
</script>

<Node {e} {node} {all} {ask} {label} {several} set={(n) => use(n)} />
<div class="text">
  <label class="quiet" for={id}>{t("The text of the formula. This is what runs.")}</label>
  <textarea class="in" {id} rows="1" spellcheck="false" autocomplete="off" value={writing ?? text} onfocus={() => (writing = text)} onblur={() => { writing = undefined; e.settle(); }}
    oninput={(ev) => { writing = ev.currentTarget.value; use(parse(writing), writing); }}></textarea>
</div>
{#if hidden}<p class="state"><Dot state="ok" />{t("AI tools see this as hidden: it is made of something they do not get.")}</p>{/if}
{#if step && asked.length}
  <div class="tries">
    {#each asked as q (q.key)}<label>{q.label}<input class="in" autocomplete="off" placeholder={t("Try an answer")} value={tries[q.key] || ""} oninput={(ev) => (tries[q.key] = ev.currentTarget.value)} /></label>{/each}
  </div>
{/if}
{#if problem}<p class="problem"><Dot state="warn" />{problem}</p>{/if}
{#if examples}
  <div class="examples" role="status" aria-label={t("Examples")}>
    {#if examples.note && !examples.rows?.length}<p class="quiet">{examples.note}</p>{/if}
    {#if examples.rows?.length}
      <div class="ex head"><span>{reads || t("Your list")}</span><span></span><span>{label}</span></div>
      {#each examples.rows as r, i (i)}
        <div class="ex"><span>{r.read?.filter(Boolean).join(" · ") || r.name}</span><span class="to" aria-hidden="true">→</span>{#if r.why}<span class="why">{r.why}</span>{:else}<span class="mono">{r.value}</span>{/if}</div>
      {/each}
      {#if examples.of > examples.rows.length}<p class="quiet">{tn(examples.of, "From {n} in the list", "From {n} in the list")}</p>{/if}
    {/if}
  </div>
{/if}

<style>
  .text{display:flex;flex-direction:column;gap:5px}
  .text label{font-size:var(--f-2)}
  textarea{width:100%;padding:8px 10px;border:0;border-radius:6px;background:var(--btn);color:var(--t2);font-family:var(--mono);font-size:var(--f-2);line-height:1.5;resize:vertical;field-sizing:content;min-height:var(--ctl)}
  textarea:focus{color:var(--t1)}
  @media (pointer:coarse){textarea{font-size:var(--f-in)}}
  .tries{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:8px}
  .tries label{display:flex;flex-direction:column;gap:4px;color:var(--t2);font-size:var(--f-2)}
  .ex{display:grid;grid-template-columns:minmax(0,1fr) 16px minmax(0,1fr);gap:0 8px;padding:7px 0;border-top:1px solid var(--ln);overflow-wrap:anywhere}
  .head{padding-top:0;border:0;color:var(--t3);font-size:var(--f-2)}
  .to{color:var(--t3)}
  .mono{font-family:var(--mono);font-size:var(--f-2);line-height:1.6}
  .why{color:var(--wa)}
</style>
