<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The first question: one field takes an address, the name of a system or an old script, and
  // says what is there before it asks for a sign-in.
  import { onMount } from "svelte";
  import { get, post } from "../../lib/api";
  import { setSettings } from "../../lib/draft";
  import { t } from "../../lib/i18n";
  import { at, type System } from "../../lib/script";
  import { canSignIn } from "../../lib/signin";
  import { app, tryCompany } from "../../lib/store.svelte";
  import type { ConnectorInfo, TestResult } from "../../lib/systemtypes";
  import type { Connection } from "../../lib/types";
  import Button from "../../parts/Button.svelte";
  import ConnectOne from "../../parts/ConnectOne.svelte";
  import ErrorBox from "../../parts/ErrorBox.svelte";
  import FoundAt from "../../parts/Found.svelte";
  import Icon from "../../parts/Icon.svelte";
  import Mark from "../../parts/Mark.svelte";
  import Slab from "../../parts/Slab.svelte";
  import { fitting, guideFor, holds, names, WORDS, type Guide } from "../firstrun";
  import { looksLikeAddress } from "../recognise";
  import MarketplaceProblem from "../MarketplaceProblem.svelte";
  import { Marketplace } from "../marketplace.svelte";
  import { pickable, picks } from "../picker";
  import Row from "./Row.svelte";
  import { first, read, removeScript, take } from "./state.svelte";
  import Wait from "../../parts/Wait.svelte";

  let { onnext, onleave }: { onnext: () => void; onleave: () => void } = $props();

  const MANY = 8;
  let connectors = $state.raw<ConnectorInfo[]>([]);
  const market = new Marketplace();
  let have = $state.raw<Connection[]>([]);
  let guides = $state.raw<Guide[]>([]);
  let problem = $state("");
  let typed = $state("");
  let word = $state("");
  // The address being looked at: only once the person asks, never while they type.
  let looked = $state("");
  // What the address had taken when it was looked at; the systems added there add theirs.
  let before = $state.raw<string[]>([]);
  let all = $state(false);
  let picker = $state<HTMLInputElement>();

  onMount(async () => {
    // Everything works without the guides and the marketplace.
    get<Guide[] | null>("/api/guides").then((l) => (guides = l || []), () => {});
    void market.load();
    const saved = first.saved;
    get<Connection[] | null>("/api/connections").then((l) => {
      have = l || [];
      if (saved !== first.saved || saved.step || added.length || saved.job || saved.ai || !empty || first.busy) return;
      saved.added = have.filter((c) => !c.demo).map(({ name }) => ({ name, holds: "" }));
      if (saved.added.length && app.route.arg !== "quick") onnext();
    }, () => {});
    await known().catch((e: Error) => (problem = e.message));
  });
  const known = async () => void (connectors = (await get<ConnectorInfo[] | null>("/api/connectors")) || []);

  const added = $derived(first.saved.added);
  const taken = $derived([...new Set([...have.map((c) => c.name), ...added.map((a) => a.name)])]);
  const systems = $derived(picks(connectors, market.entries, have, (c: ConnectorInfo) => !!c.sign_in && canSignIn(c)));
  const isAddress = $derived(looksLikeAddress(typed));
  const listed = $derived(word ? fitting(systems, word) : typed.trim() && !isAddress ? pickable(systems, typed, "") : []);
  const shown = $derived(all ? listed : listed.slice(0, MANY));
  const script = $derived(first.script);
  const nothing = $derived(!listed.length);
  // Somebody still typing is not told that nothing was found.
  let paused = $state(false);
  $effect(() => {
    paused = false;
    if ((!typed.trim() && !word) || isAddress || !nothing) return;
    const timer = setTimeout(() => (paused = true), 1000);
    return () => clearTimeout(timer);
  });
  const addressStart = $derived(/^(?:https?:\/\/)?[\p{L}\p{N}][\p{L}\p{N}.-]*$/iu.test(typed.trim()));
  const empty = $derived(!typed.trim() && !word && !script && !first.reading);

  // The row whose sign-in is open: a system's key, or a line of the script.
  let row = $state("");
  let form = $state.raw<ConnectorInfo | null>(null);
  let bringing = $state(false);
  let failed = $state("");

  /** open shows a system's sign-in under its row, and brings its integration first when it is not here. */
  async function open(id: string, key: string, given?: () => void) {
    if (row === id) {
      row = "";
      return;
    }
    row = id;
    form = null;
    failed = "";
    bringing = true;
    first.busy = true;
    try {
      if (!connectors.some((c) => c.key === key)) {
        await post("/api/integrations/install", { key, version: "" });
        await known();
      }
      given?.();
      if (row === id) form = connectors.find((c) => c.key === key) || null;
    } catch (e) {
      failed = (e as Error).message;
    }
    bringing = false;
    first.busy = false;
  }

  function keep(name: string, result?: TestResult) {
    first.saved.added = [...added, { name, holds: result?.works ? holds(result.counts) : "" }];
  }
  function connected(name: string, result?: TestResult) {
    keep(name, result);
    row = "";
    form = null;
    // The script's other lines may be served by the system just added.
    if (script) void read(script.src);
  }

  /** fromScript opens a sign-in with what the script holds already filled in. */
  function fromScript(sys: System, i: number) {
    const set = script?.view.Settings?.[i] || {};
    const lines: Record<string, number> = {};
    for (const [k, v] of Object.entries(set)) lines[k] = script?.view.Marks?.find((m) => m.Value === v)?.Lines[0] || sys.Lines[0];
    void open(`line-${i}`, sys.Key, () => setSettings(sys.Key, set, true, lines));
  }
  const canConnect = (sys: System) => !!sys.Key && sys.State !== "given" && !sys.Name && systems.some((p) => p.key === sys.Key && !p.blocked);
  const lineOf = (sys: System) => (sys.State === "given" ? t("You supply this file.") : at(sys.Lines));

  function ask(e: Event) {
    e.preventDefault();
    if (!isAddress) return;
    before = taken;
    looked = typed.trim();
  }
  function clear() {
    typed = "";
    word = "";
    looked = "";
    row = "";
    form = null;
    all = false;
    removeScript();
  }

  let opening = $state(false);
  async function lookAround() {
    opening = true;
    problem = "";
    try {
      await tryCompany();
      onleave();
    } catch (e) {
      problem = (e as Error).message;
    }
    opening = false;
  }
  const pictureOf = (key: string) => systems.find((p) => p.key === key)?.logo;
