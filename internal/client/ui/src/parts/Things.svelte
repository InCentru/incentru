<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { saveFile } from "../lib/copies";
  import { t, tn, locale } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { CopyFile, Thing, ThingDetail, ThingsSum, ThingsView, TaskPlan, UndoThings } from "../lib/types";
  import { changes } from "../places/changes";
  import { thingDot } from "../places/tasks";
  import Button from "./Button.svelte";
  import ChangeLines from "./ChangeLines.svelte";
  import Chip from "./Chip.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import RunSteps from "./RunSteps.svelte";
  import Why from "./Why.svelte";

  /** The things of a list a task goes through: how many are in each state, then the things, those to look at first. */
  let { sum, label, approval, of, onundo, plan, onplan, busy = false, leaving = $bindable(false) }: {
    sum: ThingsSum;
    label: string;
    /** The change that waits, when the list is read for its approval. */
    approval?: string;
    /** The key of the step with the list, to undo a part of it. */
    of?: string;
    onundo?: (what: UndoThings) => void;
    /** The plan the list is of, while the person can still leave things out of it. */
    plan?: string;
    /** The plan as it is without what was left out. */
    onplan?: (plan: TaskPlan) => void;
    /** The plan is being run or checked again, so nothing can be left out now. */
    busy?: boolean;
    /** Something is being left out or taken back now, so the plan is about to change. */
    leaving?: boolean;
  } = $props();

  const A_LOT = 10;
  let picked = $state("");
  let search = $state("");
  let page = $state(0);
  let view = $state.raw<ThingsView>();
  let open = $state<number>();
  let detail = $state.raw<ThingDetail>();
  let error = $state("");
  let saving = $state(false);
  let asked = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const base = $derived(approval ? `/api/approvals/${encodeURIComponent(approval)}/things/${encodeURIComponent(sum.id)}` : `/api/run-things/${encodeURIComponent(sum.id)}`);
  // While a run goes on, the counts change and the things are read again.
  const counts = $derived(JSON.stringify([sum.counts, sum.left_out]));
  const n = (x: number) => x.toLocaleString(locale());

  async function read() {
    const mine = ++asked;
    const q = new URLSearchParams({ outcome: picked, search: search.trim(), page: String(page) });
    try {
      const got = await get<ThingsView>(`${base}?${q}`);
      if (mine !== asked) return;
      // What is no longer like the filter can leave the last page empty.
      if (!got.things.length && page > 0 && got.found) return from(Math.max(0, Math.ceil(got.found / got.size) - 1));
      view = got;
      error = "";
      if (open) await look(open);
    } catch (e) {
      if (mine === asked) error = (e as Error).message;
    }
  }
  $effect(() => {
    void [base, counts];
    untrack(read);
  });
  onDestroy(() => {
    asked++;
    clearTimeout(timer);
  });

  function pick(state: string) {
    picked = picked === state ? "" : state;
    from(0);
  }
  function from(p: number) {
    page = p;
    open = undefined;
    read();
  }
  function soon() {
    clearTimeout(timer);
    timer = setTimeout(() => from(0), 300);
  }
  async function look(row: number) {
    try {
      const got = await get<ThingDetail>(`${base}/${row}`);
      if (open === row) detail = got;
    } catch (e) {
      error = (e as Error).message;
    }
  }
  function toggle(x: Thing) {
    detail = undefined;
    open = open === x.n ? undefined : x.n;
    if (open) look(x.n);
  }
  async function save(format: "xlsx" | "csv") {
    saving = true;
    try {
      const f = await post<CopyFile>(`/api/run-things/${encodeURIComponent(sum.id)}/result`, { format });
      saveFile(f);
      toast(t("Saved in Downloads: {name}", { name: f.name }));
    } catch (e) {
      error = (e as Error).message;
    } finally {
      saving = false;
    }
  }
  /** leave leaves things out of the plan or takes them back, all of them without numbers. It says whether it did. */
  async function leave(out: boolean, things: number[] = []): Promise<boolean> {
    if (!plan || busy || leaving) return false;
    leaving = true;
    error = "";
    try {
      onplan?.(await post<TaskPlan>("/api/tasks/leave-out", { plan, list: sum.id, things, out }));
      return true;
    } catch (e) {
      error = (e as Error).message;
      return false;
    } finally {
      leaving = false;
    }
  }
  async function tick(x: Thing, box: HTMLInputElement) {
    if (!(await leave(!box.checked, [x.n]))) box.checked = !x.out;
  }
  const before = (state: string) => state === "will_make" || state === "will_change";
  const some = $derived(sum.counts.find((c) => c.state === picked));
  const todo = $derived(sum.counts.some((c) => before(c.state) && c.n > 0));
  const last = $derived(view ? Math.max(0, Math.ceil(view.found / view.size) - 1) : 0);
</script>

