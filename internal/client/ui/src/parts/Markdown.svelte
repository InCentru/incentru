<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import type { Block, Inline, Item } from "../lib/markdown";
  import { fillWith, rich, type Lookup } from "../lib/sessions";

  /** The blocks of a Markdown text. With look, each placeholder shows its real value. */
  let { blocks, look }: { blocks: Block[]; look?: Lookup } = $props();

  let copied = $state("");
  const words = (s: string) => (look ? rich(look, s) : [s]);
  const code = (s: string) => (look ? fillWith(look, s) : s);
  async function copy(text: string) {
    if (await copyText(text)) {
      copied = text;
      setTimeout(() => (copied = ""), 1500);
    }
  }
</script>

{#snippet pieces(list: ReturnType<typeof words>)}
  {#each list as p, i (i)}{#if typeof p === "string"}{p}{:else if p.k === "real"}<span class="rv" title={p.title}>{p.text}</span><span class="ph">{p.ph}</span>{:else if "text" in p}{p.text}{/if}{/each}
{/snippet}

{#snippet inl(list: Inline[])}
  {#each list as n, i (i)}
    {#if n.k === "text"}{@render pieces(words(n.text))}
    {:else if n.k === "code"}<code class="md-code">{code(n.text)}</code>
    {:else if n.k === "strong"}<strong>{@render inl(n.kids)}</strong>
    {:else if n.k === "em"}<em>{@render inl(n.kids)}</em>
    {:else if n.k === "del"}<s>{@render inl(n.kids)}</s>
    {:else if n.k === "link"}<a href={code(n.href)} target="_blank" rel="noopener noreferrer">{@render inl(n.kids)}</a>
    {/if}
  {/each}
{/snippet}

{#snippet items(list: Item[])}
        {#each list as it, ii (ii)}
          <li class:task={it.checked !== undefined}>
            {#if it.checked !== undefined}<input type="checkbox" checked={it.checked} disabled />{/if}
            {#if it.inline}{@render inl(it.inline)}{:else if it.blocks}{@render blk(it.blocks)}{/if}
          </li>
        {/each}
      {/snippet}

{#snippet blk(list: Block[])}
  {#each list as b, i (i)}
    {#if b.k === "p"}<p>{@render inl(b.kids)}</p>
    {:else if b.k === "h" && b.level <= 1}<h3 class="h h1">{@render inl(b.kids)}</h3>
    {:else if b.k === "h" && b.level === 2}<h4 class="h h2">{@render inl(b.kids)}</h4>
    {:else if b.k === "h" && b.level === 3}<h5 class="h h3">{@render inl(b.kids)}</h5>
    {:else if b.k === "h"}<h6 class={"h h" + b.level}>{@render inl(b.kids)}</h6>
    {:else if b.k === "hr"}<hr />
    {:else if b.k === "quote"}<blockquote>{@render blk(b.kids)}</blockquote>
    {:else if b.k === "code"}
      <div class="pre">
        <div class="top">
          <span>{b.lang || t("text")}</span>
          <button type="button" onclick={() => copy(code(b.text))}>{copied === code(b.text) ? t("Copied") : t("Copy")}</button>
        </div>
        <pre><code>{code(b.text)}</code></pre>
      </div>
    {:else if b.k === "table"}
      <div class="table">
        <table>
          <thead><tr>{#each b.head as c, ci (ci)}<th style:text-align={b.align[ci] || null}>{@render inl(c)}</th>{/each}</tr></thead>
          <tbody>
            {#each b.rows as r, ri (ri)}<tr>{#each r as c, ci (ci)}<td style:text-align={b.align[ci] || null}>{@render inl(c)}</td>{/each}</tr>{/each}
          </tbody>
        </table>
      </div>
    {:else}
      {#if b.ordered}<ol class="list" start={b.start !== 1 ? b.start : null}>{@render items(b.items)}</ol>
      {:else}<ul class="list">{@render items(b.items)}</ul>{/if}
    {/if}
  {/each}
{/snippet}

<div class="md">{@render blk(blocks)}</div>

<style>
  .md{display:flex;flex-direction:column;gap:10px;min-width:0;overflow-wrap:anywhere}
  .md :global(p),.md :global(li){white-space:pre-line}
  .h{font-weight:600;line-height:1.3}
  .h1{font-size:19px}
  .h2{font-size:17px}
  .h3,.h4,.h5,.h6{font-size:15px}
  hr{width:100%;border:0;border-top:1px solid var(--border)}
  blockquote{display:flex;flex-direction:column;gap:8px;margin:0;padding-left:14px;border-left:3px solid var(--border-strong);color:var(--text-2)}
  a{text-underline-offset:3px}
  code.md-code{padding:1px 5px;border-radius:6px;background:var(--surface-2);font-family:var(--mono);font-size:.9em}
  .pre{border:1px solid var(--border);border-radius:10px;background:var(--surface-2);overflow:hidden}
  .top{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:4px 6px 4px 12px;border-bottom:1px solid var(--border);color:var(--text-2);font-size:13px}
  .top button{min-height:32px;padding:0 10px;border:0;border-radius:8px;background:transparent;color:var(--text-2);cursor:pointer}
  .top button:hover{background:var(--surface);color:var(--text)}
  pre{margin:0;padding:10px 12px;overflow-x:auto;font-family:var(--mono);font-size:13.5px;line-height:1.5}
  .table{overflow-x:auto}
  table{border-collapse:collapse;font-size:15px}
  th,td{padding:6px 12px;border:1px solid var(--border);text-align:left;vertical-align:top}
  th{background:var(--surface-2);font-weight:600}
  .list{display:flex;flex-direction:column;gap:4px;padding-left:22px}
  ul.list{list-style:disc}
  ol.list{list-style:decimal}
  .list li{padding-left:2px}
  li.task{list-style:none;margin-left:-22px;display:flex;gap:8px;align-items:baseline}
  li.task input{width:16px;height:16px}
  .rv{font-weight:500}
  .ph{margin-left:6px;color:var(--text-2);font-family:var(--mono);font-size:.82em}
  :global(.no-ph) .ph{display:none}
</style>
