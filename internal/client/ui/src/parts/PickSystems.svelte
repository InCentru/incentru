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
  .pick{display:flex;flex-direction:column;gap:8px}
  .bar{display:flex;flex-wrap:wrap;gap:8px}
  .bar input{flex:1 1 220px;min-width:0;max-width:420px}
  .clients{display:flex;flex-wrap:wrap;gap:4px 16px;margin:0;padding:0;border:0}
  .clients legend{margin-bottom:4px;font-weight:500}
  label{display:flex;align-items:center;gap:8px;min-height:var(--ctl-s);cursor:pointer;overflow-wrap:anywhere}
  ul{display:grid;gap:0 16px;grid-template-columns:repeat(auto-fill,minmax(min(220px,100%),1fr));max-height:360px;overflow-y:auto}
  label span{min-width:0}
</style>
