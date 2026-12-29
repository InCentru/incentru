<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import Icon from "./Icon.svelte";
  /** now is the step the person is at, from 0. */
  let { steps, now }: { steps: string[]; now: number } = $props();
</script>

<ol class="steps">
  {#each steps as step, i (step)}
    <li class:done={i < now} class:now={i === now} aria-current={i === now ? "step" : undefined}>
      <span class="number" aria-hidden="true">{#if i < now}<Icon name="done" />{:else}{i + 1}{/if}</span>
      <span>{step}{#if i < now}<span class="sr"> {t("(done)")}</span>{/if}</span>
    </li>
  {/each}
</ol>

<style>
  .steps{display:flex;flex-wrap:wrap;gap:6px 18px}
  li{display:flex;align-items:center;gap:7px;color:var(--t2)}
  .number{display:grid;place-items:center;width:20px;height:20px;border-radius:50%;background:var(--btn);font-size:var(--f-2);font-weight:500}
  .number :global(path){stroke-dasharray:24;animation:ic-draw .26s ease-out both}
  .now{color:var(--t1);font-weight:500}
  .now .number{background:var(--sel);color:var(--acl)}
</style>
