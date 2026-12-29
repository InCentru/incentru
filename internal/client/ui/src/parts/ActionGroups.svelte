<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { ActionSummary, KindCount } from "../lib/types";
  import { action, grouped, matching } from "../places/actions";
  import ActionRows from "./ActionRows.svelte";

  /** Everything one system can do: what it is about, and there what only looks and what changes. */
  let { name, actions, kinds }: { name: string; actions: ActionSummary[]; kinds?: KindCount[] } = $props();

  const MANY = 8; // more than this, and a field narrows them down
  let text = $state("");
  const everyday = $derived(actions.filter((a) => !a.expert));
  const searching = $derived(text.trim().length > 1);
  const shown = $derived.by(() => {
    if (!searching) return actions;
    const ids = new Set(matching([], actions, text).found.map((m) => m.id));
    return actions.filter((a) => ids.has(a.id));
  });
  const groups = $derived(grouped(shown.filter((a) => !a.expert), kinds));
  const expert = $derived(shown.filter((a) => a.expert));
  const locked = $derived(actions.some((a) => a.blocked));
</script>

{#if locked}
  <p class="note">{t("This computer may only look, so what changes something is turned off.")} <a href="#safety">{t("Change this in Safety")}</a></p>
{/if}
{#if everyday.length > MANY}
  <input class="in" type="search" autocomplete="off" spellcheck="false" bind:value={text}
    placeholder={t("Look for something to do, such as “list”")} aria-label={t("Look through what you can do here")} />
{/if}

{#each groups as g (g.key)}
  <div class="group">
    <h3>{g.title}</h3>
    <div class="sides">
      {#if g.look.length}
        <div class="side">
          <h4>{t("Look")}</h4>
          <ActionRows items={g.look.map(action)} words={false} />
        </div>
      {/if}
      {#if g.change.length}
        <div class="side">
          <h4>{t("Change")}{#if !locked}<span class="note">{"\u00a0· "}{t("Waits for your OK")}</span>{/if}</h4>
          <ActionRows items={g.change.map(action)} words={false} />
        </div>
      {/if}
    </div>
  </div>
{:else}
  {#if !everyday.length}
    <p class="note">{t("Everything {name} can do asks for something only a specialist knows, such as a query or an address.", { name })}</p>
  {/if}
{/each}
{#if searching && !shown.length}<p class="note" role="status">{t("Nothing here is called that. Try another word.")}</p>{/if}

{#if expert.length}
  <details class="fold" open={searching}>
    <summary>{t("For experts")}</summary>
    <div class="inner"><ActionRows items={expert.map((a) => ({ ...action(a), expert: false }))} /></div>
  </details>
{/if}

<style>
  .note{color:var(--t2);font-size:var(--f-2);font-weight:400}
  .in{max-width:360px}
  .group{display:flex;flex-direction:column;gap:5px}
  .group + .group{margin-top:10px}
  h3{overflow-wrap:anywhere}
  h4{color:var(--t3);font-size:var(--f-2);font-weight:400}
  .sides{display:grid;gap:10px 40px;grid-template-columns:repeat(auto-fit,minmax(min(340px,100%),1fr));align-items:start}
  .side{display:flex;flex-direction:column;gap:3px;min-width:0}
</style>
