<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { join, type Node as Pieces, type Op, type Piece } from "../lib/formula";
  import { N_, t } from "../lib/i18n";
  import Button from "../parts/Button.svelte";
  import Chip from "../parts/Chip.svelte";
  import Node from "./Node.svelte";
  import Sources from "./Sources.svelte";

  /** The pieces of a formula: a text put together, a list of them, or several with a name each. */
  let { e, node, all, label, ask, several = true, set }: {
    e: Editing;
    node: Pieces;
    all: Source[];
    label: string;
    /** Adds a question and gives its place in a formula. */
    ask: () => string;
    /** It may also be a list, or several with a name each. */
    several?: boolean;
    set: (n: Pieces) => void;
  } = $props();

  const OPS: [Op["do"], string][] = [["lower", N_("Small letters")], ["upper", N_("Capital letters")], ["capital", N_("Capital first letter")], ["plain", N_("Without accents")], ["trim", N_("Without spaces around")], ["first", N_("Only the first letters")], ["date", N_("As a date")]];
  const NEW = "?new";

  const shape = (to: string) => {
    if (to === node.is) return;
    const now = node.is === "join" ? node : node.is === "list" ? node.items[0] : node.entries[0]?.value;
    const one = now?.is === "join" ? now : join();
    set(to === "list" ? { is: "list", items: [one] } : to === "map" ? { is: "map", entries: [{ name: "", value: one }] } : one);
  };
  const has = (ops: Op[], what: Op["do"]) => ops.find((o) => o.do === what);
  function toggle(ops: Op[], what: Op["do"]): Op[] {
    if (has(ops, what)) return ops.filter((o) => o.do !== what);
    // One case at a time, and a date is made a text before anything else is done to it.
    const cases = ["lower", "upper", "capital"];
    const left = cases.includes(what) ? ops.filter((o) => !cases.includes(o.do)) : ops;
    return what === "date" ? [{ do: "date", as: "%d.%m.%Y" }, ...left] : [...left, what === "first" ? { do: "first", n: 1 } : { do: what } as Op];
  }
  const piece = (n: number, p: Piece) => node.is === "join" && set({ ...node, parts: node.parts.map((x, i) => (i === n ? p : x)) });
  // Words nobody wrote add nothing, so the next piece takes their place.
  const put = (p: Piece) => node.is === "join" && set({ ...node, parts: [...node.parts.filter((x) => x.is !== "words" || x.words), p] });
  function swap(n: number, by: number) {
    if (node.is !== "join") return;
    const parts = [...node.parts];
    [parts[n], parts[n + by]] = [parts[n + by], parts[n]];
    set({ ...node, parts });
  }
  const value = (path: string): string => (path === NEW ? ask() : path);
  const extra = $derived([{ value: "today", label: t("Today") }, { value: NEW, label: t("Ask me something new") }]);
  /** The question a piece takes the answer of. */
  const asked = (p: Piece) => (p.is === "value" && p.path.startsWith("ask.") ? e.task.inputs?.find((q) => "ask." + q.key === p.path) : undefined);
</script>

