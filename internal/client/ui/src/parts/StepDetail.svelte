<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { items, newQuestion, sources, suiting, takesAll, takesDate, type Model } from "../lib/owntask";
  import type { TaskInput } from "../lib/types";
  import { placed } from "../lib/within";
  import Input from "./Input.svelte";

  /**
   * One detail of a step of a task a person makes, and where it comes from each time: always the
   * same, asked for, from what an earlier step gives, from each thing the step goes through, or a
   * date counted from the day the task runs.
   */
  let { model = $bindable(), n, input }: { model: Model; n: number; input: TaskInput } = $props();

  const step = $derived(model.steps[n]);
  const detail = $derived(step.details[input.key]);
  const id = $derived(`${step.key}-${input.key}`);
  const from = $derived(sources(model, n, input));
  const each = $derived(items(model, n, input));
  const asked = $derived(suiting(model, n, input));
  const question = $derived.by(() => {
    const d = detail;
    return d?.kind === "ask" ? model.questions.find((q) => q.key === d.question) : undefined;
  });
  const system = $derived(input.pick !== "person" && step.form?.steps_by_system.length === 1 ? step.form.steps_by_system[0].system : undefined);
  const chosen = $derived(detail?.kind === "from" && detail.step ? `${detail.step} ${detail.value}` : "");
  const source = $derived(from.find((s) => `${s.step} ${s.output.path}` === chosen));

  // Only what is always the same: an answer or an earlier step is checked when the task runs.
  const always = (key = "") => {
    const d = step.details[key];
    return d?.kind === "always" ? d.value : undefined;
  };
  const places = placed(() => step.form?.id || "", () => step.form?.inputs || [], {
    get: always,
    set: (key, v) => {
      const kind = step.details[key]?.kind;
      if (kind === "always" || (!kind && v !== undefined)) step.details[key] = { kind: "always", value: v };
    },
  });

  function choose(kind: string) {
    if (kind === "always") step.details[input.key] = { kind, value: undefined };
    else if (kind === "ask") step.details[input.key] = { kind, question: asked[0]?.key || newQuestion(model, input) };
    else if (kind === "from") step.details[input.key] = { kind, step: "", value: "", all: false };
    else if (kind === "item") step.details[input.key] = { kind, field: "" };
    else if (kind === "date") step.details[input.key] = { kind, days: 0 };
    else delete step.details[input.key];
  }
  function take(v: string) {
    const [key, path] = v.split(" ");
    const s = from.find((x) => x.step === key && x.output.path === path);
    step.details[input.key] = { kind: "from", step: s ? key : "", value: s ? path : "", all: !!s?.output.many && takesAll(input) };
  }
</script>

<div class="detail" role="group" aria-labelledby={id + "-label"}>
  <span class="label" id={id + "-label"}>{input.label}{#if !input.required}<span class="tag">{" · "}{t("optional")}</span>{/if}</span>
  <select class="in kind" aria-label={t("Where {detail} comes from", { detail: input.label })} value={detail?.kind || ""} onchange={(e) => choose(e.currentTarget.value)}>
    {#if !input.required || !detail}<option value="">{input.required ? t("Choose…") : t("Leave it empty")}</option>{/if}
    {#if input.type !== "password"}<option value="always">{t("Always this")}</option>{/if}
    <option value="ask">{t("Ask me")}</option>
    {#if from.length || detail?.kind === "from"}<option value="from">{t("From an earlier step")}</option>{/if}
    {#if each.length || detail?.kind === "item"}<option value="item">{t("From each one")}</option>{/if}
    {#if takesDate(input) || detail?.kind === "date"}<option value="date">{t("A date, counted from the day it runs")}</option>{/if}
  </select>
  {#if detail?.kind === "always"}
    <div class="value"><Input {input} {system} {id} task={step.form?.id} place={always(input.within)} onchange={() => places.changed(input.key)} bind:value={detail.value} /></div>
  {:else if detail?.kind === "ask"}
    {#if asked.length}
      <select class="in" aria-label={t("Which question")} value={detail.question}
        onchange={(e) => (step.details[input.key] = { kind: "ask", question: e.currentTarget.value || newQuestion(model, input) })}>
        {#each asked as q (q.key)}<option value={q.key}>{t("The same answer as “{question}”", { question: q.label })}</option>{/each}
        {#if question && !asked.includes(question)}<option value={question.key}>{t("A question of its own")}</option>
        {:else}<option value="">{t("A question of its own")}</option>{/if}
      </select>
    {/if}
    {#if question}
      <label class="ask" for={id}>{t("The question")}</label>
      <input class="in" {id} maxlength="80" autocomplete="off" bind:value={question.label} />
      {#if input.type === "password"}<span class="quiet">{t("Passwords are never kept: the task asks each time.")}</span>
      {:else if question.preset !== undefined && (typeof question.preset !== "object" || (input.type === "list" && Array.isArray(question.preset)))}
        <Input input={{ ...input, key: question.key, label: t("Filled in beforehand"), required: false, help: "" }} id={id + "-preset"} bind:value={question.preset} />
      {/if}
    {/if}
  {:else if detail?.kind === "item"}
    <select class="in" aria-label={t("Which value")} value={detail.field} onchange={(e) => (step.details[input.key] = { kind: "item", field: e.currentTarget.value })}>
      {#if !each.some((f) => detail.kind === "item" && f.field === detail.field)}<option value={detail.field}>{detail.field || t("Choose…")}</option>{/if}
      {#each each as f (f.field)}<option value={f.field}>{f.label}</option>{/each}
    </select>
  {:else if detail?.kind === "date"}
    <label class="days"><input class="in" {id} type="number" min="0" max="3660" bind:value={detail.days} />{t("days before the day it runs")}</label>
  {:else if detail?.kind === "from"}
    <select class="in" aria-label={t("Which value")} value={source ? chosen : ""} onchange={(e) => take(e.currentTarget.value)}>
      {#if !source}<option value="">{t("Choose…")}</option>{/if}
      {#each from as s (s.step + " " + s.output.path)}<option value={`${s.step} ${s.output.path}`}>{t("{value}, from step {n}: {step}", { value: s.output.label, n: s.n, step: s.title })}</option>{/each}
    </select>
    {#if source?.output.many && takesAll(input)}
      <select class="in" aria-label={t("How many")} value={detail.all ? "all" : "first"} onchange={(e) => detail.kind === "from" && (detail.all = e.currentTarget.value === "all")}>
        <option value="all">{t("All of them")}</option>
        <option value="first">{t("Only the first one")}</option>
      </select>
    {:else if source?.output.many}
      <span class="quiet">{t("There can be several: the first one is used.")}</span>
    {/if}
  {/if}
</div>

<style>
  .detail{display:flex;flex-direction:column;gap:8px;align-items:flex-start;max-width:640px}
  .label{font-size:16px;font-weight:500}
  .tag{color:var(--text-2);font-weight:400}
  .kind{max-width:320px}
  .days{display:flex;align-items:center;gap:12px}
  .days .in{width:110px}
  .ask{color:var(--text-2);font-size:14px}
  /* The detail's name stands above already. */
  .value{width:100%}
  .value :global(.field > label){position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
</style>
