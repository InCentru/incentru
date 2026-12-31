<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { get, post } from "../lib/api";
  import { plainName } from "../lib/editwords";
  import { t, tn } from "../lib/i18n";
  import { keyOf } from "../lib/edit";
  import { toField, toValue } from "../lib/fields";
  import { filled } from "../lib/picked";
  import { namesFor, simple, type Place } from "../lib/source";
  import type { ActionSummary, OwnTable, TableDraft, TableSource, TaskForm } from "../lib/types";
  import { placed } from "../lib/within";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Input from "./Input.svelte";
  import Wait from "./Wait.svelte";

  /** Where a table of a task is read each time: something a system lists, and which column is which. */
  let { table, legend, words, system = "", onuse }: {
    table: OwnTable;
    legend: string;
    /** Where it is read now, in words; without it the person gives the rows. */
    words?: string;
    /** The name of the system it is read from now. */
    system?: string;
    /** columns are the ones to have, for a table that has none yet. */
    onuse: (place: Place, names: Record<string, string>, title: string, columns: OwnTable["columns"]) => void;
  } = $props();

  const id = $derived("source-" + table.key);
  let open = $state(false);
  let busy = $state(false);
  let reading = $state(false); // the system is asked, and not only what it offers
  let error = $state("");
  let actions = $state.raw<ActionSummary[]>([]);
  let where = $state("");
  let what = $state("");
  let form = $state.raw<TaskForm>();
  let values = $state<Record<string, unknown>>({});
  /** The lists that were read, and with what: a change to the form reads them again. */
  let lists = $state.raw<TableSource[]>();
  let input = $state.raw<Record<string, unknown>>({});
  let path = $state("");
  let names = $state<Record<string, string>>({});

  const systems = $derived([...new Set(actions.map((a) => a.system))]);
  const offered = $derived(actions.filter((a) => a.system === where).sort((a, b) => Number(!!a.expert) - Number(!!b.expert)));
  const action = $derived(actions.find((a) => a.id === what));
  const inputs = $derived((form?.inputs || []).filter((i) => i.type !== "password"));
  const list = $derived(lists?.find((l) => l.list === path));
  const lacking = $derived(inputs.some((i) => i.required && !filled(values[i.key]) && !filled(i.default)));
  /** The table has no columns yet: the person ticks the ones it is to have. */
  const fresh = $derived(!table.columns.length);
  let ticked = $state<Record<string, boolean>>({});
  const matched = $derived(!!list && (fresh ? list.columns.some((c) => ticked[c]) :  table.columns.every((c) => !c.required || names[c.key]) && table.columns.some((c) => names[c.key])));

  const places = placed(() => what, () => inputs, { get: (key) => values[key], set: (key, v) => { values[key] = v; lists = undefined; } });

  async function during(run: () => Promise<void>) {
    busy = true;
    error = "";
    try {
      await run();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = reading = false;
    }
  }
  const start = () => during(async () => {
    actions = ((await get<ActionSummary[] | null>("/api/actions")) || []).filter((a) => !a.changes && !a.blocked);
    open = true;
    const now = simple(table.from) ? actions.find((a) => a.system === system && a.key === table.from?.action) : undefined;
    where = now?.system || (systems.length === 1 ? systems[0] : "");
    await choose(now?.id || "");
    if (now) for (const i of inputs) if (table.from?.input?.[i.key]) values[i.key] = toField(i, table.from.input[i.key].always);
  });
  async function choose(to: string) {
    what = to;
    form = lists = undefined;
    values = {};
    if (to) form = await get<TaskForm>(`/api/tasks/${encodeURIComponent(to)}`);
  }
  function take(l: TableSource | undefined) {
    path = l?.list || "";
    names = l ? namesFor(table, l.columns) : {};
    ticked = Object.fromEntries((l?.columns || []).slice(0, 6).map((c) => [c, true]));
  }
  const read = () => during(async () => {
    reading = true;
    const send: Record<string, unknown> = {};
    for (const i of inputs) {
      const v = toValue(i, values[i.key]);
      if (v !== undefined) send[i.key] = v;
    }
    const d = await post<TableDraft>("/api/tables/read", { system: action!.system, action: action!.key, input: send });
    input = send;
    lists = d.lists || [];
    // The list that has the most of the table's columns comes first.
    const fits = (l: TableSource) => Object.keys(namesFor(table, l.columns)).length;
    take(lists.find((l) => l.list === (table.from?.list || "") && fits(l)) || [...lists].sort((a, b) => fits(b) - fits(a))[0]);
  });
  function use() {
    const columns: OwnTable["columns"] = [];
    if (fresh) for (const c of list!.columns.filter((x) => ticked[x]).slice(0, 40)) {
      const key = keyOf(c, columns.map((x) => x.key));
      columns.push({ key, label: plainName(c), ...(key !== c ? { name: c } : {}) });
    }
    onuse({ name: action!.system, integration: action!.connector, action: action!.key, input, list: path }, Object.fromEntries(Object.entries(names).filter(([, v]) => v)), action!.title, columns);
    open = false;
  }
  /** What the first rows have in a column. */
  const some = (name: string): string => {
    const at = list?.columns.indexOf(name) ?? -1;
    return at < 0 ? "" : [...new Set(list!.first.map((r) => r[at]).filter(Boolean))].slice(0, 3).join(", ");
  };
