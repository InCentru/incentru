<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { doing, line } from "../lib/doing.svelte";
  import { t } from "../lib/i18n";
  import { app, openSide } from "../lib/store.svelte";
  import Slab from "./Slab.svelte";

  /** What incentru is doing, at the foot of the menu. It opens the pane that tells more. */
  const now = $derived(doing.view && line(doing.view));
  const open = $derived(app.side?.kind === "doing");
  const flip = () => (open ? (app.side = null) : openSide({ kind: "doing", id: "now", title: t("What incentru is doing") }));
</script>

{#if now}
  <!-- The number is a description: a screen reader says it on request, and not each new one. -->
  <button type="button" class={["doing", open && "on"]} aria-expanded={open} aria-label={t("What incentru is doing: {what}", { what: now.what })}
    aria-describedby={now.far ? "doing-far" : undefined} title={[now.what, now.far].filter(Boolean).join(", ")} onclick={flip}>
    <Slab state={now.runs ? "run" : "dim"} />
    <span class="words"><span class="what">{now.what}</span>{#if now.far}<span class="far" id="doing-far">{now.far}</span>{/if}</span>
  </button>
{/if}

<style>
  .doing{flex:none;display:flex;align-items:center;gap:8px;width:100%;min-height:var(--ctl);margin-bottom:6px;padding:6px 8px 6px 6px;border:0;border-radius:var(--r);background:none;color:var(--t1);font:inherit;text-align:left;cursor:pointer;transition:background var(--fast)}
  .doing:hover{background:var(--hov)}
  .doing.on{background:var(--btn)}
  .words{min-width:0;display:flex;flex-direction:column;line-height:1.35}
  .what{overflow:hidden;font-weight:500;font-size:12.5px;text-overflow:ellipsis;white-space:nowrap}
  .far{overflow:hidden;color:var(--t3);font-size:var(--f-2);font-variant-numeric:tabular-nums;text-overflow:ellipsis;white-space:nowrap}
  @media (max-width:1140px) and (min-width:641px){
    .doing{justify-content:center;padding:6px 0}
    .words{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}
  }
  /* On a phone it is a line of its own, right above the menu. */
  @media (max-width:640px){
    .doing,.doing.on{position:absolute;left:0;right:0;bottom:100%;height:var(--doing);min-height:0;margin:0;padding:0 14px;border-top:1px solid var(--ln);border-radius:0;background:var(--side)}
    .words{flex-direction:row;align-items:baseline;gap:8px;flex:1}
    .what{flex:0 1 auto}
    .far{flex:1 1 0;min-width:45%}
  }
</style>
