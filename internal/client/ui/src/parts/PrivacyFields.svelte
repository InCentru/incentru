<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { tick } from "svelte";
  import { t, tn } from "../lib/i18n";
  import {
    RULES, RULE_BY, allClasses, choiceFor, choose, classRuleOn, className, loose, p, setRule, sourceName, waits,
    type FieldRow,
  } from "../places/privacy.svelte";

  let { open = $bindable(false), focus = "" }: { open?: boolean; focus?: string } = $props();

  const classNames = $derived(p.m?.class_names?.length ? p.m.class_names : allClasses());
  const textFields = $derived(new Set(p.m?.text || []));
  let filter = $state<"review" | "all" | null>(null);
  let showOther = $state(false);
  let search = $state("");
  let kind = $state("");

  // A system's own fields, plus a choice of the owner not yet in the list until the preview catches up.
  const mine = $derived.by(() => {
    const rows = p.fields.filter((r) => r.connection === p.sel);
    for (const c of p.classes) {
      if (c.connection === p.sel && !rows.some((r) => r.field === c.field)) rows.push({ connection: p.sel, field: c.field, class: c.class, source: "you" });
    }
    return rows;
  });
  const reviewN = $derived(mine.filter(waits).length);
  const shownFilter = $derived(filter ?? (reviewN ? "review" : "all"));
  const own = (r: FieldRow) => choiceFor(r.field, p.sel) || p.exceptions.some((e) => e.field === r.field && e.connection === p.sel);
  const fixed = (r: FieldRow) => (r.source === "built-in" || r.source === "schema" || !r.source) && !own(r) && !waits(r);
  const q = $derived(search.trim().toLowerCase());
  const matching = $derived(mine.filter((r) => (!q || r.field.includes(q)) && (!kind || r.class === kind)));
  const byFilter = $derived(shownFilter === "review" ? matching.filter(waits) : matching);
  const folded = $derived(shownFilter === "all" && !q ? byFilter.filter(fixed).length : 0);
  const shown = $derived(folded && !showOther ? byFilter.filter((r) => !fixed(r)) : byFilter);

  $effect(() => {
    p.sel;
    filter = focus ? "all" : null;
    search = focus;
    kind = "";
    if (focus) {
      open = true;
      tick().then(() => document.getElementById("privacy-field-" + focus)?.focus());
    }
  });

  const isText = (r: FieldRow) => r.class === "text" || textFields.has(r.field);
  const ruleOptions = (r: FieldRow) => {
    const rule = r.rule || "standin";
    const text = isText(r);
    return RULES.filter(([x]) => x === rule || ((text ? x !== "hints" : x !== "summary" && x !== "record") && (x !== "hints" || r.class === "personal" || r.class === "identifier")));
  };
  const sample = (r: FieldRow, rule: string) => {
    const word = isText(r) ? "text" : r.kind || "value";
    switch (rule) {
      case "never": return t("left out");
      case "standin": return "[" + word + " 1]";
      case "hints": return isText(r) ? "[text 1]" : "[" + word + " 1] · " + (r.kind === "email" ? t("mail provider type, login shape, possible signs of spam") : t("shape, length, possible signs of spam"));
      case "summary": return p.lm.set ? t("a summary written on this computer") : t("the placeholder: no local model");
      case "record": return t("the text, people as placeholders");
      default: return t("the value as it is");
    }
  };
  const heldBy = (r: FieldRow) => (r.source ? (r.why ? t("{source}: {why}", { source: sourceName(r.source), why: r.why }) : sourceName(r.source)) : t("Nothing: a field nobody describes counts as about a person"));
  const signal = (e: { source: string; class: string; why?: string }) =>
    e.why ? t("{source}: {kind}, {why}", { source: sourceName(e.source), kind: className(e.class), why: e.why }) : t("{source}: {kind}", { source: sourceName(e.source), kind: className(e.class) });
  const quickLabel = (r: FieldRow) =>
    r.suggest ? (p.level === "masked" && r.suggest === "organisational" ? t("Send as written") : t("Mark as “{kind}”", { kind: className(r.suggest) })) : t("Keep hidden");
</script>

