<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { api } from "../lib/api";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { p, schedulePreview } from "../places/privacy.svelte";
  import Button from "./Button.svelte";
  import Value from "./PrivacyValue.svelte";

  interface Choice { id: string; name: string; size_gb: number; recommended?: boolean; installed?: string[] }
  interface Job { phase: string; name?: string; total?: number; done?: number; note?: string; problem?: string; tried?: unknown; sample?: string; took_ms?: number }
  interface Setup {
    job?: Job;
    apps?: { id: string; name: string; running?: boolean; download?: string }[];
    choices?: Choice[];
    model: typeof p.lm;
    summaries?: boolean;
    memory_gb?: number;
  }

  let setup = $state<Setup | null | undefined>(undefined);
  let timer: ReturnType<typeof setInterval> | undefined;
  let choice = $state("");
  let url = $state("");
  let model = $state("");
  let key = $state("");
  let busy = $state(false);
  let tried = $state<{ sample?: string; tried?: unknown; took_ms?: number } | null>(null);

  const gb = (bytes = 0) => (bytes / 1e9).toFixed(1);
  const running = $derived(!!setup?.job && (setup.job.phase === "download" || setup.job.phase === "test"));
  const app = $derived((setup?.apps || []).find((a) => a.running));
  const choices = $derived(setup?.choices || []);
  const rec = $derived(choices.find((c) => c.recommended) || choices[0]);
  const has = (c: Choice) => !!app && (c.installed || []).includes(app.id);
  const memory = $derived(setup?.memory_gb ? Math.round(setup.memory_gb) : 0);
  const shown = $derived(tried || (setup?.job?.phase === "done" && setup.job.tried ? setup.job : null));

  async function loadSetup() {
    try {
      setup = await api<Setup>("GET", "/api/local-model/setup");
    } catch {
      setup = null;
    }
  }
  function watch() {
    if (timer) return;
    timer = setInterval(async () => {
      await loadSetup();
      if (!running) {
        clearInterval(timer);
        timer = undefined;
        if (setup?.model) p.lm = setup.model;
        if (setup?.job?.phase === "done") schedulePreview();
      }
    }, 1000);
  }
  onMount(async () => {
    await loadSetup();
    if (setup?.model) p.lm = setup.model;
    if (running) watch();
  });
  onDestroy(() => clearInterval(timer));
  $effect(() => {
    if (!choice && rec) choice = rec.id;
  });
  $effect(() => {
    url = p.lm.url || "";
    model = p.lm.model || "";
  });

  async function start() {
    if (!app) return;
    busy = true;
    try {
      setup = await api<Setup>("POST", "/api/local-model/setup", { app: app.id, choice });
      watch();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }
  async function cancel() {
    try {
      setup = await api<Setup>("DELETE", "/api/local-model/setup");
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  async function turnOff() {
    busy = true;
    try {
      p.lm = await api("PUT", "/api/local-model", { off: true });
      tried = null;
      await loadSetup();
      schedulePreview();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }
  async function saveOwn() {
    busy = true;
    try {
      const got = await api<typeof p.lm & { took_ms?: number }>("PUT", "/api/local-model", { url, model, key });
      p.lm = got;
      tried = got.tried ? got : null;
      key = "";
      await loadSetup();
      schedulePreview();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }
</script>

<div class="model" id="local-model">
  <h3>{t("Summaries written on this computer")}</h3>
  <p class="quiet">{t("A small AI model on this computer reads long texts, such as tickets and messages, and gives your AI a short summary without the names in them; the texts never leave this computer.")}</p>

  {#snippet manual()}
    <details open={!!tried}>
      <summary>{t("Use another model server")}</summary>
      <div class="form">
        <p class="quiet">{t("Any OpenAI-compatible server on this computer or the local network, such as a small model on Ollama or the llama.cpp server. Saving tries it on an invented text first.")}</p>
        <label>{t("Server URL")}<input class="in" bind:value={url} placeholder={t("the server’s base URL, often ending in /v1")} autocomplete="off" spellcheck="false" /></label>
        <label>{t("Model")}<input class="in" bind:value={model} placeholder={t("the model’s name")} autocomplete="off" spellcheck="false" /></label>
        <label>{t("API key (optional)")}<input class="in" type="password" bind:value={key} autocomplete="new-password" placeholder={p.lm.has_key ? t("Kept") : t("None")} /></label>
        <div><Button disabled={busy} onclick={saveOwn}>{t("Try and save")}</Button></div>
      </div>
    </details>
  {/snippet}

  {#if setup === undefined}
    <p class="quiet" role="status">{t("Loading…")}</p>
  {:else if running && setup?.job}
    {@const job = setup.job}
    {#if job.phase === "download"}
      <progress max={job.total || 1} value={job.done || 0} aria-label={t("Download")}></progress>
      <p aria-live="polite">{job.total ? t("Downloading {model}: {done} of {total} GB", { model: job.name || "", done: gb(job.done), total: gb(job.total) }) : t("Starting the download of {model}…", { model: job.name || "" })}</p>
      <div><Button disabled={busy} onclick={cancel}>{t("Cancel")}</Button></div>
    {:else}
      <progress aria-label={t("Trying the model")}></progress>
      <p aria-live="polite">{t("Trying {model} on an invented text… The first time can take a minute.", { model: job.name || "" })}</p>
    {/if}
  {:else if p.lm.set}
    {#if setup?.summaries}<p>{t("Summaries are on. {model} writes them on this computer.", { model: p.lm.model || "" })}</p>{/if}
    <p class="quiet">{t("Summaries are written by {model} at {url}. incentru uses it from its next start.", { model: p.lm.model || "", url: p.lm.url || "" })}</p>
    {#if setup?.job?.phase === "done" && setup.job.note}<p role="note">{setup.job.note}</p>{/if}
    {#if shown}
      <div class="cols">
        <div><span class="quiet">{t("Original text")}</span><p>{shown.sample}</p></div>
        <div><span class="quiet">{t("Summary the AI gets")}</span><p><Value out={shown.tried} /></p></div>
      </div>
      {#if shown.took_ms}<p class="quiet">{t("Took {seconds} s.", { seconds: (shown.took_ms / 1000).toFixed(1) })}</p>{/if}
    {/if}
    <div><Button disabled={busy} onclick={turnOff}>{t("Turn off")}</Button></div>
    {@render manual()}
  {:else if !app}
    <p>{t("To write summaries, this computer needs a free app that runs AI models. Install Ollama, open it, then check again.")}</p>
    <div class="buttons">
      {#each (setup?.apps || []).filter((a) => a.id === "ollama" && a.download) as a}<Button kind="primary" href={a.download}>{t("Get Ollama")}</Button>{/each}
      <Button onclick={loadSetup}>{t("Check again")}</Button>
    </div>
    <p class="quiet">{t("Using LM Studio? Turn on its local server, then check again.")}</p>
    {@render manual()}
  {:else}
    {#if setup?.job?.phase === "failed"}<p role="alert">{setup.job.problem}</p>{/if}
    {#if rec}
      <p>
        {#if has(rec)}{t("{app} is on this computer and already has {model}.", { app: app.name, model: rec.name })}
        {:else if memory}{t("{app} is on this computer. We suggest {model} (about {size} GB to download), which suits this computer’s {memory} GB of memory.", { app: app.name, model: rec.name, size: rec.size_gb, memory })}
        {:else}{t("{app} is on this computer. We suggest {model} (about {size} GB to download).", { app: app.name, model: rec.name, size: rec.size_gb })}{/if}
      </p>
    {/if}
    <div>
      <Button kind="primary" disabled={busy} onclick={start}>
        {has(choices.find((c) => c.id === choice) || ({} as Choice)) ? t("Turn on summaries") : t("Download and turn on summaries")}
      </Button>
    </div>
    <details>
      <summary>{t("Choose another model")}</summary>
      <div class="form" role="radiogroup" aria-label={t("Model")}>
        {#each choices as c (c.id)}
          <label class="radio"><input type="radio" name="lm-choice" value={c.id} bind:group={choice} />
            <span>{c.name} <span class="quiet">{has(c) ? t("already on this computer") : t("about {size} GB", { size: c.size_gb })}</span></span></label>
        {/each}
        <p class="quiet">{t("A bigger model writes better summaries, but more slowly.")}</p>
      </div>
    </details>
    {@render manual()}
  {/if}
</div>

<style>
  .model{display:flex;flex-direction:column;align-items:flex-start;gap:12px;padding-top:16px;border-top:1px solid var(--border)}
  h3{font-size:17px;font-weight:600}
  .quiet{color:var(--text-2);font-size:15px}
  .form{display:flex;flex-direction:column;gap:12px;padding-top:12px;max-width:520px}
  label{display:flex;flex-direction:column;gap:6px;font-weight:500}
  .radio{flex-direction:row;align-items:center;gap:10px;min-height:44px;font-weight:400}
  .cols{display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:16px;width:100%}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
  progress{width:100%;max-width:520px}
  summary{cursor:pointer;min-height:44px;display:flex;align-items:center}
</style>
