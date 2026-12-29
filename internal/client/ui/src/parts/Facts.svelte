<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import Dot from "./Dot.svelte";
  /** Key facts, each with its label. */
  let { facts }: { facts: { label: string; value: string; dot?: "ok" | "warn" | "none" }[] } = $props();
</script>

{#if facts.length}
  <dl>
    {#each facts as fact, i (i)}
      <div>
        <dt>{fact.label}</dt>
        <dd>{#if fact.dot}<Dot state={fact.dot} />{/if}<span>{fact.value}</span></dd>
      </div>
    {/each}
  </dl>
{/if}

<style>
  dl{margin:0;display:flex;flex-direction:column;gap:7px}
  div{display:grid;grid-template-columns:minmax(0,130px) minmax(0,1fr);gap:10px}
  dt{color:var(--t3);overflow-wrap:anywhere}
  dd{margin:0;display:flex;align-items:baseline;gap:7px;min-width:0}
  dd span:last-child{min-width:0;overflow-wrap:anywhere}
</style>
