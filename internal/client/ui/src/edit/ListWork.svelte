<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { groupsOf, spot, type Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { fieldName, itemOfList, listName } from "../lib/editwords";
  import { t } from "../lib/i18n";
  import type { OwnTaskFileStep, OwnTaskListAt, OwnTaskListStep, OwnTaskShape, OwnTaskSide } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Conditions from "./Conditions.svelte";
  import Formula from "./Formula.svelte";
  import Lists from "./Lists.svelte";

  /** What a step does with a list: which lists, by which field, and what it keeps. */
  let { e, step }: { e: Editing; step: OwnTaskFileStep } = $props();

  const l = $derived(step.list!);
  const inBlock = $derived(!!spot(e.task, step.key)?.over.length);
  const edit = (f: (l: OwnTaskListStep) => void, what?: string) => e.change((task) => {
    const s = e.stepOf(step.key, task);
    if (s?.list) f(s.list);
  }, what);

  /** fieldsOf are the fields of a list as values of a thing. */
  const fieldsOf = (shape: OwnTaskShape | undefined, prefix = ""): Source[] => (shape?.fields || []).map((f) => ({ path: prefix + f.path, label: f.in ? `${f.in} · ${f.label}` : f.label, from: "", field: f }));
  const plain = (s: Source) => !s.field.whole;
  const item = $derived(itemOfList(e, l));
  const sides = $derived({ first: itemOfList(e, l.first), second: itemOfList(e, l.second) });
  const asks = $derived<Source[]>((e.task.inputs || []).map((q) => ({ path: "ask." + q.key, label: q.label, from: "?", field: { path: q.key, label: q.label } })));

  function place(to: OwnTaskListStep | OwnTaskSide, at: OwnTaskListAt) {
    delete to.step;
    delete to.table;
    delete to.list;
    Object.assign(to, at);
  }
  /** match sets how the things of one side are matched, and writes it once when both sides have the same. */
  function match(side: "first" | "second", v: { by?: string; formula?: string }, what?: string) {
    edit((x) => {
      const now = { first: { by: x.first?.formula ? undefined : x.first?.by || x.by, formula: x.first?.formula }, second: { by: x.second?.formula ? undefined : x.second?.by || x.by, formula: x.second?.formula } };
      now[side] = { by: v.by, formula: v.formula };
      // The other list most often has the field under the same name.
      const other = side === "first" ? "second" : "first";
      if (v.by && !now[other].by && now[other].formula === undefined && sides[other]?.fields.some((f) => f.path === v.by)) now[other].by = v.by;
      delete x.by;
      for (const s of ["first", "second"] as const) {
        const to = (x[s] ??= {});
        delete to.by;
        delete to.formula;
        if (now[s].formula !== undefined) to.formula = now[s].formula;
        else if (now[s].by) to.by = now[s].by;
      }
      if (x.first!.by && x.first!.by === x.second!.by) {
        x.by = x.first!.by;
        delete x.first!.by;
        delete x.second!.by;
      }
    }, what);
  }
  const by = (side: "first" | "second") => (l[side]?.formula !== undefined ? "=" : l[side]?.by || l.by || "");
  const pairs = $derived((l.fields || []).map((f) => (typeof f === "string" ? { first: f, second: f } : { first: f.first, second: f.second })));
  const setPairs = (all: { first: string; second: string }[]) => edit((x) => (x.fields = all.map((p) => (p.first === p.second ? p.first : p))));
  const tick = (key: "fields" | "add", path: string, on: boolean) => edit((x) => {
    const now = ((x[key] || []) as (string | { first: string })[]).map((f) => (typeof f === "string" ? f : f.first)).filter((f) => f !== path);
    x[key] = on ? [...now, path] : now;
  });
</script>

{#snippet field(label: string, value: string, shape: OwnTaskShape | undefined, part: string, onpick: (path: string) => void, formula = false)}
  <label class="field"><span>{label}</span>
    <select class="in" data-focus={part} {value} onchange={(ev) => onpick(ev.currentTarget.value)}>
      {#if !value || (value !== "=" && !shape?.fields.some((f) => f.path === value))}<option {value}>{fieldName(shape, value) || t("Choose…")}</option>{/if}
      {#each groupsOf(fieldsOf(shape).filter(plain)).flatMap((g) => g.list) as f (f.path)}<option value={f.path}>{f.label}</option>{/each}
      {#if formula}<option value="=">{t("Put together from pieces")}</option>{/if}
    </select>
  </label>
{/snippet}

{#snippet ticks(label: string, key: "fields" | "add", fields: Source[])}
  <fieldset class="ticks">
    <legend>{label}</legend>
    {#each fields as f, n (f.path)}<label><input type="checkbox" data-focus={n ? undefined : "list.fields"} checked={((l[key] || []) as (string | { first: string })[]).some((x) => (typeof x === "string" ? x : x.first) === f.path)} onchange={(ev) => tick(key, f.path, ev.currentTarget.checked)} />{f.label}</label>{/each}
  </fieldset>
{/snippet}

{#if l.do === "compare"}
  {#each ["first", "second"] as const as side (side)}
    <div class="side">
      <Lists {e} step={step.key} {inBlock} at={l[side]} label={side === "first" ? t("First list") : t("Second list")} part={"list." + side} onpick={(at) => edit((x) => place((x[side] ??= {}), at))} />
      {@render field(t("Matched by"), by(side), sides[side], side === "first" ? "list.by" : "", (path) => match(side, path === "=" ? { formula: by(side) ? "item." + by(side) : "" } : { by: path }), true)}
      {#if l[side]?.formula !== undefined}
        <Formula {e} step={step.key} side={l[side]} formula several={false} value={{ formula: l[side]!.formula }} all={[...fieldsOf(sides[side], "item."), ...asks]} label={t("Matched by")} hidden={e.hidden(step.key, "list." + side)}
          set={(v, what) => match(side, { formula: v.formula ?? "" }, what + side)} />
      {/if}
    </div>
  {/each}
  <fieldset class="ticks">
    <legend>{t("What makes two of them different")}</legend>
    {#each pairs as p, n (n)}
      <div class="pair">
        {#each ["first", "second"] as const as side (side)}
          <select class="in" aria-label={t("Field in {list}", { list: listName(e, l[side]) })} value={p[side]} onchange={(ev) => { const v = ev.currentTarget.value; setPairs(pairs.map((x, i) => (i !== n ? x : side === "first" && (!x.second || x.second === x.first) && sides.second?.fields.some((f) => f.path === v) ? { first: v, second: v } : { ...x, [side]: v }))); }}>
            {#if !sides[side]?.fields.some((f) => f.path === p[side])}<option value={p[side]}>{fieldName(sides[side], p[side]) || t("Choose…")}</option>{/if}
            {#each groupsOf(fieldsOf(sides[side]).filter(plain)).flatMap((g) => g.list) as f (f.path)}<option value={f.path}>{f.label}</option>{/each}
          </select>
        {/each}
        <Button kind="quiet" size="small" label={t("Take out {field}", { field: fieldName(sides.first, p.first) })} onclick={() => setPairs(pairs.filter((_, i) => i !== n))}>{t("Take out")}</Button>
      </div>
    {/each}
    <div><Button size="small" onclick={() => setPairs([...pairs, { first: "", second: "" }])}>{t("Compare one more field")}</Button></div>
  </fieldset>
{:else}
  <Lists {e} step={step.key} {inBlock} at={l} label={t("List")} part="list.of" onpick={(at) => edit((x) => place(x, at))} />
  {#if l.do === "filter"}
    <div class="field" data-focus-in="list.where"><span>{t("Keep those that meet every condition")}</span>
      <Conditions {e} all={fieldsOf(item)} list={(l.where || []).map((w) => ({ path: w.field, is: w.is, value: w.value }))} problems={() => []}
        set={(all, what) => edit((x) => (x.where = all.map(({ path, is, value }) => ({ field: path, is, ...(value !== undefined ? { value } : {}) }))), what)} />
    </div>
  {:else if l.do === "keep"}
    {@render ticks(t("What to keep of each"), "fields", fieldsOf(item))}
  {:else}
    {#if l.do === "lookup"}<Lists {e} step={step.key} {inBlock} at={l.in} label={t("Look in")} part="list.in" onpick={(at) => edit((x) => place((x.in ??= { by: "" }), at))} />{/if}
    {@render field(l.do === "total" ? t("For each of the same (optional)") : t("By the field"), l.by || "", item, "list.by", (path) => edit((x) => {
      x.by = path;
      if (x.do === "lookup" && !x.in?.by && itemOfList(e, x.in)?.fields.some((f) => f.path === path)) (x.in ??= { by: "" }).by = path;
    }))}
    {#if l.do === "lookup"}{@render field(t("It is this field there"), l.in?.by || "", itemOfList(e, l.in), "", (path) => edit((x) => ((x.in ??= { by: "" }).by = path)))}
    {:else if l.do === "sort"}
      <label class="check"><input type="checkbox" checked={!!l.down} onchange={(ev) => { const on = ev.currentTarget.checked; edit((x) => { if (on) x.down = true; else delete x.down; }); }} />{t("The last first")}</label>
    {:else if l.do === "total"}{@render ticks(t("What to add up"), "add", fieldsOf(item).filter((f) => f.field.number || l.add?.includes(f.path)))}{/if}
  {/if}
{/if}

<style>
  .field,.side,.ticks{display:flex;flex-direction:column;gap:5px;min-width:0}
  .field > span,legend{font-weight:500}
  .side{gap:12px;padding-bottom:14px;border-bottom:1px solid var(--ln)}
  .ticks{margin:0;padding:0;border:0}
  legend{margin-bottom:6px}
  .ticks label,.check{display:flex;align-items:center;gap:8px;cursor:pointer}
  .pair{display:grid;grid-template-columns:minmax(0,1fr) minmax(0,1fr) auto;gap:6px;align-items:center}
</style>
