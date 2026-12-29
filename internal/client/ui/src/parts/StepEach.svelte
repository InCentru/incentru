<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { N_, t } from "../lib/i18n";
  import { goThrough, listOf, lists, MOST_CONDITIONS, valueOf, type Condition, type Model } from "../lib/owntask";
  import Button from "./Button.svelte";

  /** Makes a step run once for each thing in a list an earlier step found, or for those that meet every condition. */
  let { model = $bindable(), n }: { model: Model; n: number } = $props();

  const CONDITIONS: [string, string][] = [
    ["is", N_("is")],
    ["is_not", N_("is not")],
    ["contains", N_("contains")],
    ["contains_not", N_("does not contain")],
    ["starts_with", N_("starts with")],
    ["ends_with", N_("ends with")],
    ["empty", N_("is empty")],
    ["not_empty", N_("is not empty")],
    ["more_than", N_("is more than")],
    ["less_than", N_("is less than")],
    ["newer_than_days", N_("is in the last … days")],
    ["older_than_days", N_("is longer ago than … days")],
    ["looks", N_("looks like")],
    ["mail_domain", N_("is an address at")],
  ];
  const WORDS: Record<string, [string, string][]> = {
    looks: [["number", N_("a number")], ["random", N_("random letters")], ["word and number", N_("a word and a number")], ["word", N_("a word")], ["promotional word", N_("a promotional word")]],
    mail_domain: [["public", N_("a public mail provider")], ["disposable", N_("a throwaway mail provider")], ["own", N_("a domain of its own")]],
  };

  const step = $derived(model.steps[n]);
  const from = $derived(lists(model, n));
  const list = $derived(listOf(model, n));
  const id = $derived(step.key + "-each");

  function choose(v: string) {
    goThrough(model, n, from.find((l) => `${l.step} ${l.list}` === v));
  }
  function setIs(c: Condition, is: string) {
    if (valueOf(c.is) !== valueOf(is) || WORDS[c.is] !== WORDS[is]) c.values = "";
    c.is = is;
  }
  /** A yes or no is compared with one of the two. */
  const yesNo = (c: Condition) => !!list?.fields.find((f) => f.field === c.field)?.yesNo;
  const answer = (c: Condition) => (/^(yes|true)$/i.test(c.values.trim()) ? "yes" : /^(no|false)$/i.test(c.values.trim()) ? "no" : "");
  function setField(c: Condition, field: string) {
    c.field = field;
    if (yesNo(c) && valueOf(c.is) !== "none") {
      if (c.is !== "is" && c.is !== "is_not") setIs(c, "is");
      if (!answer(c)) c.values = "";
    }
  }
  function tick(c: Condition, word: string, on: boolean) {
    const now = c.values.split("\n").filter((x) => x && x !== word);
    c.values = [...now, ...(on ? [word] : [])].join("\n");
  }
</script>

{#if from.length || step.each}
  <div class="each">
    <label for={id}>{t("Do this for each")}</label>
    <select class="in" {id} value={step.each ? (list ? `${list.step} ${list.list}` : "?") : ""} onchange={(e) => choose(e.currentTarget.value)}>
      <option value="">{t("Do it once")}</option>
      {#if step.each && !list}<option value="?" disabled>{t("Choose…")}</option>{/if}
      {#each from as l (l.step + " " + l.list)}<option value={`${l.step} ${l.list}`}>{l.label ? t("{list}, from step {n}: {step}", { list: l.label, n: l.n, step: l.title }) : t("From step {n}: {step}", { n: l.n, step: l.title })}</option>{/each}
    </select>
    {#if step.each}
      {#each step.each.where as c, i (i)}
        {@const kind = valueOf(c.is)}
        <div class="where" role="group" aria-label={t("Condition {n}", { n: i + 1 })}>
          <select class="in" aria-label={t("What to look at")} value={c.field} onchange={(e) => setField(c, e.currentTarget.value)}>
            {#if !list?.fields.some((f) => f.field === c.field)}<option value={c.field}>{c.field || t("Choose…")}</option>{/if}
            {#each list?.fields || [] as f (f.field)}<option value={f.field}>{f.label}</option>{/each}
          </select>
          <select class="in" aria-label={t("Condition")} value={c.is} onchange={(e) => setIs(c, e.currentTarget.value)}>
            {#each CONDITIONS as [is, words] (is)}<option value={is}>{t(words)}</option>{/each}
          </select>
          {#if WORDS[c.is]}
            <div class="words">
              {#each WORDS[c.is] as [word, words] (word)}
                <label><input type="checkbox" checked={c.values.split("\n").includes(word)} onchange={(e) => tick(c, word, e.currentTarget.checked)} />{t(words)}</label>
              {/each}
            </div>
          {:else if kind === "texts" && yesNo(c)}
            <select class="in" aria-label={t("Compared with")} value={answer(c)} onchange={(e) => (c.values = e.currentTarget.value)}>
              {#if !answer(c)}<option value="" disabled>{t("Choose…")}</option>{/if}
              <option value="yes">{t("Yes")}</option>
              <option value="no">{t("No")}</option>
            </select>
          {:else if kind === "texts"}
            <textarea class="in" rows="1" aria-label={t("Compared with")} placeholder={t("One on each line")} bind:value={c.values}></textarea>
          {:else if kind !== "none"}
            <input class="in" inputmode="decimal" aria-label={kind === "days" ? t("How many days") : t("Compared with")} placeholder={kind === "days" ? t("days") : ""} bind:value={c.values} />
          {/if}
          <Button kind="quiet" label={t("Remove condition {n}", { n: i + 1 })} onclick={() => step.each!.where.splice(i, 1)}>{t("Remove")}</Button>
        </div>
      {/each}
      {#if step.each.where.length > 1}<span class="quiet">{t("Only those that meet every condition.")}</span>{/if}
      {#if list && step.each.where.length < MOST_CONDITIONS}
        <Button onclick={() => step.each!.where.push({ field: "", is: "is", values: "" })}>{step.each.where.length ? t("Add a condition") : t("Only some of them")}</Button>
      {/if}
    {/if}
  </div>
{/if}

<style>
  .each{display:flex;flex-direction:column;gap:6px;align-items:flex-start;max-width:720px}
  .each > label{font-weight:500}
  .each > select{max-width:460px}
  .where{display:grid;grid-template-columns:1fr 1fr 1fr auto;gap:6px 8px;align-items:start;width:100%}
  .where textarea{min-height:var(--ctl);field-sizing:content}
  .words{display:flex;flex-direction:column;gap:6px}
  .words label{display:flex;align-items:center;gap:8px;cursor:pointer}
  @media (max-width:640px){.where{grid-template-columns:1fr}}
</style>
