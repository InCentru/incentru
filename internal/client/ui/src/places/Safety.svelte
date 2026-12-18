<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, put } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SafetyTrial, { type TrialResult } from "../parts/SafetyTrial.svelte";
  import Switch from "../parts/Switch.svelte";
  import ToSettings from "../parts/ToSettings.svelte";

  interface Lock { name: string; title: string; effect: string; value: string; sources: string[]; fixed?: string; editable: boolean }
  interface Mine {
    read_only: boolean; no_secret_exposure: boolean; approve_updates: boolean; approve_changes: boolean;
    public_egress_only: boolean; org_key: string; connectors: string[] | null; egress_allow: string[] | null; run_data: string;
  }
  interface Locks { locks: Lock[]; mine: Mine; connectors: string[] }
  interface Trial extends TrialResult { running: boolean; since?: string; trying?: Partial<Mine>; titles?: Record<string, string> }

  const FLAGS = ["read_only", "approve_changes", "no_secret_exposure", "approve_updates", "public_egress_only"] as const;

  let view = $state<Locks | null>(null);
  let trial = $state<Trial | null>(null);
  let error = $state("");
  let problem = $state("");
  let busy = $state("");
  let tried = $state<TrialResult | null>(null);
  let showTrial = $state(false);

  // The form: the user's own rules, as they would be saved.
  let flags = $state<Record<string, boolean>>({});
  let sealedOnly = $state(false);
  let orgKey = $state("");
  let limitConn = $state(false);
  let picked = $state<Record<string, boolean>>({});
  let limitHosts = $state(false);
  let hosts = $state("");

  function fill(v: Locks) {
    const m = v.mine;
    flags = Object.fromEntries(FLAGS.map((k) => [k, !!m[k]]));
    sealedOnly = m.run_data === "sealed_only";
    orgKey = m.org_key || "";
    limitConn = !!m.connectors;
    picked = Object.fromEntries((v.connectors || []).map((k) => [k, !m.connectors || m.connectors.includes(k)]));
    limitHosts = !!m.egress_allow;
    hosts = (m.egress_allow || []).join(", ");
  }

  async function load() {
    try {
      const [v, tr] = await Promise.all([get<Locks>("/api/locks"), get<Trial>("/api/locks/trial")]);
      view = v;
      trial = tr;
      fill(v);
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(load);

  /** The whole of the user's own rules, as the form stands. */
  function formBody() {
    return {
      ...flags,
      org_key: orgKey,
      run_data: sealedOnly ? "sealed_only" : "",
      connectors: limitConn ? (view?.connectors || []).filter((k) => picked[k]) : null,
      egress_allow: limitHosts ? hosts.split(",").map((s) => s.trim()).filter(Boolean) : null,
    };
  }

  async function run(name: string, fn: () => Promise<void>) {
    busy = name;
    problem = "";
    try {
      await fn();
    } catch (e) {
      problem = (e as Error).message;
    }
    busy = "";
  }

  const save = () => run("save", async () => {
    view = await put<Locks>("/api/locks", formBody());
    fill(view);
    tried = null;
    toast(t("Your safety rules are saved"));
  });

  const tryFirst = () => run("try", async () => {
    tried = await api<TrialResult>("POST", "/api/locks/try", { locks: formBody() });
  });

  const keepTrying = () => run("keep", async () => {
    await put("/api/locks/trial", formBody());
    tried = null;
    toast(t("Trying these safety rules from now on; nothing is refused because of them"));
    trial = await get<Trial>("/api/locks/trial");
  });

  const turnOn = () => run("on", async () => {
    view = await api<Locks>("POST", "/api/locks/trial/turn-on");
    fill(view);
    toast(t("The safety rules you tried are on"));
    trial = await get<Trial>("/api/locks/trial");
  });

  const stopTrying = () => run("stop", async () => {
    await api("DELETE", "/api/locks/trial");
    toast(t("Stopped trying the safety rules"));
    trial = await get<Trial>("/api/locks/trial");
    showTrial = false;
  });

  /** The locks that can be switched here, with their form field. */
  const known = new Set<string>(["read_only", "approve_changes", "no_secret_exposure", "approve_updates", "public_egress_only", "org_key", "run_data", "connectors", "egress_allow"]);

  const trying = $derived.by(() => {
    if (!trial?.running) return [] as string[];
    const mine = (view?.mine || {}) as unknown as Record<string, unknown>;
    return Object.entries(trial.trying || {})
      .filter(([k, v]) => v !== false && v !== null && v !== "" && JSON.stringify(v) !== JSON.stringify(mine[k]))
      .map(([k]) => trial?.titles?.[k] || k);
  });

  const ORG_KEY: [string, string][] = [
    ["", t("May pass it to other computers")],
    ["hold", t("Keep it here and never pass it on")],
    ["never", t("Never keep it here")],
  ];
</script>

<ToSettings />
<PageHeader title={t("Safety")} line={t("Rules that stop changes you didn't expect. They apply to AI tools and routines alike.")} />

{#if error}
  <ErrorBox text={error} />
{:else if !view}
  <p>{t("Loading…")}</p>
{:else}
  <ul class="locks">
    {#each view.locks as l (l.name)}
      <li>
        <div class="about">
          <strong>{l.title}</strong>
          <span>{l.effect}</span>
          {#if l.fixed}
            <span class="set">{t("Set by your organisation")}</span>
            <details><summary>{t("Details")}</summary><p>{l.fixed}</p></details>
          {/if}
        </div>
        <div class="state">
          {#if l.editable && !l.fixed && known.has(l.name)}
            {#if l.name === "org_key"}
              <select class="in" aria-label={l.title} bind:value={orgKey}>
                {#each ORG_KEY as [val, label] (val)}<option value={val}>{label}</option>{/each}
              </select>
            {:else if l.name === "run_data"}
              <Switch label={l.title} bind:on={sealedOnly} />
            {:else if l.name === "connectors"}
              <Switch label={l.title} bind:on={limitConn} />
            {:else if l.name === "egress_allow"}
              <Switch label={l.title} bind:on={limitHosts} />
            {:else}
              <Switch label={l.title} bind:on={flags[l.name]} />
            {/if}
          {:else}
            <span class="value">{l.value || t("Off")}</span>
          {/if}
        </div>
        {#if l.editable && !l.fixed && l.name === "connectors" && limitConn}
          <div class="more">
            {#each view.connectors as k (k)}
              <label class="check"><input type="checkbox" bind:checked={picked[k]} /><span>{k}</span></label>
            {/each}
          </div>
        {/if}
        {#if l.editable && !l.fixed && l.name === "egress_allow" && limitHosts}
          <div class="more">
            <input class="in" type="text" bind:value={hosts} placeholder={"api.example.org, *.example.org, 10.20.0.0/16"}
              aria-label={t("Places actions may reach")} spellcheck="false" autocomplete="off" />
          </div>
        {/if}
      </li>
    {/each}
  </ul>

  {#if problem}<ErrorBox text={problem} />{/if}

  <div class="panel">
    <p>{t("Your own rules only add to the ones above: a rule your organisation or this computer sets stays on whatever you choose here.")}</p>
    <div class="buttons">
      <Button kind="primary" size="large" onclick={save} disabled={!!busy}>{t("Save my safety rules")}</Button>
      <Button onclick={tryFirst} disabled={!!busy}>{t("Try first")}</Button>
    </div>
    <p class="quiet">{t("Try first shows which recorded AI requests these safety rules would have refused, without saving them.")}</p>
    {#if tried}
      <SafetyTrial result={tried} />
      <div><Button onclick={keepTrying} disabled={!!busy}>{t("Keep trying from now on")}</Button></div>
    {/if}
  </div>

  {#if trial?.running}
    <div class="panel">
      <h2>{t("Rules you are trying")}</h2>
      <p>
        {trying.length
          ? t("Trying since {date}: {rules}.", { date: when(trial.since), rules: trying.join(", ") })
          : t("Trying since {date}.", { date: when(trial.since) })}
        {trial.refused_n === 0
          ? t("No requests since then would have been refused.")
          : tn(trial.refused_n, "{n} request since then would have been refused.", "{n} requests since then would have been refused.")}
      </p>
      <div class="buttons">
        <Button onclick={() => (showTrial = !showTrial)}>{showTrial ? t("Hide") : t("Show")}</Button>
        <Button kind="primary" onclick={turnOn} disabled={!!busy}>{t("Turn on")}</Button>
        <Button kind="quiet" onclick={stopTrying} disabled={!!busy}>{t("Stop trying")}</Button>
      </div>
      {#if showTrial}<SafetyTrial result={trial} />{/if}
    </div>
  {/if}
{/if}

<style>
  .locks{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .locks > li{display:flex;flex-wrap:wrap;align-items:center;gap:14px 24px;padding:18px 24px}
  .locks > li + li{border-top:1px solid var(--border)}
  .about{flex:1 1 320px;min-width:0;display:flex;flex-direction:column;gap:4px;overflow-wrap:anywhere}
  strong{font-size:17px;font-weight:600}
  .about > span{color:var(--text-2);font-size:15px}
  .about .set{color:var(--text)}
  details{color:var(--text-2);font-size:14px}
  summary{cursor:pointer}
  .state{display:flex;align-items:center;gap:8px}
  .state :global(select){min-width:260px}
  .value{font-size:15px}
  .more{flex:1 1 100%;display:flex;flex-wrap:wrap;gap:10px 20px}
  .check{display:inline-flex;align-items:center;gap:8px;min-height:44px;font-family:var(--mono);font-size:15px}
  .check input{width:20px;height:20px}
  .panel{display:flex;flex-direction:column;align-items:flex-start;gap:16px;max-width:760px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .panel p{max-width:65ch;margin:0}
  h2{font-size:20px;font-weight:600}
  .quiet{color:var(--text-2);font-size:15px}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
</style>
