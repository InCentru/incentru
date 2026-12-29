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
  <ul class="lines">
    {#each shown as item, i (i)}
      <li>
        {#if item.kind === "person"}
          <a class="person whole" href={to("person", item.id)}>
            <Initials name={item.title} />
            <span class="what"><strong>{item.title}</strong>{#if item.detail}<span>{item.detail}</span>{/if}</span>
            <span class="tags">{#each item.systems || [] as system (system)}<span>{system}</span>{/each}</span>
          </a>
        {:else}
          <a class="whole" href={to("thing", item.ref)}>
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
  .list{display:flex;flex-direction:column;gap:8px}
  .list :global(.button){align-self:flex-start}
  .what{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  .what strong{font-weight:500}
  .what span,.when,.number,.tags{color:var(--t3);font-size:var(--f-2)}
  .state,p{color:var(--t2)}
  .number{min-width:48px;font-family:var(--mono)}
  .state{display:flex;align-items:center;gap:7px;min-width:110px}
  .when{min-width:96px;text-align:right}
  .tags{display:flex;flex-wrap:wrap}
  .tags span + span::before{content:", ";white-space:pre}
  @media (max-width:640px){
    .what{flex-basis:100%}
    .person .what{flex-basis:calc(100% - 60px)}
    .number{order:1}
    .tags{order:2}
    .state,.when{order:3}
    .number,.state,.when{min-width:0}
    .when{text-align:left}
  }
</style>
