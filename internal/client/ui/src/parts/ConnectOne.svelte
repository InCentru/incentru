<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // ConnectOne adds one system: its address or its sign-in and settings, a check, and the button
  // that saves it. ondone gets the name it was saved under and what its first check found.
  import { onMount, untrack } from "svelte";
  import { NONE } from "../lib/clients";
  import { fullAddress } from "../lib/address";
  import { api } from "../lib/api";
  import { onServer } from "../lib/target.svelte";
  import { takeSettings } from "../lib/draft";
  import { t } from "../lib/i18n";
  import { canSignIn, openWindow } from "../lib/signin";
  import { answers, ask, client, refreshOverview } from "../lib/store.svelte";
  import type { ConnectorInfo, TestResult as Result } from "../lib/systemtypes";
  import { freeName, NAME, siteName, WEBSITE } from "../places/systems";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import SystemForm from "./SystemForm.svelte";
  import TestResult from "./TestResult.svelte";

  let { connector, taken, bare = false, short = $bindable(false), ondone }: {
    connector: ConnectorInfo;
    /** The names other systems already have. */
    taken: string[];
    /** Drawn without its own panel, inside another. */
    bare?: boolean;
    /** Whether the form asks only for the user name and the password, because a script said the rest. */
    short?: boolean;
    ondone: (name: string, result?: Result) => void;
  } = $props();
  const key = $derived(connector.key);
  const website = $derived(key === WEBSITE);

  // What an address the person typed already said of the system.
  const given = untrack(() => takeSettings(onServer() ? "" : connector.key));

  // Only a form can say that it is short, and the one shown before may have been.
  untrack(() => (short = false));

  let form = $state<SystemForm>();
  // byHand is set once the person types the sign-in details instead of using the button.
  let byHand = $state(given.byHand);
  let signing = $state(false);
  let name = $state(untrack(() => (website ? "" : freeName(key, taken))));
  let naming = $state(false);
  let address = $state(String(given.set.addresses ?? ""));
  let result = $state<Result | null>(null);
  // anyway is set once a check before adding failed: the next press adds the system as it is.
  let anyway = $state(false);
  let busy = $state("");
  let problem = $state("");

  const title = $derived(website ? t("the website") : connector?.name || key);
  const oneButton = $derived(!!connector?.sign_in && !!connector?.sign_in_fields?.length && canSignIn(connector) && !byHand);

  const hostName = (v: string) => {
    try {
      return new URL(fullAddress(v)).hostname.replace(/^\[|\]$/g, "");
    } catch {
      return "";
    }
  };
  // The name a website gets follows its address until the person changes it.
  const shownName = $derived(website && !naming ? freeName(siteName(hostName(address)), taken) : name);

  function nameProblem(): string {
    const v = shownName.trim();
    if (!v) return t("Required.");
    if (!NAME.test(v)) return t("Use lower-case letters, digits, - and _, starting with a letter or digit.");
    if (taken.includes(v)) return t("A system is already called {name}.", { name: v });
    return "";
  }

  // The client the screens show is the one a new system is most likely for.
  let under = $state(untrack(() => (client() === NONE ? "" : client())));
  const clients = $derived(answers().clients || []);
  onMount(() => void ask("clients", "/api/clients").catch(() => {}));

  // A change of server while a check is in flight must never redirect a
  // sign-in from a local script to a paired machine.
  function post<T>(path: string, data: unknown) {
    return api<T>("POST", path, data, given.lines !== undefined);
  }

  function body() {
    if (website) return { name: shownName, connector: WEBSITE, set: { addresses: fullAddress(address) }, secrets: {}, client: under };
    const d = form!.draft();
    return { name: shownName.trim(), connector: key, set: d.set, secrets: d.secrets, sign_in: d.sign_in, client: under };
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
  // press is enough; then it checks what was typed. When that works, or the person asks to add it
  // anyway, it saves the system, checks it and shows its page; otherwise the form stays with the
  // reason, so a wrong key is fixed here rather than on a red page.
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
      if (!anyway) {
        const first = await post<Result>("/api/connections/test", body()).catch(() => null);
        if (first && !first.works) {
          result = first;
          anyway = true;
          busy = "";
          return;
        }
      }
      const saved = await post<{ name?: string }>("/api/connections", body());
      const as = saved?.name || shownName;
      const tested = await post<Result>(`/api/connections/${encodeURIComponent(as)}/test`, {}).catch(() => undefined);
      refreshOverview().catch(() => {});
      ondone(as, tested);
    } catch (e) {
      problem = (e as Error).message;
    }
    busy = "";
  }
</script>

{#snippet clientField()}
  {#if clients.length}
    <label class="field">
      <span class="label">{t("Client")}</span>
      <select class="in" bind:value={under}>
        <option value="">{t("No client")}</option>
        {#each clients as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
      </select>
    </label>
  {/if}
{/snippet}

{#snippet nameField()}
  <label class="field">
    <span class="label">{t("Name")}</span>
    <input class="in" value={shownName} oninput={(e) => { naming = true; name = (e.currentTarget as HTMLInputElement).value; }} autocomplete="off" autocapitalize="off" spellcheck="false" />
    <span class="help">{t("AI tools and your tasks pick this system by its name. Lower-case letters, digits, - and _.")}</span>
  </label>
{/snippet}

{#snippet more()}
  {@render nameField()}
  {@render clientField()}
{/snippet}

{#snippet connect()}
  <Button kind={anyway ? "secondary" : "primary"} disabled={!!busy || signing} onclick={add}>
    {busy === "add" ? t("Working…") : anyway ? t("Add it anyway") : t("Connect")}
  </Button>
{/snippet}

<section class="panel" class:bare aria-label={title}>
  {#if website}
    <label class="field">
      <span class="label">{t("The website's address")}</span>
      <input class="in" type="url" inputmode="url" bind:value={address} oninput={() => { result = null; anyway = false; }} placeholder={t("example.org")} autocomplete="off" spellcheck="false" />
    </label>
  {:else}
    {#key connector}<SystemForm bind:this={form} bind:byHand bind:signing bind:short bind:moreOpen={naming} {connect} {more} {connector} given={given.set} lines={given.lines} mode="new" name={shownName} onchange={() => { result = null; anyway = false; }} />{/key}
  {/if}

  {#if !short}
    {@render clientField()}
    <details class="fold more" open={naming} ontoggle={(e) => (naming = (e.currentTarget as HTMLDetailsElement).open || naming)}>
      <summary>{t("More")} · {t("It will be called {name}", { name: shownName || "…" })}</summary>
      {@render nameField()}
    </details>
  {/if}

  {#if result}<TestResult {result} />{/if}
  {#if problem}<ErrorBox text={problem} />{/if}

  {#if !short}
    <div class="buttons">
      <Button kind={anyway ? "secondary" : "primary"} disabled={!!busy || signing} onclick={add}>
        {busy === "add" ? t("Working…") : anyway ? t("Add it anyway") : oneButton && !website ? connector.sign_in || t("Add {system}", { system: title }) : t("Add {system}", { system: title })}
      </Button>
      <Button disabled={!!busy || signing} onclick={check}>{busy === "check" ? t("Checking…") : t("Check it")}</Button>
    </div>
  {/if}
</section>

<style>
  .panel{max-width:560px}
    .field{display:flex;flex-direction:column;gap:4px;max-width:460px}
  .label{font-weight:500}
  .help{font-size:var(--f-2);color:var(--t2)}
  .more[open] summary{margin-bottom:6px}
  .bare{padding:0;border:0}
</style>