<details class="fold" bind:open>
  <summary>{t("Field by field")}</summary>
  <div class="inner">
    <p class="quiet">{t("What the AI gets of each field of this system. A field’s own choice comes before the choice for its kind of field. Of every source of what a field holds, the strictest wins.")}</p>
    <div class="tools">
      <span class="seg" role="group" aria-label={t("Which fields")}>
        <button type="button" aria-pressed={shownFilter === "review"} onclick={() => (filter = "review")}>{t("Needs review ({n})", { n: reviewN })}</button>
        <button type="button" aria-pressed={shownFilter === "all"} onclick={() => (filter = "all")}>{t("All fields")}</button>
      </span>
      <select class="in" aria-label={t("What it holds")} bind:value={kind}>
        <option value="">{t("Any kind")}</option>
        {#each classNames as c}<option value={c}>{className(c)}</option>{/each}
      </select>
      <input class="in" type="search" placeholder={t("find a field")} aria-label={t("Find a field")} autocomplete="off" spellcheck="false" bind:value={search} />
    </div>
    <ul class="fields">
      {#each shown as r (r.field)}
        {@const choice = choiceFor(r.field, p.sel)}
        {@const rule = r.rule || "standin"}
        {@const allowed = r.rules || [rule]}
        {@const locked = RULE_BY[r.rule_by || ""] && t(RULE_BY[r.rule_by || ""])}
        <li>
          <div class="name">
            <span class="mono" title={[r.type, r.description].filter(Boolean).join(": ")}>{r.field}</span>
            {#if r.new && !choice}<span class="tag">{t("new")}</span>{/if}
          </div>
          <label class="cell">
            <span class="head">{t("Holds")}</span>
            {#if r.class === "credential"}
              <span>{className("credential")}</span>
            {:else}
              <select class="in" aria-label={t("What {field} holds on {system}", { field: r.field, system: p.sel })} value={choice ? choice.class : ""} onchange={(e) => choose(r.field, p.sel, e.currentTarget.value)}>
                <option value="">{t("As found")}</option>
                {#each classNames as c}<option value={c}>{className(c)}</option>{/each}
              </select>
            {/if}
          </label>
          <label class="cell">
            <span class="head">{t("The AI gets")}</span>
            {#if r.rule_by === "credential"}
              <span>{t("Never")}</span>
            {:else}
              <select class="in" id={"privacy-field-" + r.field} aria-label={t("What the AI gets of {field} on {system}", { field: r.field, system: p.sel })} value={rule} onchange={(e) => setRule(r.field, p.sel, e.currentTarget.value, classRuleOn(r.class, p.sel))}>
                {#each ruleOptions(r) as [x, label]}<option value={x} disabled={!allowed.includes(x)}>{t(label)}</option>{/each}
              </select>
              {#if locked}<span class="quiet">{locked}</span>{/if}
            {/if}
          </label>
          <div class="cell">
            <span class="head">{t("Example")}</span>
            <span>{sample(r, rule)}{#if isText(r) && loose(rule)} ⚠{/if}</span>
          </div>
          <div class="cell why">
            <span class="head">{t("Why")}</span>
            <span class="quiet">{heldBy(r)}</span>
            {#if r.suggest && waits(r)}
              <span class="quiet">{r.suggest_why ? t("Looks like “{kind}”: {why}.", { kind: className(r.suggest), why: r.suggest_why }) : t("Looks like “{kind}”.", { kind: className(r.suggest) })}</span>
            {/if}
            {#if (r.evidence || []).length > 1}
              <details><summary>{tn(r.evidence!.length, "{n} source", "{n} sources")}</summary><ul>{#each r.evidence! as e}<li>{signal(e)}</li>{/each}</ul></details>
            {/if}
            {#if waits(r)}
              <button type="button" class="quick" onclick={() => choose(r.field, p.sel, r.suggest || "personal")}>{quickLabel(r)}</button>
            {/if}
          </div>
        </li>
      {:else}
        <li class="none quiet">{shownFilter === "review" && !q && !kind ? t("Nothing waits for a review on {system}.", { system: p.sel }) : t("No field matches.")}</li>
      {/each}
    </ul>
    {#if folded}
      <button type="button" class="quick" onclick={() => (showOther = !showOther)}>
        {showOther ? t("Hide the other fields") : tn(folded, "Show the {n} other field", "Show the {n} other fields")}
      </button>
    {/if}
    <p class="quiet">{t("A system’s own description of its fields is read when its connection is tested or first used. The values of each result are read on this computer, and only counts are kept: they can make a field stricter, never looser. A field that first appears a day after a system was first used stays hidden until you choose what it holds.")}</p>
  </div>
</details>

<style>
  .fold > summary{cursor:pointer;min-height:44px;font-size:18px;font-weight:600}
  .inner{display:flex;flex-direction:column;gap:16px;padding-top:12px}
  .quiet{color:var(--text-2);font-size:15px}
  .tools{display:flex;flex-wrap:wrap;gap:12px}
  .seg{display:inline-flex;border:1px solid var(--border-strong);border-radius:12px;overflow:hidden}
  .seg button{min-height:44px;padding:6px 16px;border:0;background:transparent;font-size:15px;cursor:pointer}
  .seg button + button{border-left:1px solid var(--border-strong)}
  .seg button[aria-pressed="true"]{background:var(--primary);color:var(--on-primary);font-weight:600}
  .fields{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:12px}
  .fields > li{display:grid;grid-template-columns:minmax(120px,1fr) repeat(3,minmax(150px,1.2fr)) minmax(180px,1.6fr);gap:10px 16px;padding:14px 16px}
  .fields > li + li{border-top:1px solid var(--border)}
  .none{display:block}
  .name{display:flex;flex-wrap:wrap;align-items:flex-start;gap:8px;overflow-wrap:anywhere}
  .mono{font-family:var(--mono)}
  .tag{padding:2px 8px;border:1px solid var(--border-strong);border-radius:8px;font-size:13px;color:var(--text-2)}
  .cell{display:flex;flex-direction:column;align-items:flex-start;gap:4px;min-width:0;overflow-wrap:anywhere}
  .head{font-size:13px;color:var(--text-2)}
  .quick{align-self:flex-start;min-height:44px;padding:4px 14px;border:1px solid var(--border-strong);border-radius:10px;background:transparent;font-size:15px;cursor:pointer}
  .quick:hover{background:var(--surface-2)}
  @media (max-width:900px){.fields > li{grid-template-columns:1fr 1fr}}
</style>
