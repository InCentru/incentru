<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { refreshOverview, toast } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import CloudFolds from "../parts/CloudFolds.svelte";
  import CloudImports from "../parts/CloudImports.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Facts from "../parts/Facts.svelte";
  import HereOnly from "../parts/HereOnly.svelte";
  import Seg from "../parts/Seg.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Wait from "../parts/Wait.svelte";

  interface Cloud {
    enrolled: boolean; org_id?: string; agent_id?: string; agent_name?: string; control_plane?: string;
    import_default: boolean; imports_undecided: number; import_blocked?: string; cloud_page: string; waitlist: string;
  }
  interface Node { on: boolean; systems_told: boolean; status: string; problem?: string; command?: string }
  interface Joined { admins_code?: string; next?: string }

  let o = $state<Cloud | null>(null);
  let node = $state<Node | null>(null);
  let joined = $state<Joined | null>(null);
  let error = $state("");
  let problem = $state("");
  let busy = $state("");
  let setupKey = $state("");
  let computerName = $state("");
  let tellSystems = $state(false);
  const systemsLabel = $derived(t("Tell your organisation which systems are on this computer"));
  const systemsHelp = $derived(t("Your administrators can then make rules for them. This sends the names you gave them, their integrations, actions and field names. It never sends sign-ins, addresses or records."));
  let checked = $state("");

  async function load() {
    try {
      o = (await refreshOverview()) as unknown as Cloud;
      node = o.enrolled ? await get<Node>("/api/node") : null;
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(() => {
    if (!onServer()) load();
  });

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

  const check = () => run("check", async () => {
    checked = "";
    const r = await post<{ ok: boolean; target: string; text: string }>("/api/preflight", { setup_key: setupKey.trim() });
    checked = (r.ok ? t("This computer can reach {target}.", { target: r.target }) : t("This computer cannot reach {target} as it should:", { target: r.target })) + "\n" + r.text;
  });

  const join = () => run("join", async () => {
    try {
      joined = await post<Joined>("/api/join", { setup_key: setupKey.trim(), name: computerName.trim(), tell_systems: tellSystems });
      toast(t("Joined."));
      await load();
    } finally {
      setupKey = "";
      tellSystems = false;
    }
  });

  const share = (on: boolean) => run("systems", async () => {
    node = await api<Node>("PUT", "/api/node/systems", { on });
  });

  const stay = (on: boolean) => run("stay", async () => {
    node = await api<Node>("PUT", "/api/node", { on });
    toast(on ? t("This computer stays connected") : t("This computer no longer stays connected in the background"));
  });

  const name = $derived(o?.agent_name || o?.agent_id || "");
  const facts = $derived(
    [
      { label: t("Organisation id"), value: o?.org_id || "" },
      { label: t("Computer id"), value: o?.agent_id || "" },
      { label: t("Name"), value: o?.agent_name || "" },
      { label: t("InCentru Cloud"), value: o?.control_plane || "" },
    ].filter((f) => f.value),
  );
</script>

<PageHeader title={t("InCentru Cloud")} line={t("For organisations: shared approvals, many servers, one record of everything.")} />

{#if onServer()}
  <HereOnly />
{:else if error}
  <ErrorBox text={error} />
{:else if !o}
  <Wait what={t("Reading what your organisation set")} />
{:else}
  {#if problem}<ErrorBox text={problem} />{/if}

  {#if o.enrolled}
    <section class="panel" aria-labelledby="org">
      <h2 id="org">{t("Your organisation")}</h2>
      <p>{t("This computer is part of your organisation. Everything here keeps working.")}</p>
      <Facts {facts} />
      {#if joined?.admins_code}
        <p class="quiet">{t("Administrators’ code {code}: check it matches the one your administrator gave you.", { code: joined.admins_code })}</p>
      {/if}
      {#if joined?.next}<p>{joined.next}</p>{/if}
    </section>

    {#if o.import_blocked}
      <section class="panel"><p>{o.import_blocked}</p></section>
    {:else if o.imports_undecided > 0}
      <section class="panel"><CloudImports importDefault={o.import_default} onsaved={() => (o!.imports_undecided = 0)} /></section>
    {/if}

    {#if node}
      <section class="panel" aria-labelledby="stay">
        <div class="top">
          <div class="about">
            <h2 id="stay">{t("Stay connected")}</h2>
            <p class="quiet">{t("Keeps incentru running in the background after every sign-in, so your organisation can reach this computer.")}</p>
          </div>
          <Seg label={t("Stay connected")} value={node.on ? "on" : "off"} options={[["on", t("On")], ["off", t("Off")]].map(([value, label]) => ({ value: value!, label: label!, disabled: !!node!.problem || !!busy }))} onpick={(v) => stay(v === "on")} />
        </div>
        <p class="quiet">{node.status}</p>
        {#if node.problem}<p class="quiet">{node.problem}</p>{/if}
        {#if node.command}<details class="fold"><summary>{t("Details")}</summary><pre>{node.command}</pre></details>{/if}
      </section>
      <section class="panel" aria-labelledby="share-systems">
        <div class="top">
          <div class="about">
            <h2 id="share-systems">{systemsLabel}</h2>
            <p class="quiet">{systemsHelp}</p>
          </div>
          <Seg label={systemsLabel} value={node.systems_told ? "on" : "off"} options={[["on", t("On")], ["off", t("Off")]].map(([value, label]) => ({ value: value!, label: label!, disabled: !!busy }))} onpick={(v) => share(v === "on")} />
        </div>
      </section>
    {/if}
  {:else}
    <section class="panel" aria-labelledby="join">
      <h2 id="join">{t("Join your organisation")}</h2>
      <p>{t("This computer joins your organisation. Everything here keeps working.")}</p>
      <label class="field"><span>{t("Setup key")}</span>
        <input class="in" type="password" bind:value={setupKey} autocomplete="off" spellcheck="false" autocapitalize="off" placeholder={t("Paste the setup key")} />
        <span class="quiet">{t("The key works once and comes from an administrator you trust.")}</span></label>
      <label class="field"><span>{t("Name for this computer")}</span>
        <input class="in" bind:value={computerName} autocomplete="off" placeholder={"my-computer"} /></label>
      <label class="choice"><input type="checkbox" bind:checked={tellSystems} disabled={!!busy} aria-describedby="systems-help" />{systemsLabel}</label>
      <p class="quiet" id="systems-help">{systemsHelp}</p>
      <p class="quiet">{t("What the AI can't see then follows the organisation’s settings, never looser than this computer’s minimum.")}</p>
      <div class="buttons">
        <Button kind="primary" onclick={join} disabled={!setupKey.trim() || !!busy}>{busy === "join" ? t("Joining…") : t("Join")}</Button>
        <Button onclick={check} disabled={!!busy}>{t("Check this computer can reach it")}</Button>
      </div>
      <Wait on={busy === "check"} what={t("Checking that this computer can reach InCentru Cloud")} />
      <Wait on={busy === "join"} what={t("Asking InCentru Cloud to add this computer")} />
      {#if checked}<pre role="status">{checked}</pre>{/if}
    </section>

    <section class="panel" aria-labelledby="adds">
      <h2 id="adds">{t("What the cloud adds")}</h2>
      <p>{t("incentru already works on its own, on this computer. InCentru Cloud adds what a team needs on top of it:")}</p>
      <ul>
        <li>{t("Workflows that run on a schedule or a form, without spending AI usage")}</li>
        <li>{t("Pages your colleagues can use, with approvals")}</li>
        <li>{t("Many machines, one team, one audit log")}</li>
      </ul>
      <p class="quiet">{t("Your data and passwords stay on your machines, as they do now.")}</p>
      <div class="buttons">
        <Button href={o.waitlist}>{t("Join the waitlist")}</Button>
        <Button kind="quiet" href={o.cloud_page}>{t("Read about InCentru Cloud")}</Button>
      </div>
    </section>
  {/if}

  <CloudFolds enrolled={o.enrolled} {name} onleft={load} />
{/if}

<style>
  .panel{align-items:flex-start;max-width:760px}
  .panel p{max-width:75ch}
  .panel :global(dl){width:100%}
  ul{padding-left:14px;list-style:disc;display:flex;flex-direction:column;gap:3px}
  .field{display:flex;flex-direction:column;gap:4px;width:100%;max-width:460px;font-weight:500}
  .field .quiet{font-weight:400}
  .choice{display:flex;align-items:flex-start;gap:8px;cursor:pointer}
  .top{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px 16px;width:100%}
  .about{flex:1 1 320px;display:flex;flex-direction:column;gap:2px}
  pre{font-size:var(--f-2);white-space:pre-wrap;overflow-wrap:anywhere}
</style>
