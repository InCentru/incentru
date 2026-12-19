<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { codeComplete, formatCode, readPairLink } from "../lib/pairing";
  import { to } from "../lib/router";
  import { app, listed, loadServers, toast, view } from "../lib/store.svelte";
  import { viewing, type PairedServer } from "../lib/target.svelte";
  import type { NearbyServer, Overview, RoutineSummary } from "../lib/types";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Facts from "../parts/Facts.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";

  /** The commands that make a machine a server and show a pairing code, run there by its admin. */
  const COMMANDS = "sudo incentru server install\nsudo incentru server pair";
  const CODE_SHAPE = "XXXX-XXXX-XXXX-XXXX";

  const connecting = $derived(app.route.arg === "connect");
  let loaded = $state(viewing.servers.length > 0);
  let error = $state("");
  let busy = $state("");

  async function load() {
    try {
      await loadServers();
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
  }
  onMount(load);

  const status = (s: PairedServer) =>
    s.reachable ? (s.via === "relay" ? t("Connected over the internet") : t("Connected")) : s.last_seen ? t("Can't reach it, last seen {when}", { when: when(s.last_seen) }) : t("Can't reach it");

  async function disconnect(s: PairedServer) {
    if (!confirm(t("Disconnect from {name}? This app stops reaching it. Nothing changes on the server, and you can connect again with a new code.", { name: s.name }))) return;
    busy = s.id;
    try {
      const got = await api<{ servers: PairedServer[] | null }>("DELETE", `/api/servers/${encodeURIComponent(s.id)}`);
      listed(got.servers || []);
      toast(t("Disconnected from {name}.", { name: s.name }));
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = "";
    }
  }

  async function copy() {
    const copied = await copyText(COMMANDS);
    toast((copied) ? t("Copied") : t("Select the text and copy it yourself."), !copied);
  }

  // The connect form.
  let address = $state("");
  let code = $state("");
  let key = $state("");
  let failed = $state("");
  let done = $state<{ server: PairedServer; systems?: number; routines?: number } | null>(null);

  // Servers on the local network, found for the address field. Only a hint: the code still
  // proves which server answers.
  let nearby = $state<NearbyServer[]>([]);
  let looking = $state(false);
  let looked = false;

  async function lookAround() {
    looking = true;
    try {
      nearby = (await get<{ servers: NearbyServer[] | null }>("/api/servers/nearby")).servers || [];
    } catch {
      nearby = [];
    } finally {
      looking = false;
    }
  }
  $effect(() => {
    if (connecting && !done && !looked) {
      looked = true;
      lookAround();
    }
  });

  function pick(s: NearbyServer) {
    address = s.address;
    key = "";
    document.getElementById("server-code")?.focus();
  }

  function typedAddress(text: string) {
    const link = readPairLink(text);
    if (link) {
      address = link.address;
      code = link.code || code;
      key = link.key;
      return;
    }
    address = text;
    key = "";
  }

  async function connect() {
    busy = "connect";
    failed = "";
    try {
      const server = await post<PairedServer>("/api/servers/pair", { address: address.trim(), code, key: key || undefined });
      done = { server };
      address = code = key = "";
      loadServers().catch(() => {});
      // What the server has: asked of the server itself, through this app.
      const base = `/api/servers/${encodeURIComponent(server.id)}/api`;
      const [o, r] = await Promise.allSettled([get<Overview>(`${base}/overview`), get<RoutineSummary[] | null>(`${base}/routines`)]);
      done = {
        server,
        systems: o.status === "fulfilled" ? o.value.connections : undefined,
        routines: r.status === "fulfilled" ? (r.value || []).length : undefined,
      };
    } catch (e) {
      failed = (e as Error).message;
    } finally {
      busy = "";
    }
  }

  function startOver() {
    done = null;
    failed = "";
    lookAround();
  }
</script>

<PageHeader title={t("Server and team")} line={t("Run routines day and night on a server, and share one incentru with your team.")} />

{#if connecting}
  <a class="back" href={to("server")}><Icon name="back" size={18} />{t("Server and team")}</a>
  {#if done}
    <section class="panel" aria-labelledby="done">
      <h2 id="done"><Dot state="ok" size={12} />{t("Connected to {name}", { name: done.server.name })}</h2>
      {#if done.systems !== undefined || done.routines !== undefined}
        <p class="quiet">
          {[
            done.systems !== undefined ? tn(done.systems, "{n} system", "{n} systems") : "",
            done.routines !== undefined ? tn(done.routines, "{n} routine", "{n} routines") : "",
          ].filter(Boolean).join(" · ")}
        </p>
      {/if}
      <div class="buttons">
        <Button kind="primary" size="large" onclick={() => done && view(done.server)}>{t("Open {name}", { name: done.server.name })}</Button>
        <Button onclick={startOver}>{t("Connect to another server")}</Button>
      </div>
    </section>
  {:else}
    <form class="panel" onsubmit={(e) => { e.preventDefault(); connect(); }}>
      <h2>{t("Connect to a server")}</h2>
      <p class="quiet">{t("Whoever looks after the server gives you a pairing code, and its address if it isn't listed here. A code works once, for 10 minutes.")}</p>
      <div class="field" role="group" aria-labelledby="nearby-title">
        <span class="label" id="nearby-title">{t("On this network")}</span>
        {#if looking}
          <span class="quiet" role="status">{t("Looking for servers on this network…")}</span>
        {:else if nearby.length}
          <ul class="nearby">
            {#each nearby as s (s.address)}
              <li>
                <span class="about"><strong>{s.name}</strong><span>{s.address}</span></span>
                {#if s.paired}
                  <span class="quiet">{t("Already connected")}</span>
                {:else}
                  <Button onclick={() => pick(s)}>{t("Use this server")}</Button>
                {/if}
              </li>
            {/each}
          </ul>
          <Button kind="quiet" onclick={lookAround}>{t("Look again")}</Button>
        {:else}
          <span class="quiet">{t("None found. Type the server's address.")}</span>
          <Button kind="quiet" onclick={lookAround}>{t("Look again")}</Button>
        {/if}
      </div>
      <div class="field">
        <label for="server-address">{t("Server address")}</label>
        <input class="in" id="server-address" autocomplete="off" spellcheck="false" placeholder="192.168.1.20"
          value={address} oninput={(e) => typedAddress(e.currentTarget.value)} />
        {#if key}<span class="quiet">{t("The link also said which server to expect, so this app checks it is that one.")}</span>{/if}
      </div>
      <div class="field">
        <label for="server-code">{t("Pairing code")}</label>
        <input class="in code" id="server-code" autocomplete="off" spellcheck="false" autocapitalize="characters" placeholder={CODE_SHAPE}
          value={code} oninput={(e) => (code = e.currentTarget.value = formatCode(e.currentTarget.value))} />
      </div>
      {#if failed}<ErrorBox text={failed} />{/if}
      <div class="buttons">
        <Button kind="primary" size="large" type="submit" disabled={!!busy || !address.trim() || !codeComplete(code)}>
          {busy === "connect" ? t("Connecting…") : t("Connect")}
        </Button>
      </div>
    </form>
  {/if}
{:else}
  {#if error}<ErrorBox text={error} />{/if}

  {#if !loaded}
    <p class="quiet" role="status">{t("Loading…")}</p>
  {:else if viewing.servers.length}
    <ul class="list" aria-label={t("Your servers")}>
      {#each viewing.servers as s (s.id)}
        <li>
          <div class="about">
            <strong>{s.name}</strong>
            <span class="state"><Dot state={s.reachable ? "ok" : "warn"} />{status(s)}</span>
          </div>
          <div class="buttons">
            {#if viewing.server?.id === s.id}
              <Button onclick={() => view(null)}>{t("Back to this computer")}</Button>
            {:else}
              <Button onclick={() => view(s)}>{t("Open")}</Button>
            {/if}
            <Button kind="quiet" disabled={busy === s.id} onclick={() => disconnect(s)}>{t("Disconnect")}</Button>
          </div>
        </li>
      {/each}
    </ul>
    <div class="buttons"><Button kind="primary" size="large" href={to("server", "connect")}>{t("Connect to a server")}</Button></div>
  {:else}
    <section class="panel" aria-labelledby="why">
      <h2 id="why">{t("What a server is for")}</h2>
      <p>{t("A server is a computer that is always on, such as one in your office or in the cloud. With incentru on it, routines keep running when your own computer is off, and everyone on your team can use the same systems without each signing in to them.")}</p>
      <p>{t("Ask whoever looks after the server to run this, then type the code it shows here:")}</p>
      <div class="commands">
        <pre>{COMMANDS}</pre>
        <Button onclick={copy}>{t("Copy")}</Button>
      </div>
      <div class="buttons"><Button kind="primary" size="large" href={to("server", "connect")}>{t("Connect to a server")}</Button></div>
    </section>
  {/if}

  <a class="row" href={to("cloud")}>
    <span class="about">
      <strong>{t("InCentru Cloud")}</strong>
      <span>{t("Look after the incentru of every computer and server in your organisation from one place.")}</span>
    </span>
    <Icon name="start" size={20} />
  </a>

  {#if viewing.servers.length}
    <details class="fold">
      <summary>{t("Details")}</summary>
      <div class="inner">
        {#each viewing.servers as s (s.id)}
          <div class="detail">
            <strong>{s.name}</strong>
            <Facts facts={[
              { label: t("Address"), value: s.address },
              { label: t("Reachable"), value: s.relay ? t("From anywhere, through {host}", { host: s.relay }) : t("Only on the same network as the server") },
              { label: t("Server's key"), value: s.fingerprint },
            ]} />
          </div>
        {/each}
        {#if viewing.servers.some((s) => !s.relay)}
          <p class="quiet">{t("Whoever looks after a server can make it reachable from anywhere, through a relay that passes on encrypted traffic it can't read.")}</p>
        {/if}
        <p class="quiet">{t("This key should match the one the server shows. If they differ, disconnect and tell whoever looks after the server.")}</p>
      </div>
    </details>
  {/if}
{/if}

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;min-height:44px;margin:-8px 0 -16px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  .panel{display:flex;flex-direction:column;align-items:flex-start;gap:16px;max-width:760px;padding:28px 32px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .panel p{max-width:65ch}
  h2{display:flex;align-items:center;gap:12px;font-size:20px;font-weight:600;overflow-wrap:anywhere}
  .field{display:flex;flex-direction:column;gap:8px;width:100%;max-width:480px}
  label,.label{font-weight:500}
  .field > :global(button){align-self:flex-start}
  .nearby{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:12px}
  .nearby > li{display:flex;flex-wrap:wrap;align-items:center;gap:10px 16px;padding:12px 16px}
  .nearby > li + li{border-top:1px solid var(--border)}
  .nearby .about{flex:1 1 200px}
  .code{font-family:var(--mono);letter-spacing:.04em}
  .commands{display:flex;flex-wrap:wrap;align-items:center;gap:12px 20px;width:100%;padding:16px 20px;border:1px solid var(--border);border-radius:12px;background:var(--surface-2)}
  pre{flex:1 1 280px;margin:0;font-family:var(--mono);font-size:15px;line-height:1.7;white-space:pre-wrap;overflow-wrap:anywhere}
  .list{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .list > li{display:flex;flex-wrap:wrap;align-items:center;gap:14px 24px;padding:18px 24px}
  .list > li + li{border-top:1px solid var(--border)}
  .about{flex:1 1 320px;min-width:0;display:flex;flex-direction:column;gap:4px;overflow-wrap:anywhere}
  strong{font-size:17px;font-weight:600}
  .about > span{color:var(--text-2);font-size:15px}
  .state{display:flex;align-items:center;gap:8px}
  .row{display:flex;align-items:center;gap:16px;padding:18px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface);color:var(--text);text-decoration:none}
  .row:hover strong{text-decoration:underline}
  .row :global(svg){flex:none;color:var(--text-2)}
  .fold{border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .fold > summary{cursor:pointer;padding:18px 24px;font-size:18px;font-weight:600}
  .inner{display:flex;flex-direction:column;gap:20px;padding:0 24px 22px}
  .detail{display:flex;flex-direction:column;gap:10px}
</style>