</script>

<div class="words">
  <h1 id="title" tabindex="-1">{t("What should incentru look after first?")}</h1>
  <p>{t("Type its address or its name. Or drop an old script here: incentru reads which systems it works with.")}</p>
</div>

<input hidden type="file" bind:this={picker} onchange={(e) => { void take(e.currentTarget.files?.[0]); e.currentTarget.value = ""; }} />
<form class={["ask", script && "file"]} onsubmit={ask}>
  {#if script || first.reading}
    <span class="chip"><Icon name="file" /><span>{script?.src.Name || first.reading}</span></span>
    <span class="gap"></span>
    {#if script}<Button size="small" kind="quiet" onclick={clear}>{t("Remove")}</Button>{/if}
  {:else}
    <Icon name="find" />
    <input type="text" bind:value={typed} oninput={() => { looked = ""; word = ""; row = ""; all = false; }} aria-label={t("An address, or the name of a system")} placeholder={t("example.org or helpdesk")} autocomplete="off" autocapitalize="off" spellcheck="false" />
    {#if empty}<Button size="small" onclick={() => picker?.click()}>{t("Choose a script")}</Button>
    {:else if isAddress && !looked}<Button size="small" kind="primary" type="submit">{t("See what is there")}</Button>
    {:else}<Button size="small" kind="quiet" onclick={clear}>{t("Clear")}</Button>{/if}
  {/if}
</form>
{#if problem || first.problem}<ErrorBox text={problem || first.problem} />{/if}

{#snippet signIn(category: string)}
  {#if failed}<ErrorBox text={failed} />
  {:else if bringing}<Wait what={t("Downloading it from the marketplace")} />
  {:else if form}
    {@const guide = guideFor(guides, form.key, category)}
    <ConnectOne connector={form} {taken} bare ondone={connected} />
    <p class="quiet">{t("incentru keeps the sign-in encrypted on this computer and never sends it anywhere else.")}</p>
    {#if guide}<p><a href={guide.url} target="_blank" rel="noopener noreferrer">{t("Step-by-step guide: {title}", { title: guide.title })}</a></p>{/if}
  {/if}
{/snippet}

{#if first.reading}
  <p class="quiet" role="status">{t("Reading {name} on this computer", { name: first.reading })}</p>
{:else if script}
  <section aria-label={t("It works with")}>
    <p class="quiet above">{script.view.Systems?.length ? t("{name} works with", { name: script.src.Name }) : t("incentru recognised no system in {name}. Go on, and choose them in the script's steps.", { name: script.src.Name })}</p>
    {#each script.view.Systems || [] as sys, i (i)}
      <Row title={sys.Is} line={lineOf(sys)} end={sys.Name ? t("Connected as {name}", { name: sys.Name }) : canConnect(sys) && row !== `line-${i}` ? t("Sign in") : ""}
        on={row === `line-${i}`} expands={canConnect(sys)} onclick={canConnect(sys) ? () => fromScript(sys, i) : undefined}>
        {#snippet picture()}<Mark url={pictureOf(sys.Key)} label={sys.Is} />{/snippet}
      </Row>
      {#if row === `line-${i}`}<div class="under">{@render signIn("")}</div>{/if}
    {/each}
  </section>
{:else if looked}
  <FoundAt address={looked} taken={before} inline onadded={(name, _key, result) => keep(name, result)} />
{:else if listed.length}
  <section aria-label={t("Systems")}>
    {#each shown as p (p.key)}
      <Row title={p.name} line={p.note || p.line} end={p.blocked || row === p.key ? "" : p.key === "website" ? t("Add") : t("Sign in")} on={row === p.key} expands
        disabled={p.blocked} onclick={() => open(p.key, p.key)}>
        {#snippet picture()}<Mark url={p.logo} label={p.name} />{/snippet}
      </Row>
      {#if row === p.key}<div class="under">{@render signIn(p.category)}</div>{/if}
    {/each}
  </section>
  {#if listed.length > shown.length}<div><Button onclick={() => (all = true)}>{t("Show all {n}", { n: listed.length })}</Button></div>{/if}
{:else if paused && !isAddress}
  {#if market.problem}
    <MarketplaceProblem {market} />
  {:else if market.loading}
    <Wait what={t("Looking in the marketplace")} />
  {:else}
    <p class="quiet" role="status">{addressStart ? t("Type the whole address, such as example.org") : t("Nothing goes by that name. Type its address, or pick one of these.")}</p>
  {/if}
{/if}

{#if !script && !first.reading && !looked && !listed.length}
  <p class="quiet kinds">{t("Not sure? Pick one:")}
    {#each WORDS as w (w.key)}<button type="button" class="link" onclick={() => { typed = ""; word = w.key; all = false; }}>{t(w.name)}</button>{" "}{/each}</p>
{/if}

{#if empty && !added.length}
  <section class="ways" aria-label={t("Other ways to start")}>
    <Row title={t("Look around first")} line={t("Example Org, an invented company on this computer: people, tickets, a website and a shop")}>
      {#snippet picture()}<Slab />{/snippet}
      {#snippet action()}<Button disabled={opening} onclick={lookAround}>{opening ? t("Working…") : t("Open it")}</Button>{/snippet}
    </Row>
    <Wait on={opening} what={t("Starting the systems of Example Org")} />
    <Row title={t("I have incentru on another computer")} line={t("Bring its setup here from the file you saved there")}>
      {#snippet picture()}<Icon name="box" />{/snippet}
      {#snippet action()}<Button href="#data/import">{t("Choose the file")}</Button>{/snippet}
    </Row>
  </section>
{/if}

{#if added.length || script}
  <div class="buttons">
    <Button kind={row ? "secondary" : "primary"} onclick={onnext}>{t("Go on")}</Button>
    {#if added.length && !empty}<Button kind="quiet" onclick={clear}>{t("Add another one")}</Button>{/if}
    {#if added.length}<span class="quiet" role="status">{added.length === 1 ? t("{name} is connected.", { name: added[0].name }) : t("{names} are connected.", { names: names(added.map((a) => a.name)) })}</span>{/if}
  </div>
{/if}

<style>
  .ask{display:flex;align-items:center;gap:10px;min-height:42px;padding:0 7px 0 12px;border:1px solid var(--ln2);border-radius:8px;color:var(--t2);transition:border-color var(--fast)}
  .ask:focus-within{border-color:var(--ac);box-shadow:0 0 0 1px var(--ac)}
  .file{padding-left:7px}
  .ask input{flex:1;min-width:0;height:40px;padding:0;border:0;background:none;color:var(--t1);font-size:15px;outline:none}
  .ask input::placeholder{color:var(--t3);opacity:1}
  @media (pointer:coarse){.ask input{height:44px;font-size:16px}.link{min-width:44px;min-height:44px}}
  .chip{display:inline-flex;align-items:center;gap:7px;min-width:0;min-height:28px;padding:0 10px 0 8px;border-radius:var(--r);background:var(--btn);color:var(--t1);font-family:var(--mono);overflow-wrap:anywhere}
  .gap{flex:1}
  .quiet{color:var(--t3)}
  .above{margin-bottom:10px}
  .kinds{max-width:62ch;line-height:1.9}
  .link{padding:0;border:0;background:none;color:var(--acl);font:inherit;cursor:pointer}
  .link:hover{text-decoration:underline}
  .link:not(:last-child)::after{content:",";color:var(--t3)}
  .under{display:flex;flex-direction:column;gap:8px;padding:8px 10px 14px 44px}
  @media (max-width:640px){.under{padding-left:8px}}
  .buttons{display:flex;flex-wrap:wrap;align-items:center;gap:6px 8px}
</style>
