<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { ListRow } from "../lib/types";
  import { changeLines, inOrder, rowDot, rowWords } from "../places/lists";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import Why from "./Why.svelte";

  /**
   * The rows of a list: those to look at first, then the others in the spreadsheet's order. With
   * without, a ready row can be left out; with onundo, a row that ran can be undone.
   */
  let { rows, without = $bindable(), onundo, disabled = false }: {
    rows: ListRow[];
    without?: Set<number>;
    onundo?: (row: ListRow) => void;
    disabled?: boolean;
  } = $props();

  const FEW = 100;
  let all = $state(false);
  /** What each row changes is known while the list is open; later only what happened is. */
  const says = $derived(!!without || rows.some((r) => r.changes?.length));
  const sorted = $derived(inOrder(rows));
  const shown = $derived(all ? sorted : sorted.slice(0, FEW));

  function leave(n: number, runs: boolean) {
    const next = new Set(without);
    if (runs) next.delete(n);
    else next.add(n);
    without = next;
  }
</script>

<div class="scroll">
  <table class="t small stack">
    <thead><tr>
      {#if without}<th scope="col"><span class="sr">{t("Do it")}</span></th>{/if}
      <th scope="col">{t("Row")}</th><th scope="col">{t("Name")}</th>{#if says}<th scope="col">{t("What")}</th>{/if}
      {#if !without}<th scope="col">{t("State")}</th>{/if}
      {#if onundo}<th scope="col"><span class="sr">{t("Undo")}</span></th>{/if}
    </tr></thead>
    <tbody>
      {#each shown as r (r.n)}
        <tr class:off={without?.has(r.n)}>
          {#if without}
            <td class="tick">{#if r.state === "ready"}<input type="checkbox" aria-label={t("Do row {n}: {name}", { n: r.n, name: r.name })} checked={!without.has(r.n)} {disabled} onchange={(e) => leave(r.n, e.currentTarget.checked)} />{/if}</td>
          {/if}
          <td data-label={t("Row")}>{r.n}</td>
          <td data-label={t("Name")}>{r.name}</td>
          {#if says}<td class="what" data-label={t("What")}>
            {#if without && r.state !== "ready"}
              <span class="state"><Dot state={rowDot(r.state)} />{r.problem || rowWords(r.state)}</span>
            {:else}
              <ul>
                {#each r.changes || [] as c, i (i)}
                  <li>
                    {#if (r.changes || []).length > 1 || c.values?.length}<span class="quiet">{c.system} · {c.title}</span>{/if}
                    {#each changeLines(c) as l, k (k)}
                      <span>{l.what}{#if l.now || l.after}: {#if l.now}<span class="quiet">{l.now}</span> <span aria-hidden="true">→</span><span class="sr">{t("becomes")}</span>{" "}{/if}{l.after}{/if}</span>
                    {/each}
                  </li>
                {/each}
              </ul>
              {#if without && r.problem}<span class="state"><Dot state="warn" />{r.problem}</span>{/if}
            {/if}
          </td>{/if}
          {#if !without}<td data-label={t("State")}><span class="state"><Dot state={rowDot(r.state)} />{rowWords(r.state)}</span>{#if r.problem}<span class="quiet">{r.problem}</span><Why detail={r.detail} />{/if}</td>{/if}
          {#if onundo}<td class="undo">{#if r.can_undo}<Button kind="quiet" {disabled} label={t("Undo row {n}: {name}", { n: r.n, name: r.name })} onclick={() => onundo(r)}>{t("Undo")}</Button>{/if}</td>{/if}
        </tr>
      {/each}
    </tbody>
  </table>
</div>
{#if sorted.length > shown.length}
  <div class="buttons"><Button onclick={() => (all = true)}>{t("Show all {n} rows", { n: sorted.length })}</Button></div>
{/if}

<style>
  td ul{display:flex;flex-direction:column;gap:3px}
  td li{display:flex;flex-direction:column}
  .quiet{color:var(--t2);font-size:var(--f-2)}
  .tick{width:34px}
  .undo{text-align:right}
  .off td:not(.tick){color:var(--t3)}
  @media (max-width:640px){
    .tick{width:auto}
    .tick:empty,.undo:empty{display:none}
    .undo{text-align:left}
  }
</style>
