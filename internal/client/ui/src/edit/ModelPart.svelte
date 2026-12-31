<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { post } from "../lib/api";
  import { addField, answerKind, answerWith, ASK, pathOf, slotFor, tidy, valueAt, type AnswerKind, type Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { valueName } from "../lib/editwords";
  import { toField, toValue } from "../lib/fields";
  import { N_, t, tn } from "../lib/i18n";
  import { modelsOf } from "../lib/models";
  import { answers, ask as load } from "../lib/store.svelte";
  import type { OwnTaskAnswers, OwnTaskAsk, OwnTaskChoice, OwnTaskFileStep, OwnTaskValue, TaskInput } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import Input from "../parts/Input.svelte";
  import Shown from "../parts/Shown.svelte";
  import Wait from "../parts/Wait.svelte";
  import Formula from "./Formula.svelte";
  import Sources from "./Sources.svelte";

  /** A question to a model: which one, what it looks at, how it answers, and its answer for a few real things. */
  let { e, step, ask, all }: { e: Editing; step: OwnTaskFileStep; ask: OwnTaskAsk; all: Source[] } = $props();

  const id = $props.id();
  const MADE = "?made";
  const KINDS: [AnswerKind, string][] = [["choose", N_("One of these")], ["fields", N_("Some details")], ["write", N_("A text")]];
  const FIELDS: [NonNullable<OwnTaskAsk["fields"]>[number]["kind"], string][] = [["text", N_("Text")], ["number", N_("Number")], ["date", N_("Date")], ["yes_no", N_("Yes or no")], ["choice", N_("One of these")]];

  const edit = (f: (m: OwnTaskAsk) => void, what?: string) => e.change((task) => {
    const m = e.stepOf(step.key, task)?.ask_model;
    if (m) f(m);
  }, what && `${what} ${step.key}`);
  const kind = $derived(answerKind(ask));
  const place = $derived(e.draft?.steps[step.key]);

  const name = $derived(e.task.systems?.[step.system || ""]?.name || place?.system || "");
  const models = $derived(modelsOf(answers().actions));
  onMount(() => void load("actions", "/api/actions").catch(() => {}));
  const use = (system: string) => e.change((task) => {
    e.stepOf(step.key, task)!.system = slotFor(task, system, models.find((m) => m.system === system)?.connector);
  });

  const isMade = (v: OwnTaskValue) => v.text !== undefined || v.formula !== undefined;
  /** valueFrom is what the person chose to show the model. */
  function valueFrom(path: string): OwnTaskValue {
    if (path === MADE) return { formula: "" };
    const v = valueAt(path) as OwnTaskValue;
    if (v.from) v.from.take = "first";
    return v;
  }
  const show = (path: string) => edit((m) => m.look_at.push({ name: path === MADE ? "" : valueName(e, step.key, path), value: valueFrom(path) }));
  function swap(n: number, path: string) {
    edit((m) => {
      const l = m.look_at[n];
      // A name nobody changed goes with its value.
      if (path !== MADE && (!l.name || (!isMade(l.value) && l.name === valueName(e, step.key, pathOf(l.value))))) l.name = valueName(e, step.key, path);
      l.value = valueFrom(path);
    });
  }

  // What the answers depend on: while it is another, those shown are not of this question.
  const inputs = $derived((e.task.inputs || []).filter((q) => q.type !== "password"));
  const tables = $derived((e.task.tables || []).filter((x) => !x.from));
  let tries = $state<Record<string, unknown>>({});
  let rows = $state<Record<string, string>>({});
  const about = $derived(JSON.stringify([tidy(e.task), tries, rows]));
  let request = $state.raw<{ about: string; result?: OwnTaskAnswers; error?: string }>();
  const now = $derived(request?.about === about ? request : undefined);
  const asking = $derived(!!now && !now.result && !now.error);
  const asInput = (q: (typeof inputs)[number]): TaskInput => ({ key: q.key, label: q.label, type: q.type || "text", required: false, ...(q.default !== undefined ? { default: q.default } : {}) });

  /** see asks the model. It is asked only when the person presses the button, never while they write. */
  async function see() {
    const mine = (request = { about });
    const got = (more: { result?: OwnTaskAnswers; error?: string }) => request === mine && (request = { ...mine, ...more });
    const given = Object.fromEntries(inputs.map((q) => [q.key, toValue(asInput(q), tries[q.key])]).filter(([, v]) => v !== undefined));
    try {
      got({ result: await post<OwnTaskAnswers>("/api/own-tasks/answers", { task: tidy(e.task), step: step.key, inputs: given, tables: Object.fromEntries(tables.map((x) => [x.key, rows[x.key] || ""])) }) });
    } catch (error) {
      got({ error: (error as Error).message });
    }
  }
</script>

{#snippet choices(list: OwnTaskChoice[], of: (m: OwnTaskAsk) => OwnTaskChoice[], what: string)}
  <ul>
    {#each list as c, n (n)}
      <li class="choice">
        <input class="in" maxlength="80" autocomplete="off" aria-label={t("Answer {n}", { n: n + 1 })} placeholder={t("Answer {n}", { n: n + 1 })} value={c.value} oninput={(ev) => { const v = ev.currentTarget.value; edit((m) => (of(m)[n].value = v), `${what} ${n}`); }} />
        <input class="in" maxlength="200" autocomplete="off" aria-label={t("What answer {n} means", { n: n + 1 })} placeholder={t("What it means")} value={c.means || ""} oninput={(ev) => { const v = ev.currentTarget.value; edit((m) => { if (v) of(m)[n].means = v; else delete of(m)[n].means; }, `${what} means ${n}`); }} />
        <Button kind="quiet" size="small" label={t("Remove answer {n}", { n: n + 1 })} disabled={list.length < 3} onclick={() => edit((m) => of(m).splice(n, 1))}>{t("Remove")}</Button>
      </li>
    {/each}
  </ul>
  {#if list.length < ASK.choices}<div><Button size="small" onclick={() => edit((m) => of(m).push({ value: "" }))}>{t("Add an answer")}</Button></div>{/if}
{/snippet}

<label class="field"><span>{t("Which model")}</span>
  <select class="in" value={name} onchange={(ev) => use(ev.currentTarget.value)}>
    {#if !models.some((m) => m.system === name)}<option value={name}>{name || t("Choose…")}</option>{/if}
    {#each models as m (m.id)}<option value={m.system}>{m.system}</option>{/each}
  </select>
</label>
{#if place?.model}<p class="quiet">{place.model}</p>{/if}

<label class="field"><span>{t("The question")}</span>
  <textarea class="in" rows="2" maxlength="2000" data-focus="ask_model" placeholder={t("What is this about?")} value={ask.question} oninput={(ev) => { const v = ev.currentTarget.value; edit((m) => (m.question = v), "question"); }}></textarea>
</label>

<div class="field"><span>{t("What it looks at")}</span>
  {#each ask.look_at as l, n (n)}
    <div class="look" role="group" aria-label={t("Value {n}", { n: n + 1 })}>
      <Sources {e} {all} label={t("Which value")} value={isMade(l.value) ? MADE : pathOf(l.value)} extra={[{ value: MADE, label: t("Put together from pieces") }]} onpick={(path) => swap(n, path)} />
      {#if isMade(l.value)}<Formula {e} step={step.key} value={l.value} {all} label={l.name || t("Value {n}", { n: n + 1 })} several={false} set={(v, what) => edit((m) => (m.look_at[n].value = v), what)} />{/if}
      <div class="named">
        <label>{t("Called")}<input class="in" maxlength="80" autocomplete="off" value={l.name} oninput={(ev) => { const v = ev.currentTarget.value; edit((m) => (m.look_at[n].name = v), "look " + n); }} /></label>
        <Button kind="quiet" size="small" label={t("Remove value {n}", { n: n + 1 })} onclick={() => edit((m) => m.look_at.splice(n, 1))}>{t("Remove")}</Button>
      </div>
    </div>
  {/each}
  {#if ask.look_at.length < ASK.values}{#key ask.look_at.length}<Sources {e} {all} label={t("Add a value")} empty={t("Add a value…")} value="" extra={[{ value: MADE, label: t("Put together from pieces") }]} onpick={show} />{/key}{/if}
  <p class="quiet">{t("It sees these and nothing else. Text in them can’t make it do anything, but can sway its answer.")}</p>
</div>

<label class="field"><span>{t("It answers with")}</span>
  <select class="in" value={kind} onchange={(ev) => { const to = ev.currentTarget.value as AnswerKind; edit((m) => answerWith(m, to)); }}>
    {#each KINDS as [k, words] (k)}<option value={k}>{t(words)}</option>{/each}
  </select>
</label>
{#if kind === "choose"}
  {@render choices(ask.choose || [], (m) => (m.choose ??= []), "choose")}
{:else if kind === "write"}
  <label class="most"><input class="in" type="number" min="1" max={ASK.longest} value={ask.write?.most ?? ASK.words} oninput={(ev) => { const v = Math.floor(Number(ev.currentTarget.value)); edit((m) => (m.write = v > 0 && v !== ASK.words ? { most: v } : {}), "most"); }} />{t("characters at most")}</label>
{:else}
  {#each ask.fields || [] as f, n (f.key)}
    <div class="look" role="group" aria-label={t("Detail {n}", { n: n + 1 })}>
      <div class="pair">
        <input class="in" maxlength="80" autocomplete="off" aria-label={t("What to find")} placeholder={t("What to find")} value={f.label} oninput={(ev) => { const v = ev.currentTarget.value; edit((m) => (m.fields![n].label = v), "field " + n); }} />
        <select class="in" aria-label={t("Kind of detail")} value={f.kind} onchange={(ev) => { const to = ev.currentTarget.value as typeof f.kind; edit((m) => { const x = m.fields![n]; x.kind = to; if (to === "choice") x.choose = [{ value: "" }, { value: "" }]; else delete x.choose; }); }}>
          {#each FIELDS as [k, words] (k)}<option value={k}>{t(words)}</option>{/each}
        </select>
      </div>
      {#if f.kind === "choice"}{@render choices(f.choose || [], (m) => (m.fields![n].choose ??= []), "field choice " + n)}{/if}
      <div><Button kind="quiet" size="small" label={t("Remove detail {n}", { n: n + 1 })} disabled={(ask.fields?.length || 0) < 2} onclick={() => edit((m) => m.fields!.splice(n, 1))}>{t("Remove")}</Button></div>
    </div>
  {/each}
  {#if (ask.fields?.length || 0) < ASK.fields}<div><Button size="small" onclick={() => edit(addField)}>{t("Add a detail")}</Button></div>{/if}
{/if}
<p class="quiet">{t("When it isn’t sure, or its answer doesn’t fit twice, the task leaves that one alone and says so.")}</p>

<div class="try">
  {#each inputs as q (q.key)}<Input input={asInput(q)} id={`${id}-${q.key}`} bind:value={() => tries[q.key] ?? toField(asInput(q), q.default), (v) => (tries[q.key] = v)} />{/each}
  {#each tables as x (x.key)}
    <label class="field"><span>{x.label}</span><textarea class="in" rows="3" spellcheck="false" autocomplete="off" placeholder={x.columns.map((c) => c.label).join(",")} bind:value={rows[x.key]}></textarea></label>
  {/each}
  <div><Button disabled={asking} onclick={see}>{t("See its answer")}</Button></div>
  {#if asking}<Wait what={t("The model is answering")} />
  {:else if now?.error}<p class="problem" role="status"><Dot state="warn" />{now.error}</p>
  {:else if now?.result}
    {@const got = now.result}
    <div class="answers" role="status">
      {#each got.rows as r, n (n)}
        <div>
          {#if r.name}<strong>{r.name}</strong>{/if}
          {#if r.not_sure}<p><Dot state="warn" />{t("Not sure")}{": "}{r.not_sure}</p>
          {:else if r.why}<p class="quiet">{r.why}</p>
          {:else if r.shown}<Shown shown={r.shown} named={false} />{/if}
        </div>
      {/each}
      {#if got.note}<p class="quiet">{got.note}</p>{/if}
      {#if got.of > got.rows.length && got.rows.length}<p class="quiet">{tn(got.of, "From {n} in the list", "From {n} in the list")}</p>{/if}
      {#if got.questions}<p class="quiet">{got.questions}{" "}{t("Nothing was changed.")}</p>{/if}
    </div>
  {/if}
</div>

<label class="most">{t("At most")}<input class="in" type="number" min="1" max={ASK.most} value={e.task.most_questions ?? ASK.questions} oninput={(ev) => { const v = Math.floor(Number(ev.currentTarget.value)); e.change((task) => { if (v > 0 && v !== ASK.questions) task.most_questions = v; else delete task.most_questions; }, "most questions"); }} />{t("questions in one check of the task")}</label>

<style>
  .field,.look,.try,.answers{display:flex;flex-direction:column;gap:7px;min-width:0}
  .field > span{font-weight:500}
  .look{padding-bottom:12px;border-bottom:1px solid var(--ln)}
  .named,.most{display:flex;align-items:center;gap:8px}
  .named label{display:flex;align-items:center;gap:8px;flex:1;min-width:0}
  .named .in{flex:1;min-width:0}
  .most .in{width:90px}
  ul{display:flex;flex-direction:column;gap:7px;margin:0;padding:0;list-style:none}
  .choice,.pair{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr) auto;gap:7px;align-items:center}
  .pair{grid-template-columns:minmax(0,1fr) minmax(0,1fr)}
  .try{padding-top:16px;border-top:1px solid var(--ln);gap:12px}
  .answers{gap:14px}
  .answers strong{font-weight:500;overflow-wrap:anywhere}
  textarea{resize:vertical;field-sizing:content}
</style>
