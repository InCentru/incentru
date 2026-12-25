<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { get } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import type { ConnectorInfo } from "../lib/systemtypes";
  import type { Connection } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ConnectOne from "../parts/ConnectOne.svelte";
  import EmailSetup from "../parts/EmailSetup.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SetupSteps from "../parts/SetupSteps.svelte";
  import { newCheckUp } from "./checkup";
  import { WEBSITE } from "./systems";

  const key = $derived(app.route.arg || "");
  const website = $derived(key === WEBSITE);
  const mail = $derived(key === "smtp" || key === "mailbox");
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

  const title = $derived(website ? t("the website") : connector?.name || key);

  function added(as: string) {
    toast(t("{name} is added.", { name: as }));
    // A website is checked at once: its address is all that needs.
    location.hash = website ? newCheckUp(as) : to("connections", as);
  }
</script>

<PageHeader title={website ? t("Add a website") : t("Add {system}", { system: title })} line={website ? t("Type its address. incentru tells you when it stops answering, its certificate or domain is about to run out, or a link breaks.") : connector?.description}>
  {#snippet picture()}<Mark url={connector?.logo} label={website ? "www" : title} size={48} />{/snippet}
  <Button href="#connect">{t("All systems")}</Button>
</PageHeader>

{#if error}<ErrorBox text={error} />{/if}
{#if loaded && !connector}
  <ErrorBox text={t("There is no system called {name} on this computer.", { name: key })} />
{:else if connector && mail}
  {#key connector}<EmailSetup reading={key === "mailbox"} {byHand} />{/key}
{:else if connector}
  <div class="cols">
    {#key connector}<ConnectOne {connector} {taken} ondone={added} />{/key}
    {#if !website}<aside class="panel side"><SetupSteps {connector} /></aside>{/if}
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

<style>
  .cols{display:flex;flex-wrap:wrap;gap:20px;align-items:flex-start}
  .panel{display:flex;flex-direction:column;gap:20px;padding:28px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .hand{display:flex;flex-direction:column;gap:24px}
  .side{flex:1 1 280px}
</style>
