<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount, untrack } from "svelte";
  import { get, put } from "../lib/api";
  import { t } from "../lib/i18n";
  import { app, refreshOverview, toast } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import { type Offer, offers } from "../parts/suggestions";
  import Suggestions from "../parts/Suggestions.svelte";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Flows from "../parts/PrivacyFlows.svelte";
  import HereOnly from "../parts/HereOnly.svelte";
  import Levels from "../parts/PrivacyLevels.svelte";
  import Pane from "../parts/Pane.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Preview from "../parts/PrivacyPreview.svelte";
  import Systems from "../parts/PrivacySystems.svelte";
  import { load, names, p, runPreview, save, stopPreview, type LocalModel, type Masking } from "./privacy.svelte";
  import Wait from "../parts/Wait.svelte";

  interface Advice { id: string; message: string; action: string; link: string; dismissed?: boolean; where?: string[] }

  let loaded = $state(false);
  let error = $state("");
  let saving = $state(false);
  let advice = $state<Advice[]>([]);
  let offered = $state<Offer[]>([]);
  const [arg, field] = $derived((app.route.arg || "").split(":"));
  let asked = "";
  /** The offers for the page's address: a link to one field shows only that field's. */
  async function readOffers() {
    const address = (asked = app.route.arg || "");
    const o = await offers(field ? arg : "", field);
    if (address === asked) offered = o;
  }
  $effect(() => {
    if (loaded && (app.route.arg || "") !== asked) untrack(readOffers);
  });

  async function reload() {
    load(await get<Masking>("/api/masking"));
    await runPreview();
    await refreshOverview();
  }

  onMount(async () => {
    if (onServer()) return;
    try {
      const [m, lm] = await Promise.all([get<Masking>("/api/masking"), get<LocalModel | null>("/api/local-model"), readOffers()]);
      load(m);
      p.lm = lm || { set: false };
      p.dirty = false;
      p.sample = null;
      p.preview = null;
      p.sel = names().includes(arg) ? arg : names()[0] || "";
      loaded = true;
      runPreview();
    } catch (e) {
      error = (e as Error).message;
      loaded = true;
    }
    get<{ items: Advice[] | null }>("/api/recommendations").then(
      (r) => (advice = (r.items || []).filter((a) => !a.dismissed && (a.where || []).includes("privacy"))),
      () => {},
    );
  });
  onDestroy(stopPreview);

  async function saveNow() {
    saving = true;
    try {
      await save();
      await refreshOverview();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      saving = false;
    }
  }

  async function dismiss(a: Advice) {
    try {
      await put("/api/recommendations/dismiss", { id: a.id, dismissed: true });
      advice = advice.filter((x) => x.id !== a.id);
    } catch (e) {
      toast((e as Error).message, true);
    }
  }

  /** Whether the pane with what the AI gets is open. */
  let seen = $state(true);
</script>

<PageHeader title={t("What your AI may see")} line={t("Your AI tools see stand-ins such as [name 1] instead of people's details. Choose what stays hidden.")}>
  {#if !onServer() && loaded && !error}
    {#if !seen}<Button controls="preview" expanded={false} onclick={() => (seen = true)}>{t("What your AI gets")}</Button>{/if}
    <div class="save">
      <span class="state" role="status">{p.dirty ? t("Not saved yet") : t("Saved")}</span>
      <Button kind="primary" disabled={!p.dirty || saving} onclick={saveNow}>{t("Save")}</Button>
    </div>
  {/if}
</PageHeader>

{#if onServer()}
  <HereOnly />
{:else if !loaded}
  <Wait what={t("Reading what your AI may see")} />
{:else if error}
  <ErrorBox text={error} />
{:else}
  <Suggestions bind:entries={offered} disabled={p.dirty || saving} changed={reload} />
  {#if advice.length}
    <section class="advice" aria-label={t("Recommended next steps")}>
      <span class="quiet">{t("Recommended")}</span>
      {#each advice as a (a.id)}
        <div class="item">
          <span>{a.message}</span>
          <span class="buttons">
            <Button href={a.link}>{a.action}</Button>
            <Button kind="quiet" onclick={() => dismiss(a)}>{t("Dismiss")}</Button>
          </span>
        </div>
      {/each}
    </section>
  {/if}
  <div class={{ split: seen }}>
    <div class="choices">
      <Levels />
      <Systems {arg} {field} />
      <Flows />
    </div>
    <Pane id="preview" title={t("What your AI gets")} bind:open={seen}><Preview /></Pane>
  </div>
{/if}

<style>
  .choices{display:flex;flex-direction:column;gap:20px;min-width:0}
  .save{display:flex;align-items:center;gap:10px}
  .state{color:var(--t2)}
  .advice{display:flex;flex-direction:column;gap:7px}
  .item{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px;padding:6px 0;border-top:1px solid var(--ln)}
</style>
