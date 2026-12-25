<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, put } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { answers, app, ask, showClient, toast } from "../lib/store.svelte";
  import type { Customer } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";

  const id = app.route.arg || "";
  const path = `/api/clients/${encodeURIComponent(id)}`;
  let who = $state.raw<Customer>();
  let missing = $state(false);
  let name = $state("");
  let emails = $state("");
  let ticked = $state<string[]>([]);
  let query = $state("");
  let changing = $state(false);
  let busy = $state("");
  let failed = $state<Record<string, string>>({});

  function show(c: Customer) {
    who = c;
    name = c.name;
    emails = c.emails.join(", ");
    ticked = [...c.systems];
  }
  async function load() {
    try {
      const [clients] = await Promise.all([ask("clients", "/api/clients"), ask("connections", "/api/connections")]);
      const c = clients.find((x) => x.id === id);
      if (c) show(c);
      else missing = true;
    } catch (e) {
      failed.load = (e as Error).message;
    }
  }
  onMount(load);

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
  const save = () => run("save", async () => {
    show(await put<Customer>(path, { name, emails: emails.split(/[\s,;]+/).filter(Boolean) }));
    toast(t("Saved."));
    await load();
  });
  const saveSystems = () => run("systems", async () => {
    show(await put<Customer>(`${path}/systems`, { systems: ticked }));
    changing = false;
    toast(t("Saved."));
    await load();
  });
  function remove() {
    if (!confirm(t("Remove {name}? Its systems stay in incentru, under no client.", { name: who!.name }))) return;
    void run("remove", async () => {
      await api("DELETE", path);
      await Promise.all([ask("clients", "/api/clients"), ask("connections", "/api/connections")]).catch(() => {});
      location.hash = "#clients";
    });
  }

  const connections = $derived(answers().connections || []);
  const others = $derived(new Map((answers().clients || []).filter((c) => c.id !== id).map((c) => [c.id, c.name])));
  const mine = $derived(connections.filter((c) => c.client === id));
  const fits = $derived(connections.filter((c) => [c.name, c.host, c.connector].join(" ").toLocaleLowerCase().includes(query.trim().toLocaleLowerCase())));
</script>

{#if missing}
  <PageHeader title={t("This client is no longer here.")}><Button href="#clients">{t("All clients")}</Button></PageHeader>
{:else}
  <PageHeader title={who?.name || t("Client")} line={who && tn(who.systems.length, "{n} system", "{n} systems")}>
    <Button href="#clients">{t("All clients")}</Button>
  </PageHeader>
  {#if failed.load}<ErrorBox text={failed.load} />{/if}
{/if}

{#if who}
  <div class="buttons">
    <Button href="#activity" onclick={() => showClient(id)}>{t("See activity")}</Button>
    <Button href="#tasks" onclick={() => showClient(id)}>{t("Do something")}</Button>
  </div>

  <Section id="theirs" title={t("Systems")}>
    {#if !changing}
      {#if mine.length}
        <ul class="rows">
          {#each mine as c (c.name)}
            <li><a href={"#connections/" + encodeURIComponent(c.name)}><Mark url={c.logo} label={c.connector} /><span class="name">{c.name}</span></a></li>
          {/each}
        </ul>
      {:else}<p class="quiet">{t("No system is under this client yet.")}</p>{/if}
      <div class="buttons"><Button onclick={() => (changing = true)}>{t("Choose its systems")}</Button></div>
    {:else}
      {#if connections.length > 12}<input class="in" type="search" bind:value={query} placeholder={t("Search your systems")} aria-label={t("Search your systems")} />{/if}
      <ul class="rows ticks">
        {#each fits as c (c.name)}
          <li><label>
            <input type="checkbox" value={c.name} bind:group={ticked} />
            <span class="name">{c.name}</span>
            {#if c.client && others.has(c.client)}<span class="quiet">{t("Under {name} now", { name: others.get(c.client)! })}</span>{/if}
          </label></li>
        {/each}
      </ul>
      {#if failed.systems}<ErrorBox text={failed.systems} />{/if}
      <div class="buttons">
        <Button kind="primary" disabled={!!busy} onclick={saveSystems}>{busy === "systems" ? t("Working…") : t("Save")}</Button>
        <Button disabled={!!busy} onclick={() => { changing = false; ticked = [...who!.systems]; }}>{t("Cancel")}</Button>
      </div>
    {/if}
  </Section>

  <Section id="about" title={t("Name and reports")}>
    <form class="form" onsubmit={(e) => { e.preventDefault(); void save(); }}>
      <label class="field"><span class="label">{t("Name")}</span><input class="in" bind:value={name} maxlength="80" autocomplete="off" /></label>
      <label class="field">
        <span class="label">{t("Where its reports go")}</span>
        <input class="in" bind:value={emails} placeholder={t("Such as ana@example.org")} inputmode="email" autocomplete="off" autocapitalize="off" spellcheck="false" />
        <span class="quiet">{t("Email addresses, separated by commas. incentru sends nothing until you turn on a routine that does.")}</span>
      </label>
      {#if failed.save}<ErrorBox text={failed.save} />{/if}
      <div class="buttons"><Button kind="primary" type="submit" disabled={!!busy || !name.trim()}>{busy === "save" ? t("Working…") : t("Save")}</Button></div>
    </form>
  </Section>

  {#if failed.remove}<ErrorBox text={failed.remove} />{/if}
  <div><Button kind="quiet" disabled={!!busy} onclick={remove}>{t("Remove this client")}</Button></div>
{/if}

<style>
  .rows{border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .rows li + li{border-top:1px solid var(--border)}
  .rows a,.rows label{display:flex;flex-wrap:wrap;align-items:center;gap:6px 14px;min-height:56px;padding:8px 24px;text-decoration:none;cursor:pointer}
  .rows a:hover,.rows label:hover{background:var(--tile-over)}
  .rows input{width:20px;height:20px;accent-color:var(--primary)}
  .ticks{max-height:480px;overflow-y:auto}
  .name{font-weight:500;overflow-wrap:anywhere}
  .form{display:flex;flex-direction:column;gap:18px;max-width:640px}
  .field{display:flex;flex-direction:column;gap:8px}
  .label{font-weight:500}
  @media (max-width:640px){.rows a,.rows label{padding:8px 16px}}
</style>
