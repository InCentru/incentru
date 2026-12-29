<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The switch of a ready-made routine. It is one routine for all the systems it looks at, so it is
  // the same switch wherever it is shown.
  import { onMount } from "svelte";
  import { get, post, put } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { toast } from "../lib/store.svelte";
  import type { RoutineSummary } from "../lib/types";
  import Switch from "./Switch.svelte";

  let { ready, what, note }: { /** The routine's key. */ ready: string; what: string; note: string } = $props();

  let routine = $state.raw<RoutineSummary>();
  let on = $state(false);
  let busy = $state(true);

  onMount(async () => {
    try {
      routine = ((await get<RoutineSummary[] | null>("/api/routines")) || []).find((r) => r.ready === ready);
      on = !!routine?.on;
    } catch {
      /* the switch stays off; turning it on says what is wrong */
    }
    busy = false;
  });

  async function flip(want: boolean) {
    busy = true;
    try {
      routine = routine
        ? await put<RoutineSummary>(`/api/routines/${encodeURIComponent(routine.id)}/on`, { on: want })
        : await post<RoutineSummary>("/api/routines", { ready, inputs: {} });
    } catch (e) {
      toast((e as Error).message, true);
    }
    on = !!routine?.on;
    busy = false;
  }
</script>

<div class="ready">
  <div class="words">
    <span class="what">{what}</span>
    <span class="note">
      {note}
      {#if routine}<a href={to("routine", routine.id)}>{t("See its checks")}</a>{/if}
    </span>
  </div>
  <Switch label={what} bind:on disabled={busy} onchange={flip} />
</div>

<style>
  .ready{display:flex;align-items:center;justify-content:space-between;gap:14px;min-height:var(--row);padding:6px 0;border-block:1px solid var(--ln)}
  .words{display:flex;flex-direction:column;min-width:0}
  .what{font-weight:500}
  .note{font-size:var(--f-2);color:var(--t2)}
</style>
