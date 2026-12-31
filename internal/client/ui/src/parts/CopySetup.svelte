<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Copies this computer's systems, tasks and routines to a paired server, in one step.
  import { post } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { view } from "../lib/store.svelte";
  import type { PairedServer } from "../lib/target.svelte";
  import type { CopiedSetup, MySetup } from "../lib/types";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Wait from "./Wait.svelte";

  let { server, mine, onclose, oncopied }: { server: PairedServer; mine: MySetup; onclose: () => void; oncopied?: () => void } = $props();

  let stopHere = $state(true);
  let busy = $state(false);
  let error = $state("");
  let result = $state<CopiedSetup | null>(null);

  const what = $derived([
    tn(mine.systems, "{n} system", "{n} systems"),
    mine.routines ? tn(mine.routines, "{n} routine", "{n} routines") : "",
  ].filter(Boolean).join(" · "));

  const lists = $derived.by((): [string, string[]][] => {
    if (!result) return [];
    const added = result.routines_added || [];
    const all: [string, string[]][] = [
      [t("Systems added"), result.systems_added || []],
      [t("Actions added, not checked by incentru"), result.actions_added || []],
      [t("Actions left out"), result.actions_left || []],
      [t("Tasks added"), result.tasks_added || []],
      [t("Routines that now run there"), added.filter((r) => r.on).map((r) => r.name)],
      [t("Routines added, turned off as they were here"), added.filter((r) => !r.on).map((r) => r.name)],
      [t("Turned off on this computer"), result.stopped || []],
      [t("Already there, left as they are"), [...(result.systems_kept || []), ...(result.routines_kept || [])]],
    ];
    return all.filter(([, names]) => names.length);
  });

  async function copy() {
    busy = true;
    error = "";
    try {
      result = await post<CopiedSetup>(`/api/servers/${encodeURIComponent(server.id)}/copy-setup`, { stop_here: stopHere && mine.routines_on > 0 });
      oncopied?.();
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  /** The ways to reach a person are not copied: they are chosen on the server. */
  function toReach() {
    view(server);
    location.hash = "#notifications";
  }
</script>

<section class="copy" aria-labelledby={"copy-" + server.id}>
  {#if result}
    <h3 id={"copy-" + server.id} role="status"><Dot state="ok" />{t("{name} has your setup", { name: server.name })}</h3>
    {#each lists as [title, names] (title)}
      <div><strong>{title}</strong><ul>{#each names as n}<li>{n}</li>{/each}</ul></div>
    {/each}
    {#if result.not_stopped?.length}
      <ErrorBox text={t("These still run on this computer too. Turn them off in Routines: {names}", { names: result.not_stopped.join(", ") })} />
    {/if}
    {#if result.routines_kept?.length}<p>{t("The routines that were already there were not changed in either place. If one does the same job in both, turn it off in one of them.")}</p>{/if}
    {#if result.integrations_missing?.length}
      <p>{t("Add these integrations on {name} yourself: {names}", { name: server.name, names: result.integrations_missing.join(", ") })}</p>
    {/if}
    <p>{t("One thing is left: choose how {name} reaches you when a routine finds something.", { name: server.name })}</p>
    <div class="buttons">
      <Button kind="primary" onclick={toReach}>{t("Choose how it reaches you")}</Button>
      <Button kind="quiet" onclick={onclose}>{t("Close")}</Button>
    </div>
  {:else}
    <h3 id={"copy-" + server.id}>{t("Copy my setup to {name}", { name: server.name })}</h3>
    <p class="what">{what}</p>
    <p class="quiet">{t("Your systems go with their passwords, and your tasks, routines and privacy choices go too. They travel encrypted, straight to {name}. What is already there stays as it is.", { name: server.name })}</p>
    {#if mine.routines_on}
      <label><input type="checkbox" bind:checked={stopHere} />{t("Stop these routines on this computer, so they don't run twice")}</label>
    {/if}
    <p class="quiet">{t("Some systems allow one sign-in at a time. If one asks you to sign in again later, do that where you use it.")}</p>
    {#if error}<ErrorBox text={error} />{/if}
    <div class="buttons">
      <Button kind="primary" disabled={busy} onclick={copy}>{busy ? t("Copying…") : t("Copy it")}</Button>
      <Button kind="quiet" disabled={busy} onclick={onclose}>{t("Not now")}</Button>
    </div>
    <Wait on={busy} what={t("Copying your setup to {name}", { name: server.name })} />
  {/if}
</section>

<style>
  .copy{display:flex;flex-direction:column;align-items:flex-start;gap:9px;width:100%;padding:12px 14px;border-radius:var(--r);background:var(--btn)}
  h3{display:flex;align-items:center;gap:7px}
  p{max-width:65ch}
  .what{font-weight:500}
  ul{margin:3px 0 0;padding-left:14px;list-style:disc}
  label{display:flex;align-items:center;gap:8px;min-height:var(--ctl-s);cursor:pointer}
</style>
