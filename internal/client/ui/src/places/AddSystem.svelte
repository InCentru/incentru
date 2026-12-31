<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { setSites } from "../lib/draft";
  import { t } from "../lib/i18n";
  import { updateIntegration } from "../lib/integrationupdate";
  import { to } from "../lib/router";
  import { canSignIn, openWindow, signIn } from "../lib/signin";
  import { app, refreshOverview, toast } from "../lib/store.svelte";
  import type { ConnectorInfo } from "../lib/systemtypes";
  import type { Connection } from "../lib/types";
  import { lookForUpdates, updatedNow, updates, updating } from "../lib/updateall.svelte";
  import Button from "../parts/Button.svelte";
  import Chip from "../parts/Chip.svelte";
  import EmailSetup from "../parts/EmailSetup.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Found from "../parts/Found.svelte";
  import Mark from "../parts/Mark.svelte";
  import NeedsNewer from "../parts/NeedsNewer.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import UpdateAll from "../parts/UpdateAll.svelte";
  import { looksLikeEmail } from "./email";
  import { looksLikeAddress } from "./recognise";
  import { looksLikeAddresses } from "./sites";
  import MarketplaceProblem from "./MarketplaceProblem.svelte";
  import { Marketplace } from "./marketplace.svelte";
  import { families, pickable, picks, type Pick } from "./picker";
  import { freeName, WEBSITE } from "./systems";
  import Wait from "../parts/Wait.svelte";

  let connectors = $state<ConnectorInfo[]>([]);
  const market = new Marketplace();
  let have = $state<Connection[]>([]);
  let loaded = $state(false);
  let error = $state("");

  async function load() {
    error = "";
    // What is on this computer is shown without waiting for the marketplace.
    const listed = market.load();
    try {
      const [c, h] = await Promise.all([
        get<ConnectorInfo[] | null>("/api/connectors"),
        get<Connection[] | null>("/api/connections").catch(() => []),
      ]);
      connectors = c || [];
      have = h || [];
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
    await listed;
  }
  // The list above brings the newest list of versions, so what can be updated is asked after it.
  $effect(() => {
    void app.routeId;
    untrack(() => void load().then(() => lookForUpdates()));
  });
  // Once everything is updated, the rows say what is here now.
  const over = $derived(updates().run.state === "done");
  $effect(() => {
    if (over) untrack(() => loaded && void load());
  });

  const oneButton = (c: ConnectorInfo) => !!c.sign_in && canSignIn(c);
  const all = $derived(picks(connectors, market.entries, have, oneButton));
  let query = $state("");
  let family = $state("");
  // The address being looked at: only once the person asks, never while they type.
  let looked = $state("");
  const isEmail = $derived(looksLikeEmail(query));
  const isAddress = $derived(isEmail || looksLikeAddress(query));
  const shown = $derived(pickable(all, query, family));

  // Several addresses at once are a list of websites, which has a page of its own.
  function many(text: string): boolean {
    if (!looksLikeAddresses(text)) return false;
    setSites(text);
    location.hash = "#add-sites";
    return true;
  }
  function paste(e: ClipboardEvent) {
    if (many(e.clipboardData?.getData("text") || "")) e.preventDefault();
  }

  let busy = $state("");
  let failed = $state<Record<string, string>>({});

  // direct tells whether signing in is all a system needs: every setting it requires is one the
  // sign-in fills or has a value already.
  function direct(c: ConnectorInfo): boolean {
    const filled = new Set(c.sign_in_fields || []);
    return (c.fields || []).every((f) => !f.required || filled.has(f.name) || (f.default !== undefined && f.default !== null));
  }

  async function run(key: string, work: () => Promise<void>) {
    busy = key;
    delete failed[key];
    try {
      await work();
    } catch (e) {
      failed[key] = (e as Error).message;
    }
    busy = "";
  }

  // signInNow adds a system with one button: sign in, save, check, then show its page.
  function signInNow(p: Pick) {
    const c = connectors.find((x) => x.key === p.key);
    if (!c || !direct(c)) {
      location.hash = to("connect", p.key);
      return;
    }
    const win = openWindow();
    run(p.key, async () => {
      const name = freeName(p.key, have.map((h) => h.name));
      const handle = await signIn(c.key, "", {}, win);
      const saved = await post<{ name?: string }>("/api/connections", { name, connector: c.key, set: {}, secrets: {}, sign_in: handle });
      const as = saved?.name || name;
      await post(`/api/connections/${encodeURIComponent(as)}/test`, {}).catch(() => {});
      refreshOverview().catch(() => {});
      toast(t("{name} is added.", { name: p.name }));
      location.hash = to("connections", as);
    });
  }

  // install brings a system from the marketplace to this computer, then sets it up.
  const install = (p: Pick) => run(p.key, async () => {
    await post("/api/integrations/install", { key: p.key, version: "" });
    location.hash = to("connect", p.key);
  });

  // update puts the marketplace's version in place of the one on this computer.
  const update = (p: Pick) => run(p.key, async () => {
    await updateIntegration(p.key, p.name);
    await load();
  });
</script>

<PageHeader title={t("Add a system")} line={t("What do you want to add?")}>
  <Button href="#add-sites">{t("Add many websites")}</Button>
</PageHeader>

{#if error}<ErrorBox text={error} />{/if}

<div class="filters">
  <form class="ask" onsubmit={(e) => { e.preventDefault(); if (many(query)) return; if (isAddress) looked = query.trim(); }}>
    <input class="in search" type="search" bind:value={query} oninput={() => (looked = "")} onpaste={paste} placeholder={t("Search, or type an address such as example.org")} aria-label={t("Search systems, or type an address")} autocomplete="off" autocapitalize="off" spellcheck="false" />
    {#if isAddress}<Button kind={looked ? "secondary" : "primary"} type="submit">{isEmail ? t("Set up this email") : t("See what is there")}</Button>{/if}
  </form>
  {#if !looked}
  <div class="chips" role="group" aria-label={t("Kind of system")}>
    <Chip label={t("All")} on={family === ""} onclick={() => (family = "")} />
    {#each families(all) as f (f.key)}
      <Chip label={t(f.label)} on={family === f.key} onclick={() => (family = family === f.key ? "" : f.key)} />
    {/each}
  </div>
  {/if}
</div>

{#if !looked}<UpdateAll />{/if}

{#if looked && isEmail}
  {#key looked}<EmailSetup given={looked} />{/key}
{:else if looked && loaded}
  <Found address={looked} taken={have.map((h) => h.name)} />
{:else if isAddress && !shown.length}
  <p class="note">{isEmail ? t("incentru finds the mail servers itself. It asks only the address's own domain and the mail service it names.") : t("incentru reads a few pages at this address to see which systems are there. It asks nobody else.")}</p>
{:else if loaded}
  <ul class="rows lines" aria-label={t("Systems you can add")}>
    {#each shown as p (p.key)}
      <li class="row">
        <Mark url={p.logo} label={p.name} />
        <div class="about">
          <h2>{p.name}</h2>
          {#if p.line}<p>{p.line}</p>{/if}
          {#if p.count}<p>{p.count === 1 ? t("You have one already.") : t("You have {n} already.", { n: p.count })}</p>{/if}
          {#if updatedNow(p.key)}<p>{t("Updated to version {version}.", { version: updatedNow(p.key)! })}</p>
          {:else if p.update}<p>{t("Update available: version {version}.", { version: p.update })}</p>{/if}
          {#if p.stays}<p>{p.stays}</p>{/if}
          {#if p.note}<p class="warn">{p.note}</p>{/if}
          {#if p.needsNewer}<NeedsNewer more={to("connect", p.key)} />{/if}
          {#if failed[p.key]}<ErrorBox text={failed[p.key]} />{/if}
        </div>
        <div class="buttons">
          {#if p.update && !updatedNow(p.key)}<Button disabled={!!busy || updating()} onclick={() => update(p)}>{busy === p.key ? t("Working…") : t("Update")}</Button>{/if}
          {#if p.key === WEBSITE}
            <Button href={to("connect", WEBSITE)}>{t("Add its address")}</Button>
          {:else if p.blocked}
            <!-- Nothing to press: the line above says why. -->
          {:else if !p.here}
            <Button disabled={!!busy} onclick={() => install(p)}>{busy === p.key ? t("Working…") : t("Set up")}</Button>
          {:else if p.signIn}
            <Button disabled={!!busy} onclick={() => signInNow(p)}>{busy === p.key ? t("Waiting for the sign-in…") : p.signIn}</Button>
          {:else}
            <Button href={to("connect", p.key)}>{t("Set up")}</Button>
          {/if}
          <Wait on={busy === p.key && !p.signIn} what={t("Downloading {name} from the marketplace", { name: p.name })} kinds={["install"]} />
        </div>
      </li>
    {:else}
      <li class="none">
        {#if market.problem && query.trim()}
          <MarketplaceProblem {market} />
        {:else if market.loading}
          <Wait what={t("Looking in the marketplace")} />
        {:else}
          {t("No system matches. Try another word.")}
        {/if}
      </li>
    {/each}
  </ul>
{/if}

<p class="foot">
  {t("Not in the list? Anything with a web address and an API can be connected.")}
  <a href={to("connect", "http")}>{t("Connect by address")}</a>
</p>

<Wait on={!loaded && !error && !looked && !isAddress} what={t("Reading which systems you can add")} />

<style>
  .filters{display:flex;flex-direction:column;gap:9px}
  .ask{display:flex;flex-wrap:wrap;gap:8px}
  .search{flex:1 1 300px;min-width:0;max-width:560px}
  .chips{display:flex;flex-wrap:wrap;gap:4px}
  .row{gap:6px 12px}
  .about{flex:1 1 300px;min-width:0;display:flex;flex-direction:column;color:var(--t2);font-size:var(--f-2)}
  h2{font-weight:500;color:var(--t1)}
  .warn{color:var(--wa)}
  .buttons{display:flex;gap:6px}
  .none{color:var(--t2)}
  .note,.foot{color:var(--t2)}
  .foot a{margin-left:4px}
</style>
