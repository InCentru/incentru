<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { ActionSummary, FindItem } from "../lib/types";
  import { action } from "../places/actions";
  import ActionRows from "./ActionRows.svelte";

  /** What else the systems can do with a person or a thing, under each system. */
  let { actions, item }: { actions: ActionSummary[]; item: FindItem } = $props();
  const systems = $derived([...new Set(actions.map((a) => a.system))]);
  const of = (system: string) => actions.filter((a) => a.system === system).sort((a, b) => Number(a.changes) - Number(b.changes)).map(action);
</script>

{#if actions.length}
  <details>
    <summary>{t("More you can do")}</summary>
    <div class="inner">
      {#each systems as system (system)}
        <div class="system">
          {#if systems.length > 1}<h3>{system}</h3>{/if}
          <ActionRows items={of(system)} {item} />
        </div>
      {/each}
    </div>
  </details>
{/if}

<style>
  summary{width:fit-content;min-height:44px;padding:10px 0;color:var(--text-2);cursor:pointer}
  summary:hover{color:var(--text)}
  .inner{display:grid;gap:18px;grid-template-columns:repeat(auto-fit,minmax(min(340px,100%),1fr));align-items:start;padding-top:8px}
  .system{display:flex;flex-direction:column;gap:8px;min-width:0}
  h3{font-size:16px;font-weight:600;overflow-wrap:anywhere}
</style>
