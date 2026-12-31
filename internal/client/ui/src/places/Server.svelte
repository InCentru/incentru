<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { copyText } from "../lib/copies";
  import { sure } from "../lib/sure.svelte";
  import { onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { codeComplete, formatCode, readPairLink } from "../lib/pairing";
  import { to } from "../lib/router";
  import { isPlace, PLACE_KEYS, PLACES } from "../lib/serverplaces";
  import { app, listed, loadServers, toast, view } from "../lib/store.svelte";
  import { viewing, type PairedServer } from "../lib/target.svelte";
  import type { MySetup, NearbyServer, Overview, RoutineSummary } from "../lib/types";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import CopySetup from "../parts/CopySetup.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Facts from "../parts/Facts.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import ServerSetup from "./ServerSetup.svelte";
  import Wait from "../parts/Wait.svelte";

  type AIAddress = { url: string; owner: boolean; tools?: { id: string; name: string; last: string }[] };
  let ai = $state<Record<string, AIAddress>>({});
  let codes = $state<Record<string, string>>({});
  const aiPath = (s: PairedServer) => `/api/servers/${encodeURIComponent(s.id)}/api/ai-address`;
  async function loadAddress(s: PairedServer) {
    try {
      ai[s.id] = await get<AIAddress>(aiPath(s));
    } catch {
      delete ai[s.id];
    }
  }
  async function showCode(s: PairedServer) {
    try {
      const { code } = await post<{ code: string }>(aiPath(s) + "/code", {});
      codes[s.id] = code;
      setTimeout(() => { if (codes[s.id] === code) delete codes[s.id]; }, 600000);
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  async function copyAddress(url: string) {
    const copied = await copyText(url);
    toast(copied ? t("Copied") : t("Select the text and copy it yourself."), !copied);
  }
  async function disconnectTool(s: PairedServer, id: string) {
    try {
      await api("DELETE", aiPath(s) + "/tools/" + encodeURIComponent(id));
      await loadAddress(s);
    } catch (e) {
      toast((e as Error).message, true);
    }
  }

  const CODE_SHAPE = "XXXX-XXXX-XXXX-XXXX";

  const connecting = $derived(app.route.arg === "connect");
  const place = $derived(isPlace(app.route.arg) ? app.route.arg : null);

  // What this computer could copy to a server: only an app that may do everything there can.
  let mine = $state<MySetup | null>(null);
  let copying = $state("");
  const canCopy = (s: PairedServer) => s.reachable && !s.rights && !!mine?.systems;
  async function loadMine() {
    try {
      mine = await get<MySetup>("/api/servers/my-setup");
    } catch {
      mine = null; // the rest of the screen works without it
    }
  }
  let loaded = $state(viewing.servers.length > 0);
  let error = $state("");
  let busy = $state("");

  async function load() {
    try {
      await loadServers();
      for (const s of viewing.servers) if (s.reachable && !s.rights) void loadAddress(s);
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
  }
  onMount(() => { load(); loadMine(); });

  const status = (s: PairedServer) =>
    s.reachable ? (s.via === "relay" ? t("Connected over the internet") : t("Connected")) : s.last_seen ? t("Can't reach it, last seen {when}", { when: when(s.last_seen) }) : t("Can't reach it");

  async function disconnect(s: PairedServer) {
    if (!(await sure(t("Disconnect from {name}? This app stops reaching it. Nothing changes on the server, and you can connect again with a new code.", { name: s.name }), t("Disconnect")))) return;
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

<PageHeader back={place || connecting ? { href: to("server"), label: t("Server and team") } : undefined} title={t("Server and team")} line={t("Run routines day and night on a server, and share one incentru with your team.")} />

{#snippet places()}
  <ul class="tiles lines">
    {#each PLACE_KEYS as key (key)}
      <li><a class="tile whole" href={to("server", key)}>
        <span class="name">{t(PLACES[key].name)}</span>
        <span class="line">{t(PLACES[key].line)}</span>
        <Icon name="start" />
      </a></li>
    {/each}
  </ul>
{/snippet}

{#if place}
  <ServerSetup {place} />
{:else if connecting}
  {#if done}
    <section class="panel" aria-labelledby="done">
      <h2 id="done"><Dot state="ok" />{t("Connected to {name}", { name: done.server.name })}</h2>
      {#if done.systems !== undefined || done.routines !== undefined}
        <p class="quiet">
          {[
            done.systems !== undefined ? tn(done.systems, "{n} system", "{n} systems") : "",
            done.routines !== undefined ? tn(done.routines, "{n} routine", "{n} routines") : "",
          ].filter(Boolean).join(" · ")}
        </p>
      {/if}
      <div class="buttons">
        <Button kind="primary" onclick={() => done && view(done.server)}>{t("Open {name}", { name: done.server.name })}</Button>
        <Button onclick={startOver}>{t("Connect to another server")}</Button>
      </div>
      {#if mine && canCopy(done.server) && copying !== "no"}
        <CopySetup server={done.server} {mine} onclose={() => (copying = "no")} oncopied={loadMine} />
      {/if}
    </section>
  {:else}
    <form class="panel" onsubmit={(e) => { e.preventDefault(); connect(); }}>
      <h2>{t("Connect to a server")}</h2>
      <p class="quiet">{t("Whoever looks after the server gives you a pairing code, and its address if it isn't listed here. A code works once, for 10 minutes.")}</p>
      <p class="quiet">{t("On a NAS or in a container, the code is in the container's log. The address is the one you open the NAS with, without what follows the colon.")}</p>
      <div class="field" role="group" aria-labelledby="nearby-title">
        <span class="label" id="nearby-title">{t("On this network")}</span>
        {#if looking}
          <Wait what={t("Looking for servers on this network…")} />
        {:else if nearby.length}
          <ul class="nearby lines">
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
        <Button kind="primary" type="submit" disabled={!!busy || !address.trim() || !codeComplete(code)}>
          {busy === "connect" ? t("Connecting…") : t("Connect")}
        </Button>
      </div>
      <Wait on={busy === "connect"} what={t("Asking the server")} />
    </form>
  {/if}
{:else}
  {#if error}<ErrorBox text={error} />{/if}

  {#if !loaded}
    <Wait what={t("Reading your servers")} />
  {:else if viewing.servers.length}
    <ul class="list lines" aria-label={t("Your servers")}>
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
            {#if canCopy(s) && copying !== s.id}
              <Button label={t("Copy my setup to {name}", { name: s.name })} onclick={() => (copying = s.id)}>{t("Copy my setup")}</Button>
            {/if}
            <Button kind="quiet" disabled={busy === s.id} onclick={() => disconnect(s)}>{t("Disconnect")}</Button>
          </div>
          {#if s.reachable && !s.rights && ai[s.id]?.url}
            <div class="ai">
              <strong>{t("Address for AI tools")}</strong>
              <div class="buttons">
                <code>{ai[s.id].url}</code>
                <Button onclick={() => copyAddress(ai[s.id].url)}>{t("Copy")}</Button>
              </div>
              {#if ai[s.id].owner}
                <p>{t("Use a code only on this server’s sign-in page. It works once, within ten minutes.")}</p>
                <div class="buttons">
                  <Button onclick={() => showCode(s)}>{t("Show a code")}</Button>
                  {#if codes[s.id]}<code aria-live="polite">{codes[s.id]}</code>{/if}
                  <Button kind="quiet" onclick={() => loadAddress(s)}>{t("Refresh")}</Button>
                </div>
                {#each ai[s.id].tools || [] as tool (tool.id)}
                  <div class="buttons">
                    <span>{tool.name} · {when(tool.last)}</span>
                    <Button kind="quiet" onclick={() => disconnectTool(s, tool.id)}>{t("Disconnect")}</Button>
                  </div>
                {/each}
              {/if}
            </div>
          {/if}
          {#if mine && canCopy(s) && copying === s.id}
            <CopySetup server={s} {mine} onclose={() => (copying = "")} oncopied={loadMine} />
          {/if}
        </li>
      {/each}
    </ul>
    <div class="buttons"><Button kind="primary" href={to("server", "connect")}>{t("Connect to a server")}</Button></div>
    <section class="another" aria-labelledby="another">
      <h2 id="another">{t("Set up another server")}</h2>
      {@render places()}
    </section>
  {:else}
    <p class="why">{t("A server is a computer that is always on. With incentru on it, routines keep running when your own computer is off, and everyone on your team can use the same systems without each signing in to them.")}</p>
    <section class="another" aria-labelledby="where">
      <h2 id="where">{t("Where will incentru run?")}</h2>
      {@render places()}
    </section>
    <div class="buttons"><Button href={to("server", "connect")}>{t("I have a server: connect")}</Button></div>
  {/if}

  <a class="row" href={to("cloud")}>
    <span class="about">
      <strong>{t("InCentru Cloud")}</strong>
      <span>{t("Look after the incentru of every computer and server in your organisation from one place.")}</span>
    </span>
    <Icon name="start" />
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
  .ai { width: 100%; overflow-wrap: anywhere; display: grid; gap: .5rem; }
  .panel{align-items:flex-start;max-width:760px}
  .panel p{max-width:75ch}
  h2{display:flex;align-items:center;gap:7px;overflow-wrap:anywhere}
  .field{display:flex;flex-direction:column;gap:4px;width:100%;max-width:460px}
  label,.label{font-weight:500}
  .field > :global(button){align-self:flex-start}
  .nearby{width:100%}
  .nearby .about{flex:1 1 200px}
  .code{font-family:var(--mono);letter-spacing:.04em}
  .why{max-width:75ch}
  .another{display:flex;flex-direction:column;gap:7px}
  .tile .name{font-weight:500}
  .tile .line{color:var(--t2)}
  .tile :global(svg){width:14px;height:14px;margin-left:auto;color:var(--t3)}
  .about{flex:1 1 320px;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  strong{font-weight:500}
  .about > span{color:var(--t2);font-size:var(--f-2)}
  .state{display:flex;align-items:center;gap:7px}
  .row{display:flex;align-items:center;gap:12px;min-height:var(--row);padding:6px 0;border-block:1px solid var(--ln);color:var(--t1);text-decoration:none}
  .row:hover strong{color:var(--acl)}
  .row :global(svg){width:14px;height:14px;color:var(--t3)}
  .inner{display:flex;flex-direction:column;gap:14px;padding-top:6px}
  .detail{display:flex;flex-direction:column;gap:8px}
</style>
