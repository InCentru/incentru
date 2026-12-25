<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Reach from "../parts/Reach.svelte";
  import ToSettings from "../parts/ToSettings.svelte";

  interface Machine { client_host: string }
  interface Addresses { addresses?: string[]; approval_devices?: number }
  interface Link { url: string; qr?: string }

  let machine = $state<Machine | null>(null);
  let addresses = $state<Addresses | null>(null);
  let error = $state("");
  let problem = $state("");
  let busy = $state("");

  let address = $state("");
  let phoneLink = $state<Link | null>(null);
  let otherLink = $state<Link | null>(null);
  let devices = $state(0);

  const options = $derived(
    machine?.client_host && !(addresses?.addresses || []).includes(machine.client_host)
      ? [machine.client_host, ...(addresses?.addresses || [])]
      : addresses?.addresses || [],
  );

  async function load() {
    try {
      const [m, a] = await Promise.all([
        get<Machine>("/api/machine"),
        get<Addresses>("/api/machine/addresses").catch(() => null),
      ]);
      machine = m;
      addresses = a;
      address = m.client_host || "";
      devices = a?.approval_devices || 0;
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(load);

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

  const saveAddress = (host: string) => run("address", async () => {
    const r = await put<{ client_host?: string }>("/api/machine/address", { host });
    toast(r.client_host ? t("The Client also listens on {address}", { address: r.client_host }) : t("The Client listens on this computer only"));
    if (machine) machine.client_host = r.client_host || "";
    address = r.client_host || "";
  });

  const showCode = () => run("code", async () => {
    phoneLink = await post<Link>("/api/machine/address/link", { scope: "approvals" });
  });

  const makeLink = () => run("link", async () => {
    otherLink = await post<Link>("/api/machine/address/link");
  });

  const signOut = () => run("signout", async () => {
    const r = await api<{ signed_out: number }>("DELETE", "/api/machine/address/sessions?scope=approvals");
    toast(r.signed_out ? tn(r.signed_out, "{n} phone signed out", "{n} phones signed out") : t("No phone was signed in"));
    devices = 0;
  });

  async function copy(text: string) {
    toast((await copyText(text)) ? t("Copied") : t("Couldn't copy"), false);
  }
</script>

<ToSettings />
<PageHeader title={t("How to reach you")} line={t("Choose how you hear about what can't wait, and about the rest.")} />

{#if error}
  <ErrorBox text={error} />
{:else if !machine}
  <p>{t("Loading…")}</p>
{:else}
  {#if problem}<ErrorBox text={problem} />{/if}

  <Reach />

  <section class="panel" aria-labelledby="phone">
    <h2 id="phone">{t("Approve from your phone")}</h2>
    <p>{t("Approve or reject changes from your phone, on the same network as this computer. The phone sees only the changes waiting for you, nothing else.")}</p>
    {#if options.length}
      <div class="row">
        <select class="in" bind:value={address} aria-label={t("Address of this computer on your network")}>
          {#each options as ip (ip)}<option value={ip}>{ip}</option>{/each}
        </select>
        <Button onclick={() => saveAddress(address)} disabled={!!busy}>{t("Save")}</Button>
      </div>
      {#if !machine.client_host}<p class="quiet">{t("Choose the address this computer has on your network, then save.")}</p>{/if}
    {:else}
      <p class="quiet">{t("This computer has no address on a home or office network right now. If it has one this list misses, type it under Open from another device.")}</p>
    {/if}
    {#if machine.client_host}
      <Button kind="primary" onclick={showCode} disabled={!!busy}>{t("Show a code for your phone")}</Button>
    {/if}
    {#if phoneLink}
      <div class="link" role="status">
        {#if phoneLink.qr}<img src={phoneLink.qr} alt={t("A code to scan with your phone's camera")} width="240" height="240" />{/if}
        <p>{t("Scan it with your phone's camera. It works once, for 10 minutes.")}</p>
        <p class="quiet">{t("Or open this link on the phone:")}</p>
        {@render url(phoneLink.url)}
      </div>
    {/if}
    <p class="count">{t("Phones that can approve")}: <strong>{devices}</strong></p>
    <div><Button kind="quiet" onclick={signOut} disabled={!devices || !!busy}>{t("Sign them all out")}</Button></div>
    <p class="quiet">{t("Anyone on this network who can see its traffic could see what you approve. Use it on your home or office network, not on public Wi-Fi.")}</p>
  </section>

  <section class="panel" aria-labelledby="other">
    <h2 id="other">{t("Open from another device")}</h2>
    <p>{t("The Client listens on this computer only. To open it from another device, give an address this computer has on a network you trust. Leave it empty to keep it here.")}</p>
    <div class="row">
      <input class="in" type="text" bind:value={address} placeholder="192.168.1.20" list="addresses"
        aria-label={t("Address of this computer")} spellcheck="false" autocomplete="off" />
      <datalist id="addresses">{#each addresses?.addresses || [] as ip (ip)}<option value={ip}></option>{/each}</datalist>
      <Button onclick={() => saveAddress(address.trim())} disabled={!!busy}>{t("Save")}</Button>
    </div>
    <p class="quiet">{t("Anyone on that network with a link can see your data in full, and the connection is not encrypted. Each link works once.")} {t("A link made here opens everything; a code from Approve from your phone opens only the changes waiting for you.")}</p>
    {#if machine.client_host}
      <div><Button onclick={makeLink} disabled={!!busy}>{t("Make a link for another device")}</Button></div>
    {/if}
    {#if otherLink}
      <div class="link" role="status">
        <p class="quiet">{t("Open it on the other device within 10 minutes. It works once.")}</p>
        {@render url(otherLink.url)}
      </div>
    {/if}
  </section>
{/if}

{#snippet url(link: string)}
  <div class="url"><code>{link}</code><Button onclick={() => copy(link)}>{t("Copy")}</Button></div>
{/snippet}

<style>
  .panel{display:flex;flex-direction:column;align-items:flex-start;gap:16px;max-width:760px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .panel p{max-width:65ch;margin:0}
  h2{font-size:20px;font-weight:600}
  .quiet{color:var(--text-2);font-size:15px}
  .row{display:flex;flex-wrap:wrap;gap:12px;width:100%}
  .row :global(.in){flex:1 1 240px;width:auto}
  .link{display:flex;flex-direction:column;align-items:flex-start;gap:10px}
  .url{display:flex;flex-wrap:wrap;align-items:center;gap:12px}
  code{font-family:var(--mono);font-size:15px;overflow-wrap:anywhere}
  .count strong{font-weight:600}
</style>
