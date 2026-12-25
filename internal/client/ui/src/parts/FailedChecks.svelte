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
  ul{list-style:none;margin:0;padding:0;display:flex;flex-direction:column;gap:8px}
  li{display:flex;align-items:baseline;gap:10px;font-size:15px;line-height:1.45;color:var(--text);overflow-wrap:anywhere}
  div{min-width:0;display:flex;flex-direction:column;gap:2px}
  .note{color:var(--text-2)}
</style>
