<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { fromScript } from "../lib/draft";
  import { onServer } from "../lib/target.svelte";
  import { app, toast } from "../lib/store.svelte";
  import type { ConnectorInfo } from "../lib/systemtypes";
  import type { Connection } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ConnectOne from "../parts/ConnectOne.svelte";
  import EmailSetup from "../parts/EmailSetup.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import NeedsNewer from "../parts/NeedsNewer.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SetupSteps from "../parts/SetupSteps.svelte";
  import { newCheckUp } from "./checkup";
  import { target, type Offer, type Target } from "./picker";
  import { WEBSITE } from "./systems";
  import Wait from "../parts/Wait.svelte";

  const key = $derived(app.route.arg || "");
  const website = $derived(key === WEBSITE);
  const mail = $derived(key === "smtp" || key === "mailbox");
  let connector = $state<ConnectorInfo | null>(null);
  let taken = $state<string[]>([]);
  // Where the system is: on this computer, or in the marketplace.
  let found = $state<Target | null>(null);
  let unreachable = $state(false);
  let working = $state(false);
  let error = $state("");
  let loaded = $state(false);

  async function load() {
    error = "";
    loaded = false;
    found = null;
    unreachable = false;
    try {
      const [all, have] = await Promise.all([
        get<ConnectorInfo[] | null>("/api/connectors"),
        get<Connection[] | null>("/api/connections").catch(() => []),
      ]);
      connector = (all || []).find((c) => c.key === key) || null;
      taken = (have || []).map((c) => c.name);
      if (!connector) {
        const market = await get<{ problem?: string; entries?: Offer[] | null }>("/api/integrations")
          .catch((e: Error) => ({ problem: e.message, entries: [] as Offer[] }));
        unreachable = !!market.problem;
        found = target(key, all || [], market.entries || []);
      }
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

  const pick = $derived(found?.pick);
  const title = $derived(website ? t("the website") : connector?.name || pick?.name || key);

  // install brings the system to this computer once the person asks for it: a link that opens
  // this page never does.
  async function install() {
    const wanted = key;
    working = true;
    error = "";
    try {
      await post("/api/integrations/install", { key: wanted, version: "" });
      if (wanted === key) await load();
    } catch (e) {
      if (wanted === key) error = (e as Error).message;
    }
    working = false;
  }

  function added(as: string) {
    toast(t("{name} is added.", { name: as }));
    if (!onServer() && fromScript(key)) { location.hash = "#script"; return; }
    // A website is checked at once: its address is all that needs.
    location.hash = website ? newCheckUp(as) : to("connections", as);
  }
</script>

<PageHeader title={website ? t("Add a website") : t("Add {system}", { system: title })} line={website ? t("Type its address. incentru tells you when it stops answering, its certificate or domain is about to run out, or a link breaks.") : connector?.description || pick?.line}>
  {#snippet picture()}<Mark url={connector?.logo || pick?.logo} label={website ? "www" : title} />{/snippet}
</PageHeader>

{#if error}<ErrorBox text={error} />{/if}
{#if loaded && !connector && found?.at === "offered"}
  <section class="panel offer">
    <p>{t("{name} is not on this computer yet. incentru gets it from the marketplace and checks its signature.", { name: title })}</p>
    <div><Button kind="primary" disabled={working} onclick={install}>{working ? t("Working…") : t("Set up")}</Button></div>
    <Wait on={working} what={t("Downloading {name} from the marketplace", { name: title })} kinds={["install"]} />
  </section>
{:else if loaded && !connector && found?.at === "blocked"}
  {#if pick?.needsNewer}
    <section class="panel offer"><NeedsNewer /></section>
  {:else}
    <ErrorBox text={pick?.note || ""} />
  {/if}
{:else if loaded && !connector && found}
  {#if unreachable}<p>{t("The marketplace can't be reached. Check this computer's internet connection and try again.")}</p>{/if}
  <ErrorBox text={t("There is no system called {name} on this computer.", { name: key })} />
{:else if connector && mail && !fromScript(key)}
  {#key connector}<EmailSetup reading={key === "mailbox"} {byHand} />{/key}
{:else if connector}
  <div class={{ split: !website }}>
    {#key connector}<ConnectOne {connector} {taken} ondone={added} />{/key}
    {#if !website}<aside class="pane"><SetupSteps {connector} /></aside>{/if}
  </div>
{/if}

{#snippet byHand()}
  {#if connector}
    <div class="hand">
      <SetupSteps {connector} />
      <ConnectOne {connector} {taken} bare ondone={added} />
    </div>
  {/if}
{/snippet}

<Wait on={!loaded && !error} what={t("Reading what this system needs")} />

<style>
  .offer{align-items:flex-start}
  .hand{display:flex;flex-direction:column;gap:16px}
</style>
