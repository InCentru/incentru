<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { ConnectorInfo } from "../lib/systemtypes";
  /** The steps to take in the system before it can be added, in order. */
  let { connector }: { connector: ConnectorInfo } = $props();
  const steps = $derived(connector.setup ?? []);
</script>

{#if steps.length}
  <section>
    <h3>{t("What to do in {system} first", { system: connector.name ?? connector.key })}</h3>
    <ol>
      {#each steps as step}
        <li>{step}</li>
      {/each}
    </ol>
  </section>
{/if}

<style>
  h3{margin:0 0 8px;font-size:16px;font-weight:600}
  ol{margin:0;padding-left:22px;display:grid;gap:6px;font-size:15px;line-height:1.5}
</style>
