<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { amount, isShare, OF, rule, type Kind } from "../lib/brake";
  import { isBlock, runs, sources, spot, walk } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { t } from "../lib/i18n";
  import type { OwnTaskFile, OwnTaskValue, StopRule } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import Value from "./Value.svelte";

  /** What is about the whole task: its name, when it stops, and what its result shows. */
  let { e, part }: { e: Editing; part: string } = $props();

  const suggested = $derived.by(() => {
    let name = "";
    walk(e.task, (s) => {
      if (runs(s)) name = (e.forms[e.formOf(s)]?.title || e.draft?.steps[s.key]?.title || "").trim();
    });
    return name.length <= 60 ? name : "";
  });

  const stops = $derived(e.task.stop_if || []);
  const setStops = (all: StopRule[], what?: string) => e.change((task) => (task.stop_if = all), what);
  const number = (v: string) => (v.trim() === "" ? undefined : Number(v));

  const columns = $derived(e.task.result?.columns || []);
  type Columns = NonNullable<OwnTaskFile["result"]>["columns"];
  const edit = (f: (all: Columns) => void, what?: string) => e.change((task) => f((task.result ??= { columns: [] }).columns), what);
  /** The values of the things that the steps go through, and of what ran for each. */
  const all = $derived.by(() => {
    const keys: string[] = [];
    walk(e.task, (s, over) => {
      if (!over.length && s.each && (!e.task.result?.of?.length || e.task.result.of.includes(s.key))) keys.push(isBlock(s) ? s.each.steps?.at(-1)?.key || "" : s.key);
    });
    return keys.filter(Boolean).flatMap((k) => {
      const block = spot(e.task, k)!.over[0];
      const inside = block?.each?.steps || [];
      const last = inside.at(-1);
      const own = last?.key === k ? (e.draft?.steps[k]?.gives?.fields || []).map((f) => ({ path: `steps.${k}.${f.path}`, label: f.label, from: k, field: f })) : [];
      return [...sources(e.task, e.draft, k).filter((s) => s.from !== "?" && (!s.path.startsWith("steps.") || inside.some((x) => x.key === s.from))), ...own];
    });
  });
  const set = (n: number, v: OwnTaskValue | undefined, what?: string) => edit((x) => (x[n].value = v || {}), what && `${what} ${n}`);
</script>

{#if part === "name" || part === "description"}
  <label class="field"><span>{t("Name")}</span><input class="in" id="name" maxlength="60" autocomplete="off" data-focus="name" placeholder={t("Such as Friday clean-up")} value={e.task.name} oninput={(ev) => { const v = ev.currentTarget.value; e.change((task) => (task.name = v), "name"); }} /></label>
  {#if !e.task.name.trim() && suggested}<div><Button size="small" onclick={() => e.change((task) => (task.name = suggested))}>{t("Use “{name}”", { name: suggested })}</Button></div>{/if}
  {#each e.problemsOf("", "name") as p, i (i)}<p class="problem"><Dot state="warn" />{p.says}</p>{/each}
  <label class="field"><span>{t("Description")}<span class="quiet">{" · "}{t("optional")}</span></span><textarea class="in" rows="2" maxlength="300" data-focus="description" value={e.task.description || ""} oninput={(ev) => { const v = ev.currentTarget.value; e.change((task) => (task.description = v), "description"); }}></textarea></label>
{:else if part === "stop_if"}
  <p class="quiet">{t("Over a number here the task changes nothing and asks you.")}</p>
  {#each stops as r, i (i)}
    <div class="stop" role="group" aria-label={t("Rule {n}", { n: i + 1 })}>
      <span>{t("Stop when more than")}</span>
      <input class="in" type="number" inputmode="numeric" min={isShare(r) ? 1 : 0} max={isShare(r) ? 100 : undefined} step="1" aria-label={t("How many")} data-focus={i ? undefined : "stop_if"} value={amount(r) ?? ""} oninput={(ev) => { const v = number(ev.currentTarget.value); setStops(stops.map((x, k) => (k === i ? rule(v, isShare(r), r.of) : x)), "stop " + i); }} />
      <select class="in" aria-label={t("A number or a part of the list")} value={isShare(r) ? "share" : "number"} onchange={(ev) => { const share = ev.currentTarget.value === "share"; setStops(stops.map((x, k) => (k === i ? rule(amount(r), share, r.of) : x))); }}>
        <option value="number">{t("in all")}</option>
        <option value="share">{t("percent of the list")}</option>
      </select>
      <select class="in of" aria-label={t("Which changes count")} value={r.of || ""} onchange={(ev) => { const of = ev.currentTarget.value as Kind | ""; setStops(stops.map((x, k) => (k === i ? rule(amount(r), isShare(r), of) : x))); }}>
        {#each OF as [v, l] (v)}<option value={v}>{t(l)}</option>{/each}
      </select>
      <Button kind="quiet" size="small" label={t("Remove this rule")} onclick={() => setStops(stops.filter((_, k) => k !== i))}>{t("Remove")}</Button>
    </div>
  {/each}
  {#each e.problems.filter((p) => !p.step && (p.part === "stop" || p.part?.startsWith("stop_if"))) as p, i (i)}
    <p class="problem"><Dot state="warn" />{p.says}</p>
    {#if p.stops?.length}<div><Button size="small" onclick={() => setStops([...stops, ...p.stops!])}>{t("Use the suggested limit")}</Button></div>{/if}
  {/each}
  {#if stops.length < 8}<div><Button size="small" onclick={() => setStops([...stops, rule(undefined, false)])}>{t("Add a rule")}</Button></div>{/if}
{:else if part === "result"}
  <p class="quiet">{t("Once the task ran, a table shows one row for each thing it went through, with these columns.")}</p>
  {#each columns as c, n (n)}
    <div class="column">
      <label class="field"><span>{t("Column {n}", { n: n + 1 })}</span><input class="in" maxlength="80" autocomplete="off" data-focus={n ? undefined : "result"} value={c.name} oninput={(ev) => { const v = ev.currentTarget.value; edit((x) => (x[n].name = v), "result " + n); }} /></label>
      <Value {e} input={{ key: "result." + n, label: c.name || t("Column {n}", { n: n + 1 }), type: "text", required: true }} value={Object.keys(c.value).length ? c.value : undefined} {all} hidden={e.hidden("", "result." + n)} set={(v, what) => set(n, v, what)} />
      {#each e.problemsOf("", "result." + n) as p, i (i)}<p class="problem"><Dot state="warn" />{p.says}</p>{/each}
      <div><Button kind="quiet" size="small" label={t("Take out {field}", { field: c.name })} onclick={() => edit((x) => x.splice(n, 1))}>{t("Take out")}</Button></div>
    </div>
  {/each}
  <div><Button size="small" onclick={() => edit((x) => x.push({ name: "", value: {} }))}>{t("Add a column")}</Button></div>
{/if}

<style>
  .field,.column{display:flex;flex-direction:column;gap:5px;min-width:0}
  .field > span{font-weight:500}
  .field .quiet{font-weight:400}
  .column{gap:10px;padding-bottom:14px;border-bottom:1px solid var(--ln)}
  .stop{display:flex;flex-wrap:wrap;align-items:center;gap:6px;padding-bottom:10px;border-bottom:1px solid var(--ln)}
  .stop input{width:80px}
  .stop select{width:auto}
  .stop .of{max-width:100%}
</style>
