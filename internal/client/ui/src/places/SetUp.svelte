<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { fullAddress } from "../lib/address";
  import { get, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { canSignIn, openWindow } from "../lib/signin";
  import { app, refreshOverview, toast } from "../lib/store.svelte";
  import type { ConnectorInfo, TestResult as Result } from "../lib/systemtypes";
  import type { Connection } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SetupSteps from "../parts/SetupSteps.svelte";
  import SystemForm from "../parts/SystemForm.svelte";
  import TestResult from "../parts/TestResult.svelte";
  import { freeName, NAME, WEBSITE } from "./systems";

  const key = $derived(app.route.arg || "");
  const website = $derived(key === WEBSITE);
  let connector = $state<ConnectorInfo | null>(null);
  let taken = $state<string[]>([]);
  let error = $state("");
  let loaded = $state(false);

  async function load() {
    error = "";
    loaded = false;
    try {
      const [all, have] = await Promise.all([
        get<ConnectorInfo[] | null>("/api/connectors"),
        get<Connection[] | null>("/api/connections").catch(() => []),
      ]);
      connector = (all || []).find((c) => c.key === key) || null;
      taken = (have || []).map((c) => c.name);
      name = website ? "" : freeName(key, taken);
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
  }
  $effect(() => {
    void app.routeId;
    void key;
    untrack(load);
  });

  let form = $state<SystemForm>();
  let name = $state("");
  let naming = $state(false);
  let address = $state("");
  let result = $state<Result | null>(null);
  let busy = $state("");
  let problem = $state("");

  const title = $derived(website ? t("the website") : connector?.name || key);
  const oneButton = $derived(!!connector?.sign_in && !!connector?.sign_in_fields?.length && canSignIn());

  const hostName = (v: string) => {
    try {
      return new URL(fullAddress(v)).hostname.replace(/^www\./, "");
    } catch {
      return "";
    }
  };
  // The name a website gets follows its address until the person changes it.
  const shownName = $derived(website && !naming ? freeName(hostName(address) || "website", taken) : name);

  function nameProblem(): string {
    const v = shownName.trim();
    if (!v) return t("Required.");
    if (!NAME.test(v)) return t("Use lower-case letters, digits, - and _, starting with a letter or digit.");
    if (taken.includes(v)) return t("A system is already called {name}.", { name: v });
    return "";
  }

  function body() {
    if (website) return { name: shownName, connector: WEBSITE, set: { addresses: fullAddress(address) }, secrets: {} };
    const d = form!.draft();
    return { name: shownName.trim(), connector: key, set: d.set, secrets: d.secrets, sign_in: d.sign_in };
  }

  function ready(): boolean {
    problem = nameProblem();
    if (problem) {
      naming = true;
      return false;
    }
    if (website) {
      if (!hostName(address)) {
        problem = t("Type the website's address, such as example.org.");
        return false;
      }
      return true;
    }
    return form!.validate();
  }

  async function check() {
    if (!ready()) return;
    busy = "check";
    result = null;
    try {
      result = await post<Result>("/api/connections/test", body());
    } catch (e) {
      problem = (e as Error).message;
    }
    busy = "";
  }

  // add signs in first when the system signs in with a button and nothing was pasted, so one
  // press is enough; then it saves the system, checks it and shows its page.
  async function add() {
    const d = website ? null : form!.draft();
    if (oneButton && d && !d.sign_in && !Object.keys(d.secrets).length) {
      // The sign-in window opens inside the click, or the browser blocks it.
      const win = openWindow();
      busy = "add";
      const ok = await form!.signInNow(win);
      busy = "";
      if (!ok) return;
    }
    if (!ready()) return;
    busy = "add";
    problem = "";
    try {
      const saved = await post<{ name?: string }>("/api/connections", body());
      const as = saved?.name || shownName;
      await post(`/api/connections/${encodeURIComponent(as)}/test`, {}).catch(() => {});
      window.App?.connectionsChanged();
      refreshOverview().catch(() => {});
      toast(t("{name} is added.", { name: as }));
      location.hash = to("connections", as);
    } catch (e) {
      problem = (e as Error).message;
    }
    busy = "";
  }
</script>

<PageHeader title={website ? t("Add a website") : t("Add {system}", { system: title })} line={website ? t("Type its address. incentru tells you when it stops answering, its certificate or domain is about to run out, or a link breaks.") : connector?.description}>
  {#snippet picture()}<Mark url={connector?.logo} label={website ? "www" : title} size={48} />{/snippet}
  <Button href="#connect">{t("All systems")}</Button>
</PageHeader>

{#if error}<ErrorBox text={error} />{/if}
{#if loaded && !connector}
  <ErrorBox text={t("There is no system called {name} on this computer.", { name: key })} />
{:else if connector}
  <div class="cols">
    <section class="panel" aria-label={title}>
      {#if website}
        <label class="field">
          <span class="label">{t("The website's address")}</span>
          <input class="input" type="url" inputmode="url" bind:value={address} placeholder={t("example.org")} autocomplete="off" spellcheck="false" />
        </label>
      {:else}
        {#key connector}<SystemForm bind:this={form} {connector} mode="new" name={shownName} onchange={() => (result = null)} />{/key}
      {/if}

      <details class="more" open={naming} ontoggle={(e) => (naming = (e.currentTarget as HTMLDetailsElement).open || naming)}>
        <summary>{t("More")} · {t("It will be called {name}", { name: shownName || "…" })}</summary>
        <label class="field">
          <span class="label">{t("Name")}</span>
          <input class="input" value={shownName} oninput={(e) => { naming = true; name = (e.currentTarget as HTMLInputElement).value; }} autocomplete="off" autocapitalize="off" spellcheck="false" />
          <span class="help">{t("AI tools and your tasks pick this system by its name. Lower-case letters, digits, - and _.")}</span>
        </label>
      </details>

      {#if result}<TestResult {result} />{/if}
      {#if problem}<ErrorBox text={problem} />{/if}

      <div class="buttons">
        <Button kind="primary" size="large" disabled={!!busy} onclick={add}>
          {busy === "add" ? t("Working…") : oneButton && !website ? connector.sign_in || t("Add {system}", { system: title }) : t("Add {system}", { system: title })}
        </Button>
        <Button disabled={!!busy} onclick={check}>{busy === "check" ? t("Checking…") : t("Check it")}</Button>
      </div>
    </section>
    {#if !website}<aside class="panel side"><SetupSteps {connector} /></aside>{/if}
  </div>
{/if}

<style>
  .cols{display:flex;flex-wrap:wrap;gap:20px;align-items:flex-start}
  .panel{flex:2 1 480px;display:flex;flex-direction:column;gap:20px;padding:28px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .side{flex:1 1 280px}
  .field{display:flex;flex-direction:column;gap:6px}
  .label{font-size:15px;font-weight:500}
  .input{height:48px;padding:0 14px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2);color:var(--text);font:inherit}
  .help{font-size:13px;color:var(--text-2)}
  .more summary{cursor:pointer;color:var(--text-2);font-size:15px}
  .more[open] summary{margin-bottom:12px}
  .buttons{display:flex;flex-wrap:wrap;gap:10px}
</style>
