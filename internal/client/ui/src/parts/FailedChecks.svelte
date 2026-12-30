<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { TestResult } from "../lib/systemtypes";
  import { failed } from "../places/system";
  import Dot from "./Dot.svelte";
  /** The checks that failed on a system that answers, each with what to do about it. */
  let { result }: { result?: TestResult } = $props();
</script>

{#if failed(result).length}
  <ul>
    {#each failed(result) as c, i (i)}
      <li><Dot state="bad" />
        <div>
          <span>{c.title}{#if c.detail}<span class="note">{" · " + c.detail}</span>{/if}</span>
          {#if c.fix}<span class="note">{c.fix}</span>{/if}
        </div></li>
    {/each}
  </ul>
{/if}

<style>
  ul{display:flex;flex-direction:column;gap:5px}
  li{display:flex;align-items:baseline;gap:7px;overflow-wrap:anywhere}
  div{min-width:0;display:flex;flex-direction:column}
  .note{color:var(--t2)}
</style>