{#snippet work(ops: Op[], to: (ops: Op[]) => void, name: string)}
  {#each OPS.filter(([what]) => has(ops, what)) as [what, words] (what)}<Chip label={t(words)} on onclick={() => to(toggle(ops, what))} />{/each}
  <select class="in more" aria-label={t("Change {detail}", { detail: name })} value="" onchange={(ev) => { const what = ev.currentTarget.value as Op["do"]; ev.currentTarget.value = ""; if (what) to(toggle(ops, what)); }}>
    <option value="">{t("Change it…")}</option>
    {#each OPS.filter(([what]) => !has(ops, what)) as [what, words] (what)}<option value={what}>{t(words)}</option>{/each}
  </select>
  {#each ops as o, i (i)}
    {#if o.do === "first"}<label class="small">{t("How many letters")}<input class="in n" type="number" min="1" max="200" value={o.n} oninput={(ev) => { const n = Math.floor(Number(ev.currentTarget.value)); if (n > 0) to(ops.map((x, k) => (k === i ? { do: "first", n } : x))); }} /></label>
    {:else if o.do === "date"}<label class="small">{t("How it is written")}<input class="in" autocomplete="off" value={o.as} oninput={(ev) => to(ops.map((x, k) => (k === i ? { do: "date", as: ev.currentTarget.value } : x)))} /></label>{/if}
  {/each}
{/snippet}
{#snippet place(n: number)}
  {#if n}<Button kind="quiet" size="small" label={t("Move piece {n} before", { n: n + 1 })} onclick={() => swap(n, -1)}>{t("Move before")}</Button>{/if}
{/snippet}
{#snippet out(n: number)}
  <Button kind="quiet" size="small" label={t("Take out piece {n}", { n: n + 1 })} onclick={() => node.is === "join" && set({ ...node, parts: node.parts.filter((_, i) => i !== n) })}>{t("Take out")}</Button>
{/snippet}

<div class="node" role="group" aria-label={label}>
  {#if several || node.is !== "join"}
    <select class="in kind" aria-label={t("What {detail} is", { detail: label })} value={node.is} onchange={(ev) => shape(ev.currentTarget.value)}>
      <option value="join">{t("One text")}</option>
      <option value="list">{t("A list")}</option>
      <option value="map">{t("Several, each with a name")}</option>
    </select>
  {/if}
  {#if node.is === "join"}
    <ol>
      {#each node.parts as p, n (n)}
        <li>
          {#if p.is === "words"}
            <div class="one"><input class="in" aria-label={t("Words")} autocomplete="off" value={p.words} oninput={(ev) => piece(n, { is: "words", words: ev.currentTarget.value })} />{@render place(n)}{@render out(n)}</div>
          {:else if p.is === "value"}
            {@const q = asked(p)}
            <div class="one"><Sources {e} {all} label={t("Value")} value={p.path} {extra} onpick={(path) => { const to = value(path); if (to) piece(n, { ...p, path: to }); }} />{@render out(n)}</div>
            {#if q}<label class="small">{t("The question")}<input class="in" maxlength="80" autocomplete="off" value={q.label} oninput={(ev) => { const label = ev.currentTarget.value; e.change((task) => { const x = task.inputs?.find((i) => i.key === q.key); if (x) x.label = label; }, "ask " + q.key); }} /></label>{/if}
            <div class="chips">{@render work(p.ops, (ops) => piece(n, { ...p, ops }), all.find((s) => s.path === p.path)?.label || p.path)}{@render place(n)}</div>
          {:else}
            <code>{p.text}</code><span class="quiet">{t("This part is written by hand. Change it in the text below.")}</span>
            <div class="chips">{@render place(n)}{@render out(n)}</div>
          {/if}
        </li>
      {/each}
    </ol>
    <div class="chips">
      <Sources {e} {all} label={t("Join with a value")} value="" empty={node.parts.length ? t("Join with a value") : t("Start with a value")} {extra} onpick={(path) => { const to = value(path); if (to) put({ is: "value", path: to, ops: [] }); }} />
      <Button size="small" onclick={() => put({ is: "words", words: "" })}>{node.parts.length ? t("Join with words") : t("Start with words")}</Button>
    </div>
    {#if node.parts.length > 1}
      <div class="chips"><span class="quiet">{t("All of it together")}</span>{@render work(node.ops, (ops) => node.is === "join" && set({ ...node, ops }), t("All of it together"))}</div>
    {/if}
  {:else if node.is === "list"}
    {#each node.items as item, n (n)}
      <div class="inner">
        <Node {e} node={item} {all} {ask} label={`${label} ${n + 1}`} set={(x) => node.is === "list" && set({ ...node, items: node.items.map((y, i) => (i === n ? x : y)) })} />
        <div><Button kind="quiet" size="small" onclick={() => node.is === "list" && set({ ...node, items: node.items.filter((_, i) => i !== n) })}>{t("Take out")}</Button></div>
      </div>
    {/each}
    <div><Button size="small" onclick={() => node.is === "list" && set({ ...node, items: [...node.items, join()] })}>{t("Add one more")}</Button></div>
  {:else}
    {#each node.entries as entry, n (n)}
      <div class="inner">
        <label class="small">{t("Name")}<input class="in" autocomplete="off" spellcheck="false" value={entry.name} oninput={(ev) => { const name = ev.currentTarget.value; if (node.is === "map") set({ ...node, entries: node.entries.map((y, i) => (i === n ? { ...y, name } : y)) }); }} /></label>
        <Node {e} node={entry.value} {all} {ask} label={entry.name || label} set={(value) => node.is === "map" && set({ ...node, entries: node.entries.map((y, i) => (i === n ? { ...y, value } : y)) })} />
        <div><Button kind="quiet" size="small" onclick={() => node.is === "map" && set({ ...node, entries: node.entries.filter((_, i) => i !== n) })}>{t("Take out")}</Button></div>
      </div>
    {/each}
    <div><Button size="small" onclick={() => node.is === "map" && set({ ...node, entries: [...node.entries, { name: "", value: join() }] })}>{t("Add one more")}</Button></div>
  {/if}
</div>

<style>
  .node,ol,li,.inner{display:flex;flex-direction:column;gap:7px;min-width:0}
  ol{gap:12px;margin:0;padding:0;list-style:none}
  li:not(:last-child){padding-bottom:12px;border-bottom:1px solid var(--ln)}
  .one{display:flex;align-items:center;gap:4px}
  .one > :global(:is(select,input)){flex:1 1 auto;width:auto;min-width:0}
  .one > :global(button){flex:none}
  .chips{display:flex;flex-wrap:wrap;align-items:center;gap:6px}
  ol:not(:empty) + .chips{margin-top:3px}
  .chips > :global(select){width:auto;max-width:200px}
  .chips > .more{max-width:130px;height:var(--ctl-s);min-height:var(--ctl-s);padding-block:2px;color:var(--t2)}
  .kind{width:auto;max-width:240px;align-self:flex-start}
  .inner{padding-left:12px;border-left:1px solid var(--ln2)}
  .small{display:flex;align-items:center;gap:8px;color:var(--t2);font-size:var(--f-2)}
  .small .in{flex:1 1 auto;min-width:0}
  .small .n{flex:none;width:64px}
  code{overflow-wrap:anywhere;font-family:var(--mono);font-size:var(--f-2)}
</style>
