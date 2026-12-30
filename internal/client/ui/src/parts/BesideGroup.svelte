<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { get } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import type { Beside, BesideGroup, BesideRow } from "../lib/types";
  import { groupTitle, groupWords } from "../places/beside";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  /** Differences that look alike, as one line of the table of differences, with all of them a press away. */
  let { of, group, busy = false, onchoose }: {
    of: Pick<Beside, "id" | "kind">;
    group: BesideGroup;
    busy?: boolean;
    onchoose: (choice: string) => void;
  } = $props();

  let more = $state.raw<BesideRow[]>([]);
  let error = $state("");
  let asking = $state(false);
  let open = $state(false);
  const rows = $derived([...group.first, ...more]);
  const left = $derived(group.count - rows.length);
  const change = $derived(of.kind === "change");
  const title = $derived(groupTitle(group));
  const example = $derived(group.first[0]);
  /** A row that only one of the two files has is named, without values. */
  const named = $derived(!change && group.state !== "different" && group.state !== "unseen" && rows.every((r) => !r.script && !r.task));
  const pick = (v: "fine" | "fix") => onchoose(v === group.choice ? "" : v);

  async function next() {
    asking = true;
    error = "";
    try {
      const got = await get<{ rows: BesideRow[] }>(`/api/beside/${encodeURIComponent(of.id)}/rows?group=${group.n}&from=${rows.length}`);
      more = [...more, ...got.rows];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      asking = false;
    }
  }
</script>

{#snippet value(v: string | undefined)}{#if v}<span class="value mono">{v}</span>{:else}<span class="quiet">{t("nothing")}</span>{/if}{/snippet}

<tbody class={{ fine: group.choice === "fine" }}>
  <tr class="main">
    <td data-label={t("What differs")}>
      <strong>{title || groupWords(group, of.kind)}</strong>
      <span class="sub">{title ? groupWords(group, of.kind) + " · " : ""}{group.count}</span>
      {#if group.say}<span class="quiet">{group.say}</span>{/if}
      <button class="all" aria-expanded={open} onclick={() => (open = !open)}>{open ? t("Hide the list") : t("Show which ones")}</button>
    </td>
    <td data-label={t("The script")}>{#if group.state === "unseen"}<span class="quiet">{t("incentru can't see it")}</span>{:else if named}<span class="value">{example?.key}</span>{:else}{@render value(example?.script)}{/if}</td>
    <td data-label={t("The task")}>{#if named}<span class="quiet">{t("nothing")}</span>{:else}{@render value(group.state === "unseen" ? example?.task || example?.what : example?.task)}{/if}</td>
    <td class="pick">
      {#if group.state !== "unseen"}
        <span class="buttons" role="group" aria-label={t("What to do about these differences")}>
          <button class={{ on: group.choice === "fix" }} aria-pressed={group.choice === "fix"} disabled={busy} onclick={() => pick("fix")}>{t("Like the script")}</button>
          <button class={{ on: group.choice === "fine" }} aria-pressed={group.choice === "fine"} disabled={busy} onclick={() => pick("fine")}>{t("That's fine")}</button>
        </span>
      {/if}
    </td>
  </tr>
  {#if open}
    <tr class="open"><td colspan="4" class="rows">
      <table class="t small stack">
        <thead><tr>
          <th scope="col">{t("Name")}</th>
          {#if group.state === "unseen"}<th scope="col">{t("What the task would do")}</th>
          {:else if !named}
            {#if change}<th scope="col">{t("Before")}</th>{/if}
            <th scope="col">{t("Script")}</th><th scope="col">{t("Task")}</th>
          {/if}
        </tr></thead>
        <tbody>
          {#each rows as r, i (i)}
            <tr>
              <td data-label={t("Name")}>{r.key}</td>
              {#if group.state === "unseen"}<td data-label={t("What the task would do")}>{@render value(r.task || r.what)}</td>
              {:else if !named}
                {#if change}<td data-label={t("Before")}>{@render value(r.start)}</td>{/if}
                <td data-label={t("Script")}>{@render value(r.script)}</td>
                <td data-label={t("Task")}>{@render value(r.task)}</td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
      {#if error}<ErrorBox text={error} />{/if}
      {#if left > 0}<Button kind="quiet" disabled={asking} onclick={next}>{tn(left, "Show {n} more", "Show {n} more")}</Button>{/if}
    </td></tr>
  {/if}
</tbody>

<style>
  .main td:first-child{display:flex;flex-direction:column;align-items:flex-start;gap:1px;border-bottom:1px solid var(--ln);height:auto;padding-block:11px}
  strong{font-weight:500}
  .value{overflow-wrap:anywhere;white-space:pre-wrap}
  .all{padding:0;border:0;background:none;color:var(--t2);font:inherit;font-size:var(--f-2);cursor:pointer}
  .all:hover{color:var(--t1);text-decoration:underline}
  .pick{text-align:right}
  .pick .buttons{justify-content:flex-end}
  .pick button{height:var(--ctl-s);padding:0 9px;border:0;border-radius:var(--r-s);background:var(--btn);color:inherit;font:inherit;font-weight:500;cursor:pointer;white-space:nowrap}
  .pick button:hover{background:var(--btnh)}
  .pick button.on{background:var(--sel);color:var(--acl)}
  .rows{padding:4px 0 10px}
  .fine .value{color:var(--t2)}
  @media (pointer:coarse){.all{min-height:44px}}
  @media (max-width:640px){
    tbody,.open,.open > .rows{display:block;height:auto}
    .main,.main td:first-child{display:flex;flex-direction:column}
    .main td{display:block;border:0;height:auto;padding:3px 0}
    .main td[data-label]:not(:first-child)::before{content:attr(data-label) ": ";color:var(--t3)}
    .pick{text-align:left}
    .pick .buttons{justify-content:flex-start}
  }
</style>
