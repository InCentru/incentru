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
  import type { CopyFile, Thing, ThingDetail, ThingsSum, ThingsView, UndoThings } from "../lib/types";
  import { changes, thingDot } from "../places/tasks";
  import Button from "./Button.svelte";
  import ChangeLines from "./ChangeLines.svelte";
  import Chip from "./Chip.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import RunSteps from "./RunSteps.svelte";

  /** The things of a list a task goes through: how many are in each state, then the things, those to look at first. */
  let { sum, label, approval, of, onundo }: {
    sum: ThingsSum;
    label: string;
    /** The change that waits, when the list is read for its approval. */
    approval?: string;
    /** The key of the step with the list, to undo a part of it. */
    of?: string;
    onundo?: (what: UndoThings) => void;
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
  const counts = $derived(JSON.stringify(sum.counts));
  const n = (x: number) => x.toLocaleString(locale());

  async function read() {
    const mine = ++asked;
    const q = new URLSearchParams({ outcome: picked, search: search.trim(), page: String(page) });
    try {
      const got = await get<ThingsView>(`${base}?${q}`);
      if (mine !== asked) return;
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
  const before = (state: string) => state === "will_make" || state === "will_change";
  const some = $derived(sum.counts.find((c) => c.state === picked));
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
  {#if view}
    <ul class="rows" aria-label={label}>
      {#each view.things as x (x.n)}
        <li>
          <div class="row">
            <button type="button" class="name" aria-expanded={open === x.n} onclick={() => toggle(x)}>
              <span>{x.name || t("Number {n}", { n: x.n })}</span>
              {#if x.problem}<span class="note">{x.problem}</span>{/if}
            </button>
            <span class="state"><Dot state={thingDot(x.state)} />{x.words}</span>
            {#if onundo && of && x.can_undo}
              <Button kind="quiet" label={t("Undo: {step}", { step: x.name })} onclick={() => onundo({ of, things: [x.n] })}>{t("Undo")}</Button>
            {/if}
          </div>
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
  .things{display:flex;flex-direction:column;gap:14px}
  .chips{display:flex;flex-wrap:wrap;gap:8px}
  .rows{display:flex;flex-direction:column;max-height:560px;overflow-y:auto;border:1px solid var(--border);border-radius:14px}
  .rows > li + li{border-top:1px solid var(--border)}
  .row{display:flex;flex-wrap:wrap;align-items:center;gap:4px 16px;padding:4px 16px}
  .name{display:flex;flex:1 1 220px;flex-direction:column;gap:2px;min-width:0;min-height:44px;padding:10px 0;border:0;background:none;color:inherit;font:inherit;text-align:left;overflow-wrap:anywhere;justify-content:center;cursor:pointer}
  .name:hover > span:first-child{text-decoration:underline}
  .state{display:inline-flex;align-items:center;gap:8px;font-size:15px}
  .note{color:var(--text-2);font-size:14px}
  .none{padding:14px 16px}
  .inside{display:flex;flex-direction:column;gap:12px;padding:4px 16px 16px}
  .buttons{align-items:center}
</style>