<div class="things">
  <div class="chips" role="group" aria-label={t("Show")}>
    <Chip label={`${t("All")} · ${n(sum.of)}`} on={!picked} onclick={() => pick("")} />
    {#each sum.counts as c (c.state)}<Chip label={`${c.words} · ${n(c.n)}`} on={picked === c.state} onclick={() => pick(c.state)} />{/each}
  </div>
  {#if sum.of > A_LOT}
    <input class="in" type="search" bind:value={search} oninput={soon} placeholder={t("Search this list")} aria-label={t("Search this list")} autocomplete="off" spellcheck="false" />
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
  {#if plan && (todo || sum.left_out)}
    <div class="buttons">
      <!-- They are about the whole list, so they are not there while only a part of it is shown. -->
      {#if !picked && !search.trim()}
        {#if todo}<Button disabled={busy || leaving} onclick={() => leave(true)}>{t("Leave all out")}</Button>{/if}
        {#if sum.left_out}<Button disabled={busy || leaving} onclick={() => leave(false)}>{t("Take all")}</Button>{/if}
      {/if}
      <span class="note" role="status">{sum.left_out ? tn(sum.left_out, "You left {n} out", "You left {n} out") : t("Untick what should stay as it is.")}</span>
    </div>
  {/if}
  {#if view}
    <ul class="rows lines one" aria-label={label}>
      {#each view.things as x (x.n)}
        <li>
          <div class="row">
            {#if plan && (before(x.state) || x.out)}
              <label class="tick"><input type="checkbox" checked={!x.out} disabled={busy || leaving} aria-label={t("Change {name}", { name: x.name || t("Number {n}", { n: x.n }) })} onchange={(e) => tick(x, e.currentTarget)} /></label>
            {/if}
            <button type="button" class="name" aria-expanded={open === x.n} onclick={() => toggle(x)}>
              <span>{x.name || t("Number {n}", { n: x.n })}</span>
              {#if x.problem}<span class="note">{x.problem}</span>{/if}
            </button>
            <span class="state"><Dot state={thingDot(x.state)} />{x.words}</span>
            {#if onundo && of && x.can_undo}
              <Button kind="quiet" label={t("Undo: {step}", { step: x.name })} onclick={() => onundo({ of, things: [x.n] })}>{t("Undo")}</Button>
            {/if}
          </div>
          {#if x.problem && x.detail}<div class="inside"><Why detail={x.detail} /></div>{/if}
          {#if open === x.n && detail}
            {@const systems = (detail.systems || []).filter((s) => !s.off && !s.left_out)}
            {@const rows = before(x.state) ? changes(systems) : []}
            <div class="inside">
              {#if rows.length}
                <ChangeLines {rows} label={t("What changes")} />
                {#each systems as s, i (i)}{#if s.things}<RunSteps systems={[s]} {approval} />{/if}{/each}
              {:else if systems.length}<RunSteps {systems} {approval} />
              {:else}<p class="note">{t("There is nothing more to show.")}</p>{/if}
            </div>
          {/if}
        </li>
      {:else}
        <li class="note none">{t("Nothing in the list is like that.")}</li>
      {/each}
    </ul>
    <div class="buttons">
      {#if view.found > view.size}
        <span class="note">{t("{from} to {to} of {n}", { from: n(page * view.size + 1), to: n(Math.min(view.found, (page + 1) * view.size)), n: n(view.found) })}</span>
        <Button disabled={page === 0} onclick={() => from(page - 1)}>{t("Previous")}</Button>
        <Button disabled={page >= last} onclick={() => from(page + 1)}>{t("Next")}</Button>
      {/if}
      {#if !approval}<Button disabled={saving} onclick={() => save("xlsx")}>{t("Save as a spreadsheet")}</Button>{/if}
      {#if onundo && of && some && (some.state === "made" || some.state === "changed")}
        <Button onclick={() => onundo({ of, outcome: some.state })}>{tn(some.n, "Undo this one", "Undo these {n}")}</Button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .things{display:flex;flex-direction:column;gap:10px}
  .chips{display:flex;flex-wrap:wrap;gap:6px}
  .rows{max-height:560px;overflow-y:auto}
  .row{flex:1 1 100%;display:flex;flex-wrap:wrap;align-items:center;gap:4px 12px;min-height:var(--row-1)}
  .name{display:flex;flex:1 1 220px;flex-direction:column;min-width:0;padding:4px 0;border:0;background:none;text-align:left;overflow-wrap:anywhere;justify-content:center;cursor:pointer}
  .tick{display:flex;align-items:center;cursor:pointer}
  .name:hover > span:first-child{text-decoration:underline}
  .note{color:var(--t2);font-size:var(--f-2)}
  .inside{flex:1 0 100%;display:flex;flex-direction:column;gap:8px;padding:0 0 10px 12px;animation:ic-in var(--in) var(--ease) both}
  @media (pointer:coarse){.tick{min-width:32px;min-height:44px}.name{min-height:44px}}
</style>
