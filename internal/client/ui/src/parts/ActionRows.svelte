<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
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
  <span class="icon"><Icon name={m.changes ? "edit" : "look"} size={20} /></span>
  <span class="what"><span>{m.title}</span>{#if words}<span class="note">{kind(m)}</span>{/if}</span>
  {#if systems}<span class="tags">{#each m.systems as system (system)}<span>{system}</span>{/each}</span>{/if}
{/snippet}

<ul>
  {#each items as m (m.id)}
    <li>
      {#if m.blocked}
        <span class="row off">{@render row(m)}</span>
      {:else}
        <a class="row" href={to("task", m.id)} onclick={() => item && setPicked(m.id, item)}>{@render row(m)}</a>
      {/if}
    </li>
  {/each}
</ul>

<style>
  ul{list-style:none;width:100%;border:1px solid var(--border);border-radius:16px;background:var(--surface);overflow:hidden}
  li + li{border-top:1px solid var(--border)}
  .row{display:flex;align-items:center;gap:14px;min-height:56px;padding:10px 20px;color:var(--text);text-decoration:none}
  a.row:hover{background:var(--tile-over)}
  a.row:focus-visible{outline-offset:-2px}
  .off,.off .icon{color:var(--text-2)}
  .icon{flex:none;display:grid;color:var(--text-2)}
  .what{flex:1 1 200px;min-width:0;display:flex;flex-direction:column;gap:2px;overflow-wrap:anywhere}
  .note{color:var(--text-2);font-size:14px}
  .tags{display:flex;flex-wrap:wrap;justify-content:flex-end;gap:6px}
  .tags span{padding:5px 10px;border-radius:8px;background:var(--tile);font-size:13px}
  @media (max-width:640px){.row{flex-wrap:wrap;padding:10px 16px}.tags{padding-left:34px}}
</style>
