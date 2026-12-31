<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, ask, toast } from "../lib/store.svelte";
  import type { ReadyRoutine, RoutineInput, RoutineSummary } from "../lib/types";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Section from "./Section.svelte";
  import Switch from "./Switch.svelte";

  /** The routines that are ready to turn on, each with the few answers it needs. */
  let { suggestions, onchange }: { suggestions?: ReadyRoutine[]; onchange?: () => void } = $props();

  let ready = $state.raw<ReadyRoutine[]>([]);
  let error = $state("");
  let opened = $state("");
  let values = $state<Record<string, string>>({});
  let askFirst = $state(true);
  let busy = $state(false);

  async function load() {
    try {
      ready = ((await get<ReadyRoutine[] | null>("/api/routines/ready")) || [])
        .filter((r) => r.available)
        .sort((a, b) => Number(b.on) - Number(a.on) || (b.coverage || 0) - (a.coverage || 0));
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(() => {
    if (!suggestions) load();
    ask("connections", "/api/connections").catch(() => {});
  });

  function open(r: ReadyRoutine) {
    opened = opened === r.key ? "" : r.key;
    askFirst = true;
    values = Object.fromEntries((r.inputs || []).map((i) => [i.key, i.default === undefined ? "" : String(i.default)]));
  }
  const value = (i: RoutineInput): unknown => {
    const v = String(values[i.key] ?? "").trim();
    if (i.type === "number") return v === "" ? undefined : Number(v);
    if (i.type === "emails") return v.split(/[,;\s]+/).filter(Boolean);
    return v || undefined;
  };
  const complete = (r: ReadyRoutine) => (r.inputs || []).every((i) => !i.required || String(values[i.key] ?? "").trim());

  async function turnOn(r: ReadyRoutine) {
    busy = true;
    try {
      const inputs = Object.fromEntries((r.inputs || []).map((i) => [i.key, value(i)]).filter(([, v]) => v !== undefined));
      const saved = await post<RoutineSummary>("/api/routines", r.suggested
        ? { routine: { ...r.suggested, inputs, ask_first: askFirst } }
        : { ready: r.key, inputs, ask_first: askFirst });
      toast(t("{name} is on.", { name: r.name }));
      opened = "";
      if (r.suggested) {
        location.hash = to("routine", saved.id);
        return;
      }
      await load();
      onchange?.();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }
</script>

{#if error}<ErrorBox text={error} />{/if}
{#if suggestions || ready.length}
  <Section id="ready" title={suggestions ? t("Routines it suggests") : t("Ready-made routines")}>
    <ul class="lines">
      {#each suggestions || ready as r (r.key)}
        <li>
          <div class="about">
            <strong>{r.name}</strong>
            <span>{r.description}</span>
            {#if r.suggested}
              <span>{r.when}</span>
              {#if r.suggested.if}<span>{t("Only if")} <code>{r.suggested.if}</code></span>{/if}
              {#if r.suggested.do[0]?.task?.systems?.length}<span>{t("Only on")} {r.suggested.do[0].task.systems.join(", ")}</span>{/if}
              {#each r.details || [] as d, i (i)}<span>{d.label} · {d.kind === "ask" ? t("Your answer to “{question}”", { question: d.says }) : d.says}</span>{/each}
              {#if !r.available && r.needs}<span>{r.needs}</span>{/if}
            {/if}
          </div>
          {#if r.id && (r.on || r.suggested)}
            <Button href={to("routine", r.id)}>{r.on ? t("On · see it") : t("See it")}</Button>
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
{/if}

{#if !suggestions}<p class="quiet">{t("Routines run while incentru runs on this computer.")} <a href={to("server")}>{t("Run them day and night on a server")}</a></p>{/if}

<style>
  .about{flex:1 1 360px;min-width:0;display:flex;flex-direction:column;gap:1px;padding:3px 0;color:var(--t1);text-decoration:none;overflow-wrap:anywhere}
  .about span{color:var(--t2);font-size:var(--f-2)}
  .switch{display:flex;align-items:center;gap:8px;min-height:var(--ctl)}
  .turn-on{flex:1 1 100%;display:flex;flex-direction:column;gap:10px;max-width:480px;padding:6px 0 10px;animation:ic-in var(--in) var(--ease) both}
  .field{display:flex;flex-direction:column;gap:4px}
  label{font-weight:500}
</style>
