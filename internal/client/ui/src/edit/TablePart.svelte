<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { keyOf, slotFor } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { detailWords } from "../lib/editwords";
  import { N_, t } from "../lib/i18n";
  import { readFrom, type Place } from "../lib/source";
  import type { OwnTable } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import SourcePick from "../parts/SourcePick.svelte";

  /** A list the task has before its first step: where it is read, or what the person gives for each row. */
  let { e, table }: { e: Editing; table: OwnTable } = $props();

  const TYPES: [string, string][] = [["", N_("Text")], ["number", N_("Number")], ["yes_no", N_("Yes or no")], ["date", N_("Date")], ["list", N_("Several values")]];
  const edit = (f: (x: OwnTable) => void, what?: string) => e.change((task) => {
    const x = task.tables?.find((y) => y.key === table.key);
    if (x) f(x);
  }, what);
  const system = $derived(e.task.systems?.[table.from?.system || ""]?.name || "");
  const action = $derived(table.from?.action ? `action:${system}:${table.from.action}` : "");
  // What its details are called.
  $effect(() => void (system && action && !(action in e.forms) && e.form(action)));
  const words = $derived(table.from?.result ? t("What a task did the last time it ran") : table.from ? t("{action} in {system}", { action: e.draft?.tables[table.key]?.title || table.from.action || "", system: system || e.draft?.tables[table.key]?.system || "" }) : undefined);

  function use(place: Place, names: Record<string, string>, _title: string, columns: OwnTable["columns"]) {
    e.change((task) => {
      if (columns.length) task.tables!.find((x) => x.key === table.key)!.columns = columns;
      slotFor(task, place.name, place.integration);
      Object.assign(task, readFrom(structuredClone(task), table.key, place, names));
    });
  }
</script>

<label class="field"><span>{t("What the list is called")}</span><input class="in" maxlength="80" autocomplete="off" data-focus="label" value={table.label} oninput={(ev) => { const v = ev.currentTarget.value; edit((x) => (x.label = v), "label"); }} /></label>

{#key table.key}<SourcePick {table} legend={t("Where it is read")} {words} {system} onuse={use} />{/key}
{#if table.from}
  {#each Object.entries(table.from.input || {}) as [key, v] (key)}
    <p class="read"><span class="quiet">{e.forms[action]?.inputs.find((i) => i.key === key)?.label || key}</span> <code>{v.formula || v.text || detailWords(e, "", v)}</code></p>
    {#each e.problemsOf(table.key, "input." + key) as p, i (i)}<p class="wrong">{p.says}</p>{/each}
  {/each}
  <div><Button kind="quiet" size="small" onclick={() => edit((x) => { delete x.from; for (const c of x.columns) delete c.name; })}>{t("I give its rows instead")}</Button></div>
{/if}

<fieldset>
  <legend>{t("What each row has")}</legend>
  {#each table.columns as c, n (c.key)}
    <div class="column" role="group" aria-label={c.label || c.key}>
      <input class="in" maxlength="80" autocomplete="off" aria-label={t("Column")} value={c.label} oninput={(ev) => { const v = ev.currentTarget.value; edit((x) => (x.columns[n].label = v), "column " + c.key); }} />
      <select class="in" aria-label={t("Kind of value")} value={c.type === "text" ? "" : c.type || ""} onchange={(ev) => { const v = ev.currentTarget.value; edit((x) => { if (v) x.columns[n].type = v; else delete x.columns[n].type; }); }}>{#each TYPES as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}</select>
      <Button kind="quiet" size="small" label={t("Take out {field}", { field: c.label })} onclick={() => edit((x) => { x.columns.splice(n, 1); if (x.id === c.key) delete x.id; })}>{t("Take out")}</Button>
      <label class="check"><input type="checkbox" checked={!!c.required} onchange={(ev) => { const on = ev.currentTarget.checked; edit((x) => { if (on) x.columns[n].required = true; else delete x.columns[n].required; }); }} />{t("Always filled in")}</label>
    </div>
  {/each}
  <div><Button size="small" onclick={() => edit((x) => { const label = t("Column {n}", { n: x.columns.length + 1 }); x.columns.push({ key: keyOf(label, x.columns.map((c) => c.key)), label }); })}>{t("Add a column")}</Button></div>
</fieldset>

<label class="field"><span>{t("What names a row")}</span>
  <select class="in" value={table.id || ""} onchange={(ev) => { const v = ev.currentTarget.value; edit((x) => { if (v) x.id = v; else delete x.id; }); }}>
    <option value="">{t("Nothing")}</option>
    {#each table.columns as c (c.key)}<option value={c.key}>{c.label}</option>{/each}
  </select>
</label>
<label class="check"><input type="checkbox" checked={!!table.may_be_empty} onchange={(ev) => { const on = ev.currentTarget.checked; edit((x) => { if (on) x.may_be_empty = true; else delete x.may_be_empty; }); }} />{t("It can be empty. Otherwise an empty list stops the task.")}</label>

<style>
  .field,fieldset{display:flex;flex-direction:column;gap:5px;min-width:0}
  .field > span,legend{font-weight:500}
  fieldset{gap:12px;margin:0;padding:0;border:0}
  legend{margin-bottom:6px}
  .column{display:grid;grid-template-columns:minmax(0,1fr) 120px auto;gap:4px 6px;align-items:center}
  .check{display:flex;align-items:center;gap:8px;color:var(--t2);cursor:pointer}
  .column .check{grid-column:1 / -1}
  .read{overflow-wrap:anywhere}
  code{font-family:var(--mono);font-size:var(--f-2)}
  .wrong{color:var(--wa)}
</style>
