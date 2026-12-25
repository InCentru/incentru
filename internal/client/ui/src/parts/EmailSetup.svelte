<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // EmailSetup sets up email from an address and its password: it finds the servers, shows how to
  // get a password the provider takes, signs in and sends a test email to the same address.
  import { untrack, type Snippet } from "svelte";
  import { get, post, put } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { refreshOverview } from "../lib/store.svelte";
  import type { ReachView } from "../lib/types";
  import { asksPassword, canRead, canSend, edit, looksLikeEmail, type EmailAdded, type EmailFound, type EmailProblem } from "../places/email";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  let { given = "", reading = false, bare = false, byHand, ondone }: {
    /** An address typed already: it is looked up at once. */
    given?: string;
    /** Whether reading the mailbox is ticked at first. */
    reading?: boolean;
    /** Drawn without its own panel, inside another. */
    bare?: boolean;
    /** The form with the server's settings; a link to it when left out. */
    byHand?: Snippet;
    ondone?: () => void;
  } = $props();

  let address = $state(untrack(() => given));
  let password = $state("");
  let read = $state(untrack(() => reading));
  let tell = $state(true);
  let found = $state.raw<EmailFound | null>(null);
  let sure = $state(false);
  let added = $state.raw<EmailAdded | null>(null);
  let through = $state("");
  let trouble = $state.raw<EmailProblem | null>(null);
  let error = $state("");
  let busy = $state("");
  let hand = $state(false);

  function forget() {
    found = null;
    added = null;
    trouble = null;
    sure = false;
    password = error = through = "";
  }

  async function run(name: string, work: () => Promise<void>) {
    busy = name;
    error = "";
    trouble = null;
    try {
      await work();
    } catch (e) {
      error = (e as Error).message;
    }
    busy = "";
  }

  const look = () => run("find", async () => {
    const f = await post<EmailFound>("/api/email/find", { address: address.trim() });
    found = f;
    tell = !f.told;
    if (f.way === "unknown") hand = true;
  });
  $effect(() => {
    if (untrack(() => given)) untrack(look);
  });

  const add = () => run("add", async () => {
    const a = await post<EmailAdded>("/api/email/add", edit(found!, password, read, tell));
    if (a.problem) {
      trouble = a.problem;
      return;
    }
    password = "";
    added = a;
    refreshOverview().catch(() => {});
    ondone?.();
  });

  // use has messages go through a connection that is there already, once a test went that way.
  const use = () => run("use", async () => {
    const way = { kind: "email", connection: found!.through!.connection, to: [found!.address], urgent: true, rest: true };
    await post("/api/settings/reach/test", way);
    const { here, ways, quiet_from, quiet_to, summary_at } = await get<ReachView>("/api/settings/reach");
    await put("/api/settings/reach", { here, ways: [...ways, way], quiet_from, quiet_to, summary_at });
    through = found!.through!.name;
    ondone?.();
  });

  const servers = $derived([found?.send?.host, found?.read?.host].filter((h, i, all) => h && all.indexOf(h) === i).join(", "));
</script>