</script>

<fieldset disabled={busy}>
  <legend>{legend}</legend>
  {#if error}<ErrorBox text={error} />{/if}
  <Wait on={busy} what={reading ? t("Reading from {system}", { system: where }) : t("Reading what your systems can do")} />
  {#if !open}
    <p class="quiet">{words || t("You give its rows")}</p>
    <div class="buttons"><Button label={t("Choose where {table} is read", { table: table.label })} onclick={start}>{t("Choose where it is read")}</Button></div>
  {:else}
    {#if !systems.length}<p class="quiet">{t("No system here has something to read.")}</p>{:else}
      <div class="field">
        <label for={id + "-system"}>{t("System")}</label>
        <select class="in" id={id + "-system"} bind:value={where} onchange={() => choose("")}>
          <option value="">{t("Choose…")}</option>
          {#each systems as s (s)}<option value={s}>{s}</option>{/each}
        </select>
      </div>
    {/if}
    {#if where}
      <div class="field">
        <label for={id + "-action"}>{t("What to read")}</label>
        <select class="in" id={id + "-action"} value={what} onchange={(e) => { const to = e.currentTarget.value; during(() => choose(to)); }}>
          <option value="">{t("Choose…")}</option>
          {#each offered as a (a.id)}<option value={a.id}>{a.title}</option>{/each}
        </select>
        {#if action?.description}<span class="quiet">{action.description}</span>{/if}
      </div>
    {/if}
    {#if form}
      {#each inputs as i (i.key)}
        <Input input={i} id={`${id}-in-${i.key}`} system={i.pick !== "person" ? where : undefined} task={what} place={i.within ? values[i.within] : undefined}
          bind:value={values[i.key]} onchange={() => { lists = undefined; places.changed(i.key); }} />
      {/each}
    {/if}
    {#if lists && !lists.length}<p class="quiet">{t("It gives no list. Choose something else to read.")}</p>{/if}
    {#if lists && lists.length > 1}
      <div class="field">
        <label for={id + "-list"}>{t("List")}</label>
        <select class="in" id={id + "-list"} value={path} onchange={(e) => take(lists!.find((l) => l.list === e.currentTarget.value))}>
          {#each lists as l (l.list)}<option value={l.list}>{l.list || t("The whole answer")}</option>{/each}
        </select>
      </div>
    {/if}
    {#if list}
      <p class="quiet" role="status">{tn(list.count, "{n} row", "{n} rows")}{#if list.more}{" · "}{t("The system has more.")}{/if}</p>
      {#if fresh}
        <fieldset class="ticks">
          <legend>{t("What to take of each row")}</legend>
          {#each list.columns as c (c)}<label><input type="checkbox" bind:checked={ticked[c]} />{c}<span class="quiet">{some(c)}</span></label>{/each}
        </fieldset>
      {/if}
      {#each table.columns as c (c.key)}
        <div class="field">
          <label for={`${id}-${c.key}`}>{c.label}{#if !c.required}<span class="tag">{"\u00a0· "}{t("optional")}</span>{/if}</label>
          <select class="in" id={`${id}-${c.key}`} value={names[c.key] || ""} onchange={(e) => (names[c.key] = e.currentTarget.value)}>
            <option value="">{c.required ? t("Choose…") : t("Leave empty")}</option>
            <optgroup label={t("From the column")}>{#each list.columns as name (name)}<option value={name}>{name}</option>{/each}</optgroup>
          </select>
          {#if names[c.key] && some(names[c.key])}<span class="quiet">{t("For example: {values}", { values: some(names[c.key]) })}</span>{/if}
        </div>
      {/each}
    {/if}
    <div class="buttons">
      <Button kind="quiet" onclick={() => { open = false; error = ""; }}>{t("Cancel")}</Button>
      {#if list}<Button kind="primary" disabled={!matched} onclick={use}>{t("Use this list")}</Button>
      {:else}<Button disabled={!form || lacking} onclick={read}>{t("Read it")}</Button>{/if}
    </div>
  {/if}
</fieldset>

<style>
  .field{display:flex;flex-direction:column;gap:4px;align-items:flex-start;width:100%;max-width:460px}
  .field > label,legend{font-weight:500}
  .tag{color:var(--t2);font-weight:400}
  fieldset{display:flex;flex-direction:column;gap:10px;width:100%;margin:0;padding:0;border:0;min-width:0}
  legend{margin-bottom:6px}
  .ticks{gap:2px}
  .ticks label{display:flex;align-items:center;gap:8px;cursor:pointer}
  .ticks .quiet{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
</style>
