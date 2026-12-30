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
  <details class="fold">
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
  .inner{display:grid;gap:16px;padding-top:6px}
  .system{display:flex;flex-direction:column;gap:6px;min-width:0}
  h3{font-weight:600;overflow-wrap:anywhere}
</style>
