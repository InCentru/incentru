<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { MOST_DEEP, OUTCOMES, outcomes, runs, type Where } from "../lib/edit";
  import { PANE, type Editing } from "../lib/editing.svelte";
  import { eachSentence, ifWords, listName, sentence, told, type Word } from "../lib/editwords";
  import { t, tn } from "../lib/i18n";
  import type { OwnTaskFileStep } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Comparison from "./Comparison.svelte";
  import Plus from "./Plus.svelte";
  import Row from "./Row.svelte";
  import Steps from "./Steps.svelte";

  /** Steps in order, each with the steps it runs for each thing of a list. */
  let { e, steps, deep = 0 }: { e: Editing; steps: OwnTaskFileStep[]; deep?: number } = $props();

  /** The blocks that stand under their comparison, and not as steps of their own. */
  const under = $derived(new Set(steps.flatMap((s) => outcomes(e.task, s.key).map((x) => x.key))));

  const conditions = (s: OwnTaskFileStep): Word[] => (s.if || []).map((c) => ({ part: "if", words: ifWords(e, s.key, c) }));
  function count(s: OwnTaskFileStep): string {
    if (s.list?.do === "compare") {
      const n = e.countOf({ step: s.key, list: "apart" });
      return n ? tn(n, "{n} set apart", "{n} set apart") : "";
    }
    if (s.list) {
      const n = e.countOf({ step: s.key, list: "items" });
      return n === undefined ? "" : n.toLocaleString();
    }
    if (!runs(s)) return size(s);
    const form = e.forms[e.formOf(s)];
    const lists = e.draft?.steps[s.key]?.gives?.lists || [];
    if (!s.each && lists.length === 1) {
      const n = e.countOf({ step: s.key, list: lists[0].path });
      if (n !== undefined) return n.toLocaleString();
    }
    const names = (form?.inputs || []).filter((i) => s.input?.[i.key]).map((i) => i.label);
    const some = names.slice(0, 2).join(", ");
    return names.length > 2 ? t("{names}, {n} more", { names: some, n: names.length - 2 }) : some;
  }
  function size(s: OwnTaskFileStep): string {
    const n = e.countOf({ step: s.key }) ?? (s.each?.where?.length || s.each?.only ? undefined : e.countOf(s.each));
    return n === undefined ? "" : n.toLocaleString();
  }
  const add = (where: Where) => e.add(where);
  const isAdding = (where: Where) => JSON.stringify(e.adding) === JSON.stringify(where);
</script>

{#snippet then(where: Where, words: string, label: string)}
  {#if !e.readOnly}
    <button type="button" class="add" aria-label={label} aria-expanded={isAdding(where)} aria-controls={PANE} data-add onclick={() => add(where)}><Plus />{words}</button>
  {/if}
{/snippet}

{#each steps as s (s.key)}
  {#if !under.has(s.key)}
    {#if s.each && !runs(s)}
      {@const says = eachSentence(e, s)}
      <div class="group">
        <Row {e} step={s.key} text={says.text} parts={says.parts} before={conditions(s)} count={size(s)} unread={e.unreadAt({ step: s.key }) || e.unreadAt(s.each)} first="each" title={told(e, s)} />
        <div class="br">
          <Steps {e} steps={s.each.steps || []} deep={deep + 1} />
          {@render then({ block: s.key }, t("Then do"), t("Then do, for each of {list}", { list: listName(e, s.each) }))}
        </div>
      </div>
    {:else}
      {#if runs(s) && s.each}
        {@const each = eachSentence(e, s)}
        {@const says = sentence(e, s)}
        <Row {e} step={s.key} text={each.text} parts={each.parts} before={conditions(s)} count={size(s)} unread={e.unreadAt({ step: s.key }) || e.unreadAt(s.each)} first="each" title={told(e, s)} />
        <div class="br">
          <Row {e} step={s.key} text={says.text} parts={says.parts} count={count(s)} first="run" title={told(e, s)} />
          {#if s.action}{@render then({ block: s.key }, t("Then do"), t("Then do, for each of {list}", { list: listName(e, s.each) }))}{/if}
        </div>
      {:else}
        {@const says = sentence(e, s)}
        <Row {e} step={s.key} text={says.text} parts={says.parts} before={conditions(s)} count={count(s)} unread={s.list || e.draft?.steps[s.key]?.gives?.lists.length ? e.unreadAt({ step: s.key }) : ""} first={s.list ? (s.list.do === "compare" ? "list.first" : "list.of") : "run"} title={told(e, s)} />
      {/if}
      {#if s.list?.do === "compare" && deep < MOST_DEEP}
        {@const there = outcomes(e.task, s.key)}
        {#if !deep}<Comparison {e} step={s.key} />{/if}
        {#each OUTCOMES as list (list)}
          {@const block = there.find((x) => x.each?.list === list)}
          {@const n = e.countOf({ step: s.key, list })}
          {@const name = listName(e, { step: s.key, list })}
          <div class="br" role="group" aria-label={name}>
            <div class="branch"><span>{name}</span><span class="n">{n === undefined ? "" : n.toLocaleString()}</span></div>
            {#if block}
              <Steps {e} steps={block.each?.steps || []} deep={deep + 1} />
              {#each e.problemsOf(block.key) as p, i (i)}
                <div class="limit">
                  <p class="problem">{p.says}</p>
                  {#if p.stops?.length && !e.readOnly}
                    <Button size="small" onclick={() => e.choose("", "stop_if")}>{t("Set a limit")}</Button>
                  {/if}
                </div>
              {/each}
            {/if}
            {@render then(block ? { block: block.key } : { outcome: { of: s.key, list } }, t("Then do"), t("Then do, for each of {list}", { list: name }))}
          </div>
        {/each}
      {/if}
    {/if}
  {/if}
{/each}

<style>
  .br{margin-left:19px;border-left:1px solid var(--ln2);padding:2px 0 8px 14px}
  .branch{display:flex;align-items:center;justify-content:space-between;gap:12px;min-height:28px;padding:0 10px 0 8px;color:var(--t2)}
  .n{color:var(--t3);font-size:var(--f-2);font-variant-numeric:tabular-nums}
  .limit{display:flex;flex-direction:column;align-items:flex-start;gap:6px;padding:4px 10px 8px 44px}
  .add{display:flex;align-items:center;gap:8px;min-height:28px;padding:0 8px;border:0;border-radius:6px;background:none;color:var(--t3);font:inherit;cursor:pointer;transition:color .12s,background .12s}
  .add :global(.i){width:13px;height:13px}
  .add:hover,.add[aria-expanded="true"]{color:var(--t1);background:var(--hov)}
  @media (pointer:coarse){.add{min-height:44px}}
</style>
