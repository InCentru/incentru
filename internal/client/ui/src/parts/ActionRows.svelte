<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { yours } from "../lib/own";
  import { setPicked } from "../lib/picked";
  import { to } from "../lib/router";
  import type { FindItem } from "../lib/types";
  import type { Match } from "../places/actions";
  import Icon from "./Icon.svelte";

  /**
   * Things a person can do, each a link to its form. One that changes something while this
   * computer may only look is shown, but does not open.
   */
  let { items, systems = false, words = true, item }: {
    items: Match[];
    /** Names the system on each one. */
    systems?: boolean;
    /** Says in words whether each one looks or changes; leave it out under a heading that does. */
    words?: boolean;
    /** The person or thing to fill in. */
    item?: FindItem;
  } = $props();
  const kind = (m: Match) =>
    [m.blocked ? t("Turned off") : m.changes ? t("Changes something: waits for your OK") : t("Only looks"), m.expert ? t("For experts") : ""].filter(Boolean).join(" · ");
</script>

{#snippet row(m: Match)}
  <span class="icon"><Icon name={m.changes ? "edit" : "look"} /></span>
  <span class="what"><span>{m.title}</span>{#if words}<span class="note">{kind(m)}</span>{/if}{#if m.own}<span class="note">{yours()}</span>{/if}</span>
  {#if systems}<span class="tags">{#each m.systems as system (system)}<span>{system}</span>{/each}</span>{/if}
{/snippet}

<ul class="lines one">
  {#each items as m (m.id)}
    <li>
      {#if m.blocked}
        <span class="row whole off">{@render row(m)}</span>
      {:else}
        <a class="row whole" href={to("task", m.id)} onclick={() => item && setPicked(m.id, item)}>{@render row(m)}</a>
      {/if}
    </li>
  {/each}
</ul>

<style>
  .tags span + span::before{content:", ";white-space:pre}
  .off:hover{background:none}
  .row{color:var(--t1);text-decoration:none}
  .off,.off .icon{color:var(--t3);cursor:default}
  .icon{flex:none;display:grid;color:var(--t2)}
  .what{flex:1 1 200px;min-width:0;display:flex;flex-wrap:wrap;align-items:baseline;gap:0 10px;overflow-wrap:anywhere}
  .note{color:var(--t3);font-size:var(--f-2)}
  .tags{color:var(--t3);font-size:var(--f-2)}
</style>
