<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** The steps of an AI session, oldest first. ai shows the stand-ins the AI tool saw. */
  import { t, tn } from "../lib/i18n";
  import { hour } from "../places/entries";
  import type { StepRow } from "../places/sessionSteps";
  import Button from "./Button.svelte";
  import Slab from "./Slab.svelte";
  import Value from "./Value.svelte";

  let { rows, more = 0, ai = false, oncall }: { rows: StepRow[]; more?: number; ai?: boolean; /** Opens a call in the details, while they are kept. */ oncall?: (n: number) => void } = $props();
</script>

<ol class="steplist">
  {#each rows as r (r.key)}
    <li>
      <Slab state={r.slab} />
      {#if r.small}
        <span class="what sub">{[r.name, r.line].filter(Boolean).join(" · ")}</span>
      {:else}
        <span class="what">
          <span class="name">{r.name}</span>
          {#if r.line}<span class="sub">{r.line}</span>{/if}
          {#if r.about.length}
            <ul class="about">
              {#each r.about as a (a.token)}<li><Value real={a.value} standin={a.token} {ai} /></li>{/each}
            </ul>
          {/if}
          {#if r.action || (oncall && r.call)}
            <span class="links">
              {#if r.action}<Button size="small" href={r.action.href}>{r.action.label}</Button>{/if}
              {#if oncall && r.call}<Button size="small" kind="quiet" onclick={() => oncall(r.call!)}>{t("In detail")}</Button>{/if}
            </span>
          {/if}
        </span>
      {/if}
      <time class="sub" datetime={r.at}>{hour(r.at)}</time>
    </li>
  {/each}
</ol>
{#if more}<p class="quiet">{tn(more, "{n} more step was only counted.", "{n} more steps were only counted.")}</p>{/if}

<style>
  .steplist{max-width:640px}
  .what{display:flex;flex-direction:column;min-width:0;overflow-wrap:anywhere}
  .name{font-weight:500}
  .about{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,190px),1fr));gap:0 12px;margin-top:6px;border-top:1px solid var(--ln)}
  .about li{min-width:0;padding:5px 0;border-bottom:1px solid var(--ln);overflow-wrap:anywhere}
  .links{display:flex;flex-wrap:wrap;gap:6px;margin-top:5px}
</style>
