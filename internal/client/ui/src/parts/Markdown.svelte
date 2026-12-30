<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import Button from "./Button.svelte";
  import Value from "./Value.svelte";
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import type { Block, Inline, Item } from "../lib/markdown";
  import { fillWith, rich, type Lookup } from "../lib/sessions";

  /** The blocks of a Markdown text. With look, each placeholder shows its real value, or the stand-in with ai. */
  let { blocks, look, ai = false }: { blocks: Block[]; look?: Lookup; ai?: boolean } = $props();

  let copied = $state("");
  const words = (s: string) => (look ? rich(look, s) : [s]);
  const code = (s: string) => (look && !ai ? fillWith(look, s) : s);
  async function copy(text: string) {
    if (await copyText(text)) {
      copied = text;
      setTimeout(() => (copied = ""), 1500);
    }
  }
</script>

{#snippet pieces(list: ReturnType<typeof words>)}
  {#each list as p, i (i)}{#if typeof p === "string"}{p}{:else if p.k === "real"}<Value real={p.text} standin={p.ph} ai={ai} title={p.title} tight="always" />{:else if "text" in p}{p.text}{/if}{/each}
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
          <Button kind="quiet" size="small" onclick={() => copy(code(b.text))}>{copied === code(b.text) ? t("Copied") : t("Copy")}</Button>
        </div>
        <pre><code>{code(b.text)}</code></pre>
      </div>
    {:else if b.k === "table"}
      <div class="scroll">
        <table class="t small">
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
  .md{display:flex;flex-direction:column;gap:8px;min-width:0;overflow-wrap:anywhere}
  .md :global(p),.md :global(li){white-space:pre-line}
  .h{font-size:var(--f);font-weight:600}
  .h1{font-size:var(--f-t)}
  hr{width:100%;border:0;border-top:1px solid var(--ln)}
  blockquote{display:flex;flex-direction:column;gap:6px;padding-left:10px;border-left:2px solid var(--ln2);color:var(--t2)}
  code.md-code{padding:1px 4px;border-radius:var(--r-s);background:var(--btn)}
  .pre{border-radius:var(--r);background:var(--btn);overflow:hidden}
  .top{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:2px 2px 2px 10px;color:var(--t3);font-size:var(--f-2)}
  pre{padding:2px 10px 9px;overflow-x:auto;font-size:var(--f-2);line-height:1.6}
  .list{display:flex;flex-direction:column;gap:3px;padding-left:16px}
  ul.list{list-style:disc}
  ol.list{list-style:decimal}
  li.task{list-style:none;margin-left:-16px;display:flex;gap:6px;align-items:baseline}
</style>
