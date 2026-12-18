<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post, put } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, toast } from "../lib/store.svelte";
  import type { ReadyRoutine, RoutineInput, RoutineSummary } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";
  import Switch from "../parts/Switch.svelte";
  import { dot } from "./tasks";

  let routines = $state.raw<RoutineSummary[]>([]);
  let ready = $state.raw<ReadyRoutine[]>([]);
  let error = $state("");
  let opened = $state("");
  let values = $state<Record<string, string>>({});
  let askFirst = $state(true);
  let busy = $state(false);

  async function load() {
    try {
      const [r, rr] = await Promise.all([get<RoutineSummary[] | null>("/api/routines"), get<ReadyRoutine[] | null>("/api/routines/ready")]);
      routines = r || [];
      ready = rr || [];
      app.routinesOn = routines.filter((x) => x.on).length;
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(() => {
    load();
    ask("connections", "/api/connections").catch(() => {});
  });

  async function flip(r: RoutineSummary, on: boolean) {
    try {
      const got = await put<RoutineSummary>(`/api/routines/${encodeURIComponent(r.id)}/on`, { on });
      routines = routines.map((x) => (x.id === r.id ? got : x));
      app.routinesOn = routines.filter((x) => x.on).length;
    } catch (e) {
      toast((e as Error).message, true);
      routines = [...routines];
    }
  }

  function open(r: ReadyRoutine) {
    opened = opened === r.key ? "" : r.key;
    askFirst = true;
    values = Object.fromEntries((r.inputs || []).map((i) => [i.key, i.default === undefined ? "" : String(i.default)]));
  }
  const value = (i: RoutineInput): unknown => {
    const v = (values[i.key] || "").trim();
    if (i.type === "number") return v === "" ? undefined : Number(v);
    if (i.type === "emails") return v.split(/[,;\s]+/).filter(Boolean);
    return v || undefined;
  };
  const complete = (r: ReadyRoutine) => (r.inputs || []).every((i) => !i.required || (values[i.key] || "").trim());

  async function turnOn(r: ReadyRoutine) {
    busy = true;
    try {
      const inputs = Object.fromEntries((r.inputs || []).map((i) => [i.key, value(i)]).filter(([, v]) => v !== undefined));
      await post("/api/routines", { ready: r.key, inputs, ask_first: askFirst });
      toast(t("{name} is on.", { name: r.name }));
      opened = "";
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }
  function toReady() {
    document.getElementById("ready")?.scrollIntoView({ behavior: "smooth", block: "start" });
  }
</script>

<PageHeader title={t("Routines")} line={t("Routines run by themselves: on a schedule, or when something changes in a system. A routine that changes something asks you first, unless you tell it not to.")} />

{#if error}<ErrorBox text={error} />{/if}

<div class="buttons">
  <Button kind="primary" size="large" href={to("routine", "new")}>{t("New routine")}</Button>
  <Button onclick={toReady}>{t("Ready-made routines")}</Button>
</div>

{#if routines.length}
  <ul class="list" aria-label={t("Your routines")}>
    {#each routines as r (r.id)}
      <li>
        <a class="about" href={to("routine", r.id)}>
          <strong>{r.name}</strong>
          <span>{r.when}</span>
          <span class="last">{#if r.last_state}<Dot state={dot(r.last_state)} />{/if}{r.last}</span>
          {#if r.problem}<span class="problem"><Dot state="bad" />{r.problem}</span>{/if}
        </a>
        <div class="switch">
          <Switch label={r.name} on={r.on} onchange={(on) => flip(r, on)} />
          <span aria-hidden="true">{r.on ? t("On") : t("Off")}</span>
        </div>
      </li>
    {/each}
  </ul>
{:else if !error}
  <p class="quiet">{t("No routines yet. Start from a ready-made one, or make your own.")}</p>
{/if}

<Section id="ready" title={t("Ready-made routines")}>
  <ul class="list">
    {#each ready as r (r.key)}
      <li class:off={!r.available}>
        <div class="about">
          <strong>{r.name}</strong>
          <span>{r.description}</span>
          {#if !r.available && r.needs}<span class="last">{r.needs}</span>{/if}
        </div>
        {#if r.on && r.id}
          <Button href={to("routine", r.id)}>{t("On · see it")}</Button>
        {:else if r.available}
          <Button onclick={() => open(r)}>{opened === r.key ? t("Close") : t("Turn on")}</Button>
        {/if}
        {#if opened === r.key}
          <form class="turn-on" onsubmit={(e) => { e.preventDefault(); turnOn(r); }}>
            {#each r.inputs || [] as i (i.key)}
              <div class="field">
                <label for={"ready-" + i.key}>{i.label}</label>
                {#if i.type === "connection"}
                  <select class="in" id={"ready-" + i.key} bind:value={values[i.key]}>
                    <option value="">{t("Choose…")}</option>
                    {#each answers().connections || [] as c (c.name)}<option value={c.name}>{c.name}</option>{/each}
                  </select>
                {:else}
                  <input class="in" id={"ready-" + i.key} type={i.type === "number" ? "number" : "text"} bind:value={values[i.key]} />
                {/if}
                {#if i.help}<span class="quiet">{i.help}</span>{/if}
              </div>
            {/each}
            <div class="switch"><Switch label={t("Ask me first")} bind:on={askFirst} /><span>{t("Ask me before it changes anything")}</span></div>
            <div class="buttons"><Button kind="primary" type="submit" disabled={busy || !complete(r)}>{t("Turn it on")}</Button></div>
          </form>
        {/if}
      </li>
    {/each}
  </ul>
</Section>

<p class="quiet">{t("Routines run while incentru runs on this computer. To run them day and night, run incentru on a server.")}</p>

<style>
  .list{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .list > li{display:flex;flex-wrap:wrap;align-items:center;gap:14px 24px;padding:18px 24px}
  .list > li + li{border-top:1px solid var(--border)}
  .off .about{opacity:.6}
  .about{flex:1 1 360px;min-width:0;display:flex;flex-direction:column;gap:4px;color:var(--text);text-decoration:none;overflow-wrap:anywhere}
  a.about:hover strong{text-decoration:underline}
  strong{font-size:17px;font-weight:600}
  .about span{color:var(--text-2);font-size:15px}
  .last,.problem{display:flex;align-items:center;gap:8px}
  .switch{display:flex;align-items:center;gap:12px;min-height:48px}
  .turn-on{flex:1 1 100%;display:flex;flex-direction:column;gap:16px;padding:18px 20px;border:1px solid var(--border);border-radius:14px;background:var(--surface-2)}
  .field{display:flex;flex-direction:column;gap:8px;max-width:480px}
  label{font-weight:500}
</style>
