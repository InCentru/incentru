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
      <span class="number" aria-hidden="true">{#if i < now}<Icon name="done" size={16} />{:else}{i + 1}{/if}</span>
      <span>{step}{#if i < now}<span class="sr"> {t("(done)")}</span>{/if}</span>
    </li>
  {/each}
</ol>

<style>
  .steps{display:flex;flex-wrap:wrap;gap:12px 28px}
  li{display:flex;align-items:center;gap:10px;color:var(--text-2);font-size:15px}
  .number{display:grid;place-items:center;width:32px;height:32px;border:1px solid var(--border-strong);border-radius:50%;font-weight:600}
  .done .number{border-color:var(--surface-2);background:var(--surface-2);color:var(--ok)}
  .now{color:var(--text);font-weight:600}
  .now .number{border-color:var(--primary);background:var(--primary);color:var(--on-primary)}
</style>
