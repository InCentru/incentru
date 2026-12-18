<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { setPicked } from "../lib/picked";
  import { to } from "../lib/router";
  import type { FindItem } from "../lib/types";
  import type { Fit } from "../places/fits";
  import Button from "./Button.svelte";

  /**
   * The tasks that fit a person or a thing. Each opens the task with item filled in. The first
   * is the primary one; past FEW, the rest wait behind "More tasks".
   */
  let { fits, item }: { fits: Fit[]; item: FindItem } = $props();
  const FEW = 6;
  let all = $state(false);
  const shown = $derived(all ? fits : fits.slice(0, FEW));
</script>

{#if fits.length}
  <nav class="tasks" aria-label={t("Tasks")}>
    {#each shown as task, i (task.id)}
      <Button kind={i === 0 ? "primary" : "secondary"} href={to("task", task.id)} onclick={() => setPicked(task.id, item)}>{task.label}</Button>
    {/each}
    {#if fits.length > FEW && !all}
      <Button kind="quiet" onclick={() => (all = true)}>{t("More tasks")}</Button>
    {/if}
  </nav>
{/if}

<style>
  .tasks{display:flex;flex-wrap:wrap;gap:12px}
</style>
