<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { readFile } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { filled, sent } from "../lib/picked";
  import type { BesideGiven, ListDraft, TaskForm, TaskInput } from "../lib/types";
  import { placed } from "../lib/within";
  import { givenTables } from "../places/beside";
  import { asked, column, type Fill, fillsFrom, FULL, give, matched, matchOf, SAME, samples, TURNS } from "../places/lists";
  import { givenRows, type Rows } from "../places/tables";
  import ErrorBox from "./ErrorBox.svelte";
  import Input from "./Input.svelte";
  import Seg from "./Seg.svelte";
  import TableRows from "./TableRows.svelte";
  import Wait from "./Wait.svelte";

  /**
   * What a task is given for a run: its answers, the rows of its tables, or a spreadsheet with a row
   * for each time. given is undefined until everything that is needed is there.
   */
  let { form, given = $bindable() }: { form: TaskForm; given?: BesideGiven } = $props();

  type Read = { name: string; draft: ListDraft; fills: Record<string, Fill>; turns: boolean; from: { name: string; data: string } };
  const tables = $derived(givenTables(form));
  const canList = $derived(!!form.for_list && !tables.length);
  let many = $state(false);
  let error = $state("");
  let busy = $state(false);
  let values = $state<Record<string, unknown>>({});
  let read = $state.raw<Read>();
  let tableRows = $state.raw<Record<string, Rows | undefined>>({});

  const rows = $derived(many ? read : undefined);
  $effect.pre(() => {
    for (const i of form.inputs) if (i.default !== undefined && !i.pick && values[i.key] === undefined) values[i.key] = i.default;
  });
  const places = placed(() => form.id, () => form.inputs, { get: (key) => values[key], set: (key, v) => (values[key] = v) });

  const own = $derived(rows ? asked(form.inputs, rows.fills).filter((i) => rows.fills[i.key] === SAME) : many ? [] : form.inputs);
  const answers = $derived(Object.fromEntries(own.filter((i) => filled(values[i.key])).map((i) => [i.key, sent(i, values[i.key])])));
  // A password nobody types isn't needed: it can't be compared.
  const missing = (list: TaskInput[]) => list.some((i) => i.required && i.type !== "password" && !filled(values[i.key]));
  const ready = $derived(many ? !!rows && matched(form.inputs.filter((i) => i.type !== "password"), rows.fills, values) : !missing(form.inputs) && tables.every((x) => givenRows(x, tableRows[x.key])));

  $effect(() => {
    given = !ready ? undefined : {
      inputs: answers,
      ...(tables.length ? { tables: Object.fromEntries(tables.map((x) => [x.key, givenRows(x, tableRows[x.key])!])) } : {}),
      ...(rows ? { list: { draft: rows.draft.draft, match: matchOf(rows.draft.columns, rows.fills, rows.turns) } } : {}),
    };
  });

  async function take(from: Read["from"], sheet = "") {
    busy = true;
    error = "";
    try {
      const draft = await post<ListDraft>("/api/lists/read", { task: form.id, ...from, sheet });
      read = { name: from.name, draft, fills: fillsFrom(draft.match, form.inputs, values), turns: Object.values(draft.match).includes(TURNS), from };
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function choose(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = "";
    if (!file || busy) return;
    if (file.size > 10 << 20) {
      error = t("The file is too large: at most 10 MB.");
      return;
    }
    await take({ name: file.name, data: await readFile(file) });
  }
  const set = (more: Partial<Read>) => (read = { ...read!, ...more });
</script>

{#snippet match(r: Read, i: TaskInput, same: boolean)}
  {@const at = `given-rows-${i.key}`}
  <div class="field">
    <label for={at}>{i.label}{#if !i.required}<span class="tag">{"\u00a0· "}{t("optional")}</span>{/if}</label>
    <select class="in" id={at} value={r.fills[i.key] || ""} onchange={(e) => set({ fills: give(r.fills, i.key, e.currentTarget.value) })}>
      <option value="">{i.required && i.type !== "password" ? t("Choose…") : t("Leave empty")}</option>
      {#if same}<option value={SAME}>{t("The same for every row")}</option>{/if}
      {#if i.type !== "password"}<optgroup label={t("From the column")}>{#each r.draft.columns as c (c)}<option value={column(c)}>{c}</option>{/each}</optgroup>{/if}
    </select>
    {#if samples(r.draft, r.fills[i.key]).length}<span class="quiet">{t("For example: {values}", { values: samples(r.draft, r.fills[i.key]).join(", ") })}</span>{/if}
  </div>
{/snippet}
{#snippet file(r: Read | undefined)}
  <div class="buttons">
    <label class="pickfile">
      <input type="file" accept=".csv,.tsv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={(e) => choose(e)} disabled={busy} />
      <span>{r ? t("Choose another file") : t("Choose a file")}</span>
    </label>
    {#if r}<span class="quiet">{[r.name, tn(r.draft.count, "{n} row", "{n} rows")].join(" · ")}</span>{/if}
  </div>
  <Wait on={busy} what={t("Reading the file")} kinds={["file"]} />
  {#if r && r.draft.sheets?.length > 1}
    <div class="field">
      <label for="sheet-rows">{t("Sheet")}</label>
      <select class="in" id="sheet-rows" value={r.draft.sheet} disabled={busy} onchange={(e) => take(r.from, e.currentTarget.value)}>
        {#each r.draft.sheets as s (s)}<option value={s}>{s}</option>{/each}
      </select>
    </div>
  {/if}
{/snippet}

<div class="given">
  {#if canList}
    <Seg label={t("How many times")} value={many ? "many" : "one"} options={[{ value: "one", label: t("Once") }, { value: "many", label: t("For every row of a spreadsheet") }]} onpick={(v) => (many = v === "many")} />
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
  {#each tables as x (x.key)}
    <TableRows task={form.id} table={x} bind:rows={() => tableRows[x.key], (r) => (tableRows = { ...tableRows, [x.key]: r })} />
  {/each}
  {#if many}
    {@render file(rows)}
    {#if rows}
      {#if rows.draft.names}
        {@render match(rows, { key: FULL, label: t("Full name, when it is in one column"), type: "text", required: false } as TaskInput, false)}
        {#if rows.fills[FULL]}<label class="choice"><input type="checkbox" checked={rows.turns} onchange={(e) => set({ turns: e.currentTarget.checked })} />{t("The last name comes first")}</label>{/if}
      {/if}
      {#each asked(form.inputs, rows.fills) as i (i.key)}{@render match(rows, i, true)}{/each}
    {/if}
  {/if}
  {#each own as i (i.key)}
    <Input input={rows ? { ...i, required: i.type !== "password" } : i} system={i.system} id={"in-" + i.key} task={form.id} place={values[i.within || ""]} onchange={() => places.changed(i.key)} bind:value={values[i.key]} />
  {/each}
</div>

<style>
  .given{display:flex;flex-direction:column;gap:12px;align-items:flex-start}
  .given > :global(*){max-width:100%}
  .field{display:flex;flex-direction:column;gap:4px;align-items:flex-start;width:100%;max-width:460px}
  .field > label{font-weight:500}
  .tag{color:var(--t2);font-weight:400}
  .choice{display:flex;align-items:flex-start;gap:8px;cursor:pointer}
</style>
