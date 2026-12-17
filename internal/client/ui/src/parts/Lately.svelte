<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { Noticed } from "../lib/types";
  import { names, when } from "../lib/when";
  import Section from "./Section.svelte";
  /** The changes noticed in the systems, newest first. */
  let { noticed }: { noticed: Noticed[] } = $props();
</script>

<Section id="lately" title={t("What happened lately")}>
  {#if noticed.length}
    <ul>
      {#each noticed as change (change.id)}
        <li>
          <span class="what">
            {change.words}
            {#if change.added?.length}<span>{t("Added: {names}", { names: names(change.added) })}</span>{/if}
            {#if change.removed?.length}<span>{t("Removed: {names}", { names: names(change.removed) })}</span>{/if}
          </span>
          <span class="when">{when(change.time)}</span>
        </li>
      {/each}
    </ul>
  {:else}
    <p>{t("No changes noticed here.")}</p>
  {/if}
</Section>

<style>
  ul{border:1px solid var(--border);border-radius:16px;overflow:hidden}
  li{display:flex;flex-wrap:wrap;justify-content:space-between;gap:6px 16px;padding:14px 20px;background:var(--surface);font-size:15px}
  li + li{border-top:1px solid var(--border)}
  .what{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:2px;overflow-wrap:anywhere}
  .what span,.when,p{color:var(--text-2)}
  .what span,.when{font-size:14px}
  p{font-size:15px}
</style>
