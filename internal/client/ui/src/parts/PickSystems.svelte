<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import type { Customer } from "../lib/types";
  import Button from "./Button.svelte";

  /** Many systems to tick: with a search, all or none, and all of one client's at once. */
  let { systems, on = $bindable(), clients, of }: {
    systems: string[];
    /** Whether each system is ticked, by its name. */
    on: Record<string, boolean>;
    clients: Customer[];
    /** The id of the client a system is under. */
    of: (system: string) => string | undefined;
  } = $props();

  let text = $state("");
  const low = (s: string) => s.toLocaleLowerCase();
  const found = $derived(systems.filter((s) => low(s).includes(low(text.trim())) || low(clients.find((c) => c.id === of(s))?.name || "").includes(low(text.trim()))));
  const ticked = $derived(systems.filter((s) => on[s]).length);
  const theirs = $derived(clients.map((c) => ({ client: c, systems: systems.filter((s) => of(s) === c.id) })).filter((c) => c.systems.length));
  const set = (names: string[], v: boolean) => {
    for (const s of names) on[s] = v;
  };
</script>

<div class="pick">
  <div class="bar">
    <input class="in" type="search" bind:value={text} placeholder={t("Search systems")} aria-label={t("Search systems")} autocomplete="off" spellcheck="false" />
    <div class="buttons">
      <Button onclick={() => set(found, true)}>{t("All")}</Button>
      <Button onclick={() => set(found, false)}>{t("None")}</Button>
    </div>
  </div>
  {#if theirs.length}
    <fieldset class="clients">
      <legend>{t("Clients")}</legend>
      {#each theirs as c (c.client.id)}
        {@const n = c.systems.filter((s) => on[s]).length}
        <label><input type="checkbox" checked={n === c.systems.length} indeterminate={n > 0 && n < c.systems.length} onchange={(e) => set(c.systems, e.currentTarget.checked)} />{c.client.name}</label>
      {/each}
    </fieldset>
  {/if}
  <p class="quiet" role="status">{tn(ticked, "{n} system ticked", "{n} systems ticked")}</p>
  <ul>
    {#each found as s (s)}
      <li><label><input type="checkbox" bind:checked={on[s]} /><span>{s}</span></label></li>
    {:else}
      <li class="quiet">{t("No system has these words.")}</li>
    {/each}
  </ul>
</div>

<style>
  .pick{display:flex;flex-direction:column;gap:16px}
  .bar{display:flex;flex-wrap:wrap;gap:12px}
  .bar input{flex:1 1 240px;min-width:0}
  .clients{display:flex;flex-wrap:wrap;gap:4px 24px;margin:0;padding:0;border:0}
  .clients legend{margin-bottom:4px;font-size:16px;font-weight:500}
  label{display:flex;align-items:center;gap:12px;min-height:44px;font-size:16px;cursor:pointer;overflow-wrap:anywhere}
  ul{display:grid;gap:0 24px;grid-template-columns:repeat(auto-fill,minmax(min(260px,100%),1fr));max-height:420px;overflow-y:auto;padding:8px 20px;border:1px solid var(--border);border-radius:14px}
  li.quiet{padding:12px 0}
  label span{min-width:0}
</style>
