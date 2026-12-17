<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import type { FindItem } from "../lib/types";
  import { number } from "../lib/things";
  import { when } from "../lib/when";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import Initials from "./Initials.svelte";
  /**
   * People, groups and things, each a link to its own page. count is how many there are, those
   * not in items included. With onall, only the first few show until the person asks for all.
   */
  let { items, count = items.length, systems = false, onall }: {
    items: FindItem[];
    count?: number;
    /** Names the system on each thing. */
    systems?: boolean;
    onall?: () => void;
  } = $props();

  const FEW = 5;
  let open = $state(false);
  const shown = $derived(onall && !open ? items.slice(0, FEW) : items);
  const left = $derived(count - shown.length);
  function all() {
    open = true;
    onall?.();
  }
</script>

<div class="list">
  <ul>
    {#each shown as item, i (i)}
      <li>
        {#if item.kind === "person"}
          <a class="person" href={to("person", item.id)}>
            <Initials name={item.title} />
            <span class="what"><strong>{item.title}</strong>{#if item.detail}<span>{item.detail}</span>{/if}</span>
            <span class="tags">{#each item.systems || [] as system (system)}<span>{system}</span>{/each}</span>
          </a>
        {:else}
          <a href={to("thing", item.ref)}>
            {#if number(item)}<span class="number">{number(item)}</span>{/if}
            <span class="what"><strong>{item.title}</strong>{#if item.detail}<span>{item.detail}</span>{/if}</span>
            {#if systems && item.system}<span class="tags"><span>{item.system}</span></span>{/if}
            {#if item.state}<span class="state"><Dot state={item.open === undefined ? "none" : item.open ? "warn" : "ok"} />{item.state}</span>{/if}
            {#if item.updated}<span class="when">{when(item.updated)}</span>{/if}
          </a>
        {/if}
      </li>
    {/each}
  </ul>
  {#if left > 0}
    {#if onall && !open}
      <Button onclick={all}>{t("Show all {n}", { n: count })}</Button>
    {:else}
      <p>{tn(left, "and {n} more", "and {n} more")}</p>
    {/if}
  {/if}
</div>

<style>
  .list{display:flex;flex-direction:column;align-items:flex-start;gap:12px}
  ul{width:100%;border:1px solid var(--border);border-radius:16px;overflow:hidden}
  li + li{border-top:1px solid var(--border)}
  a{display:flex;flex-wrap:wrap;align-items:center;gap:6px 18px;min-height:64px;padding:12px 20px;background:var(--surface);color:var(--text);text-decoration:none}
  a:hover{background:var(--tile-over)}
  a:focus-visible{outline-offset:-2px}
  .what{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:2px;overflow-wrap:anywhere}
  .what strong{font-weight:500}
  .what span,.state,.when,.number,p{color:var(--text-2);font-size:14px}
  .number{min-width:56px;font-family:var(--mono)}
  .state{display:flex;align-items:center;gap:8px;min-width:110px}
  .when{min-width:110px;text-align:right}
  .tags{display:flex;flex-wrap:wrap;gap:6px}
  .tags span{padding:5px 10px;border-radius:8px;background:var(--tile);font-size:13px}
  @media (max-width:640px){
    a{padding:12px 16px}
    .what{flex-basis:100%}
    .person .what{flex-basis:calc(100% - 80px)}
    .number{order:1}
    .tags{order:2}
    .state,.when{order:3}
    .number,.state,.when{min-width:0}
    .when{text-align:left}
  }
</style>
