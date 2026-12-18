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
  import PageHeader from "../parts/PageHeader.svelte";
  import ToSettings from "../parts/ToSettings.svelte";

  interface Cloud {
    enrolled: boolean; org_id?: string; agent_id?: string; agent_name?: string; control_plane?: string;
    import_default: boolean; imports_undecided: number; import_blocked?: string; cloud_page: string; waitlist: string;
  }
  interface Node { on: boolean; status: string; problem?: string; command?: string }
  interface Joined { admins_code?: string; next?: string }

  let o = $state<Cloud | null>(null);
  let node = $state<Node | null>(null);
  let joined = $state<Joined | null>(null);
  let error = $state("");
  let problem = $state("");
  let busy = $state("");
  let setupKey = $state("");
  let computerName = $state("");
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
    checked = t("Checking…");
    try {
      const r = await post<{ ok: boolean; target: string; text: string }>("/api/preflight", { setup_key: setupKey.trim() });
      checked = (r.ok ? t("This computer can reach {target}.", { target: r.target }) : t("This computer cannot reach {target} as it should:", { target: r.target })) + "\n" + r.text;
    } catch (e) {
      checked = "";
      throw e;
    }
  });

  const join = () => run("join", async () => {
    try {
      joined = await post<Joined>("/api/join", { setup_key: setupKey.trim(), name: computerName.trim() });
      toast(t("Joined."));
      await load();
    } finally {
      setupKey = "";
    }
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

<ToSettings />
<PageHeader title={t("InCentru Cloud")} line={t("For organisations: shared approvals, many servers, one record of everything.")} />

{#if onServer()}
  <HereOnly />
{:else if error}
  <ErrorBox text={error} />
{:else if !o}
  <p>{t("Loading…")}</p>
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
          <div class="seg" role="group" aria-label={t("Stay connected")}>
            <button type="button" aria-pressed={node.on} disabled={!!node.problem || !!busy} onclick={() => stay(true)}>{t("On")}</button>
            <button type="button" aria-pressed={!node.on} disabled={!!node.problem || !!busy} onclick={() => stay(false)}>{t("Off")}</button>
          </div>
        </div>
        <p class="quiet">{node.status}</p>
        {#if node.problem}<p class="quiet">{node.problem}</p>{/if}
        {#if node.command}<details><summary>{t("Details")}</summary><pre>{node.command}</pre></details>{/if}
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
      <p class="quiet">{t("What the AI can't see then follows the organisation’s settings, never looser than this computer’s minimum.")}</p>
      <div class="buttons">
        <Button kind="primary" onclick={join} disabled={!setupKey.trim() || !!busy}>{busy === "join" ? t("Joining…") : t("Join")}</Button>
        <Button onclick={check} disabled={!!busy}>{t("Check this computer can reach it")}</Button>
      </div>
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
  .panel{display:flex;flex-direction:column;align-items:flex-start;gap:16px;max-width:760px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .panel p{margin:0;max-width:65ch}
  .panel :global(dl){width:100%}
  h2{font-size:20px;font-weight:600}
  .quiet{color:var(--text-2);font-size:15px}
  ul{margin:0;padding-left:20px;display:flex;flex-direction:column;gap:6px}
  .field{display:flex;flex-direction:column;gap:8px;width:100%;max-width:480px;font-weight:500}
  .field .quiet{font-weight:400}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
  .top{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:14px 24px;width:100%}
  .about{flex:1 1 320px;display:flex;flex-direction:column;gap:6px}
  .seg{display:inline-flex;border:1px solid var(--border-strong);border-radius:12px;overflow:hidden}
  .seg button{min-height:44px;padding:0 20px;border:0;background:transparent;font:inherit;font-size:15px;cursor:pointer}
  .seg button[aria-pressed="true"]{background:var(--primary);color:var(--on-primary)}
  .seg button:disabled{opacity:.55;cursor:default}
  pre{margin:0;font-family:var(--mono);font-size:14px;white-space:pre-wrap;overflow-wrap:anywhere}
</style>
