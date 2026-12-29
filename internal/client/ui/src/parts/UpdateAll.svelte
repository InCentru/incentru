<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { t, tn } from "../lib/i18n";
  import { overview } from "../lib/store.svelte";
  import { closeRun, goesOn, newerWords, progress, showsRun, summary, updateEverything, updates } from "../lib/updateall.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import NeedsNewer from "./NeedsNewer.svelte";

  /**
   * One line that says how many integrations have a newer version, with the button that updates them
   * all. It then says where that is, and what came of it. With nothing to update there is no line.
   * With connected it counts only the integrations of connected systems.
   */
  let { connected = false }: { connected?: boolean } = $props();
  onMount(() => showsRun());

  const now = $derived(updates());
  const run = $derived(now.run);
  const busy = $derived(goesOn(run));
  const used = $derived(now.offers.filter((o) => o.systems?.length));
  const listed = $derived(connected ? used : now.offers);
  const others = $derived(now.offers.length - used.length);
  // While it goes on, those updated keep their place among the rest.
  const rows = $derived(
    run.state === "done" ? run.done
      : busy ? [...run.done, ...now.offers.filter((o) => ![...run.done, ...run.failed].some((d) => d.key === o.key))].sort((a, b) => a.name.localeCompare(b.name))
        : listed,
  );
</script>

{#snippet stay()}
  {#if now.stays.length}
    <p class="head">{t("These stay as they are")}</p>
    <ul class="which">
      {#each now.stays as s (s.key)}
        <li>
          <span class="name">{s.name}</span>
          {#if s.why === "needs_newer"}<NeedsNewer more="#settings/update" />
          {:else if s.why === "chosen"}<span class="sub">{t("Version {version} was chosen by its number, so it stays. {newer} is available.", { version: s.version, newer: s.newer || "" })}{#if s.reason}{" " + t("Its maker withdrew it: {reason}", { reason: s.reason })}{/if}</span>
          {:else}<span class="sub">{t("Its maker withdrew version {version}, and there is no newer one: {reason}", { version: s.version, reason: s.reason || "" })}</span>{/if}
        </li>
      {/each}
    </ul>
  {/if}
{/snippet}

{#if run.state || listed.length}
  <section class="all" aria-label={t("Newer versions of integrations")}>
    <div class="line">
      <div class="says" role="status">
        <p class="what">{busy ? progress(run) : run.state ? summary(run) : connected ? tn(listed.length, "{n} integration your systems use has a newer version", "{n} integrations your systems use have a newer version") : newerWords(listed.length)}</p>
        {#if busy}
          <p class="sub">{t("You can go on using incentru.")}</p>
        {:else if run.done.length && overview()?.ai_connected}
          <p class="sub">{t("AI tools that are open see the change after they restart.")}</p>
        {/if}
      </div>
      {#if busy}
        <progress max={run.of || 1} value={run.state === "testing" ? run.of || 1 : Math.max(0, (run.at || 1) - 1)} aria-hidden="true"></progress>
      {:else if run.state}
        {#if run.problem}<Button onclick={() => updateEverything()}>{t("Try again")}</Button>{/if}
        <Button kind="quiet" onclick={closeRun}>{t("Close")}</Button>
      {:else}
        <Button onclick={() => updateEverything()}>{t("Update everything")}</Button>
      {/if}
    </div>
    {#if run.problem && run.done.length}<ErrorBox text={run.problem} />{/if}
    {#if run.failed.length}
      <ul class="failed" aria-label={t("Not updated")}>
        {#each run.failed as f (f.key)}
          <li>
            <span class="words"><span class="name">{f.name}</span><span class="bad">{f.message}</span></span>
            {#if !busy}<Button size="small" label={t("Try {name} again", { name: f.name })} onclick={() => updateEverything(f.key)}>{t("Try again")}</Button>{/if}
          </li>
        {/each}
      </ul>
    {/if}
    {#if run.state === "done" && run.broken.length}
      <p class="bad">{tn(run.broken.length, "This system doesn't answer as expected now: {names}.", "These systems don't answer as expected now: {names}.", { names: run.broken.join(", ") })} <a href="#systems">{t("See Systems")}</a></p>
    {/if}
    {#if run.state === "done"}{@render stay()}{/if}
    {#if rows.length}
      <details class="fold">
        <summary>{t("See which")}</summary>
        <ul class="which">
          {#each rows as o (o.key)}
            {@const to = run.done.find((d) => d.key === o.key)?.to}
            <li><span class="name">{o.name}</span><span class="sub">{to ? t("Updated to version {version}.", { version: to }) : t("Version {from} now, {to} available", { from: o.from, to: o.to })}</span></li>
          {/each}
        </ul>
        {#if connected && !run.state && others > 0}<p class="sub">{tn(others, "“Update everything” also updates {n} integration that no system uses yet.", "“Update everything” also updates {n} integrations that no system uses yet.")}</p>{/if}
        {#if !run.state}{@render stay()}{/if}
      </details>
    {/if}
  </section>
{/if}

<style>
  .all{display:flex;flex-direction:column;gap:6px;padding:10px 14px;border:1px solid var(--ln);border-radius:var(--r);animation:ic-in var(--in) var(--ease) both}
  .line{display:flex;flex-wrap:wrap;align-items:center;gap:6px 12px}
  .says{flex:1 1 240px;min-width:0}
  .what,.name{font-weight:500}
  .bad{color:var(--ba);overflow-wrap:anywhere}
  progress{flex:0 1 160px;height:6px}
  .failed li{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px 12px;padding:6px 0;border-top:1px solid var(--ln)}
  .words{flex:1 1 240px;min-width:0;display:flex;flex-direction:column}
  .which{display:flex;flex-direction:column;gap:4px;padding:2px 0 6px}
  .which li{display:flex;flex-wrap:wrap;align-items:baseline;gap:2px 12px}
  .which .name{flex:0 1 200px;min-width:0}
  .head{padding-top:4px;color:var(--t2)}
</style>
