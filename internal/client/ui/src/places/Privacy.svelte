<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { get, put } from "../lib/api";
  import { t } from "../lib/i18n";
  import { app, refreshOverview, toast } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import Suggestions from "../parts/Suggestions.svelte";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Flows from "../parts/PrivacyFlows.svelte";
  import HereOnly from "../parts/HereOnly.svelte";
  import Levels from "../parts/PrivacyLevels.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Preview from "../parts/PrivacyPreview.svelte";
  import Systems from "../parts/PrivacySystems.svelte";
  import ToSettings from "../parts/ToSettings.svelte";
  import { load, names, p, runPreview, save, stopPreview, type LocalModel, type Masking } from "./privacy.svelte";

  interface Advice { id: string; message: string; action: string; link: string; dismissed?: boolean; where?: string[] }

  let loaded = $state(false);
  let error = $state("");
  let saving = $state(false);
  let advice = $state<Advice[]>([]);
  const [arg, field] = $derived((app.route.arg || "").split(":"));

  async function reload() {
    load(await get<Masking>("/api/masking"));
    await runPreview();
    await refreshOverview();
  }

  onMount(async () => {
    if (onServer()) return;
    try {
      const [m, lm] = await Promise.all([get<Masking>("/api/masking"), get<LocalModel | null>("/api/local-model")]);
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
</script>

<ToSettings />
<PageHeader title={t("What your AI may see")} line={t("Your AI tools see stand-ins such as [name 1] instead of people's details. Choose what stays hidden.")}>
  {#if !onServer() && loaded && !error}
    <div class="save">
      <span class="state" role="status">{p.dirty ? t("Not saved yet") : t("Saved")}</span>
      <Button kind="primary" disabled={!p.dirty || saving} onclick={saveNow}>{t("Save")}</Button>
    </div>
  {/if}
</PageHeader>

{#if onServer()}
  <HereOnly />
{:else if !loaded}
  <p class="quiet" role="status">{t("Loading…")}</p>
{:else if error}
  <ErrorBox text={error} />
{:else}
  {#key app.route.arg}
    <Suggestions connection={field ? arg : ""} {field} disabled={p.dirty || saving} changed={reload} />
  {/key}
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
  <Levels />
  <Systems {arg} {field} />
  <Preview />
  <Flows />
{/if}

<style>
  .save{display:flex;align-items:center;gap:16px}
  .state{color:var(--text-2);font-size:15px}
  .quiet{color:var(--text-2)}
  .advice{display:flex;flex-direction:column;gap:12px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .item{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px}
  .buttons{display:flex;gap:8px}
</style>