{#snippet page(url: string)}<a href={url} target="_blank" rel="noopener noreferrer">{t("Open the provider's page")} ↗</a>{/snippet}

<section class="panel" class:bare aria-label={t("Email")}>
  {#if added}
    <div class="part" role="status">
      <h2>{t("Email is set up")}</h2>
      {#if added.sent_to}<p>{t("A test email is on its way to {address}. If you don't see it in a few minutes, look in the spam folder.", { address: added.sent_to })}</p>{/if}
      {#if added.told}<p>{t("What can't wait and the morning summary come to this address. You can change that in Settings.")}</p>{/if}
      {#if added.read}<p>{t("incentru can read this mailbox. Reading leaves messages unread.")}</p>{/if}
    </div>
    {#if added.read_problem}
      <ErrorBox text={[t("Reading the mailbox is not set up."), added.read_problem.title, added.read_problem.fix].filter(Boolean).join(" ")} />
      {#if added.read_problem.page}<p>{@render page(added.read_problem.page)}</p>{/if}
    {/if}
    {#if !bare}<div class="buttons">
      <Button kind="primary" href={to("connections", added.send || added.read || "")}>{t("See it")}</Button>
      <Button href="#systems">{t("Back to systems")}</Button>
    </div>{/if}
  {:else if through}
    <p role="status">{t("Messages come to {address} through {name}. A test email is on its way.", { address: found!.address, name: through })}</p>
  {:else}
    {#if !given || address !== given || (!found && !busy)}
      <form class="part" onsubmit={(e) => { e.preventDefault(); void look(); }}>
        <label class="label" for="email-address">{t("Your email address")}</label>
        <div class="ask">
          <input id="email-address" class="input" type="email" bind:value={address} oninput={forget} placeholder={"you@example.org"} autocomplete="email" autocapitalize="off" spellcheck="false" />
          {#if !found}<Button kind="primary" size="large" type="submit" disabled={!!busy || !looksLikeEmail(address)}>{busy === "find" ? t("Looking…") : t("Continue")}</Button>{/if}
        </div>
        {#if !found}<p class="help">{t("incentru finds the mail servers itself. It asks only the address's own domain and the mail service it names.")}</p>{/if}
      </form>
    {/if}

    {#if found}
      {#if found.way === "unknown"}
        <p>{t("The mail servers of this address were not found. Whoever provides your email can tell you the settings to type below.")}</p>
      {:else if found.way === "none"}
        <p>{t("{provider} does not let programs like incentru sign in with a password. Use another address here, or a chat or your phone for messages.", { provider: found.provider || "" })}</p>
      {:else if found.way === "connection"}
        <p>{t("Mail for this address is with {provider}, which does not take a password from programs.", { provider: found.provider || "" })}</p>
        {#if found.through}
          <p>{t("{name}, which you added already, can send it.", { name: found.through.name })}</p>
          <div class="buttons"><Button kind="primary" size="large" disabled={!!busy} onclick={use}>{busy === "use" ? t("Sending…") : t("Send me messages through {name}", { name: found.through.name })}</Button></div>
        {:else if found.connect}
          <p>{t("Add {name} instead, with an address to send from. Then come back here.", { name: found.connect.name })}</p>
          <div class="buttons"><Button kind="primary" size="large" href={found.connect.here ? to("connect", found.connect.key) : "#connect"}>{t("Add {system}", { system: found.connect.name })}</Button></div>
        {:else}
          <p>{t("Use another address here, or a chat or your phone for messages.")}</p>
        {/if}
      {:else if !asksPassword(found)}
        <p>{t("This address is set up already, as {name}.", { name: found.have || found.have_read || "" })} <a href={to("connections", found.have || found.have_read || "")}>{t("See it")}</a></p>
      {:else if found.elsewhere && !sure}
        <p>{t("Mail for this address goes through {provider} ({servers}). Is that who provides your email? Your password goes there.", { provider: found.provider || "", servers })}</p>
        <div class="buttons">
          <Button kind="primary" size="large" onclick={() => (sure = true)}>{t("Yes, that's right")}</Button>
          <Button size="large" onclick={() => { forget(); hand = true; }}>{t("No")}</Button>
        </div>
      {:else}
        <form class="part" onsubmit={(e) => { e.preventDefault(); void add(); }}>
          <p>{t("Mail for this address is with {provider}.", { provider: found.provider || "" })}</p>
          {#if found.way === "app_password"}
            <div class="steps">
              <h3>{t("{provider} needs an app password: a separate one, for one program", { provider: found.provider || "" })}</h3>
              <ol>{#each found.steps || [] as step}<li>{step}</li>{/each}</ol>
            </div>
          {/if}
          {#if found.note}<p class="help">{found.note}</p>{/if}
          {#if found.page}<p>{@render page(found.page)}</p>{/if}
          <label class="label" for="email-password">{found.way === "app_password" ? t("App password") : t("Password of this address")}</label>
          <input id="email-password" class="input" type="password" bind:value={password} oninput={() => (trouble = null)} autocomplete="off" />
          <p class="help">{t("It is kept encrypted on this computer and sent only to the mail server.")}</p>
          {#if canSend(found) && canRead(found)}
            <label class="tick"><input type="checkbox" bind:checked={read} /><span>{t("Also let incentru read this mailbox")}</span></label>
          {/if}
          {#if canSend(found)}
            <label class="tick"><input type="checkbox" bind:checked={tell} /><span>{t("Tell me here about what can't wait, and send the morning summary")}</span></label>
          {/if}
          {#if trouble}
            <ErrorBox text={[trouble.title, trouble.fix].filter(Boolean).join(" ")} />
            {#if trouble.page && trouble.page !== found.page}<p>{@render page(trouble.page)}</p>{/if}
          {/if}
          <div class="buttons"><Button kind="primary" size="large" type="submit" disabled={!!busy || !password}>{busy === "add" ? t("Signing in…") : t("Set up email")}</Button></div>
          {#if canSend(found)}<p class="help">{t("incentru sends a test email to this address.")}</p>{/if}
        </form>
      {/if}
    {/if}
    {#if error}<ErrorBox text={error} />{/if}

    {#if byHand}
      <details class="hand" bind:open={hand}>
        <summary>{t("Set it up by hand")}</summary>
        {@render byHand()}
      </details>
    {:else}
      <p class="help"><a href={to("connect", "smtp")}>{t("Set it up by hand")}</a></p>
    {/if}
  {/if}
</section>

<style>
  .panel{display:flex;flex-direction:column;gap:20px;max-width:760px;padding:28px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .bare{width:100%;padding:0;border:0;background:none}
  .part{display:flex;flex-direction:column;gap:12px}
  .panel p{max-width:65ch;margin:0}
  h2{font-size:20px;font-weight:600}
  h3{margin:0 0 8px;font-size:16px;font-weight:600}
  ol{list-style:decimal;margin:0;padding-left:22px;display:grid;gap:6px;font-size:15px;line-height:1.5}
  .label{font-size:15px;font-weight:500}
  .ask{display:flex;flex-wrap:wrap;gap:12px}
  .input{flex:1 1 260px;min-width:0;box-sizing:border-box;height:48px;padding:0 14px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2);color:var(--text);font:inherit}
  .part > .input{flex:none;max-width:480px}
  .help{color:var(--text-2);font-size:15px}
  .tick{display:flex;align-items:center;gap:12px;min-height:44px}
  .tick input{flex:none;width:22px;height:22px}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
  a{color:var(--text);text-underline-offset:3px}
  .hand summary{cursor:pointer;color:var(--text-2);font-size:15px}
  .hand[open] summary{margin-bottom:20px}
  @media (max-width:640px){.panel:not(.bare){padding:20px 16px}}
</style>
