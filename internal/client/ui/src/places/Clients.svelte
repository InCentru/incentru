<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { post } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask } from "../lib/store.svelte";
  import type { Customer } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Wait from "../parts/Wait.svelte";

  let error = $state("");
  let name = $state("");
  let busy = $state(false);
  let problem = $state("");
  $effect(() => {
    void app.routeId;
    untrack(() => ask("clients", "/api/clients").then(() => (error = ""), (e: Error) => (error = e.message)));
  });
  const list = $derived(answers().clients);

  async function add() {
    if (!name.trim()) return;
    busy = true;
    problem = "";
    try {
      const c = await post<Customer>("/api/clients", { name, emails: [] });
      location.hash = to("client", c.id);
    } catch (e) {
      problem = (e as Error).message;
    }
    busy = false;
  }
  const line = (c: Customer) => [tn(c.systems.length, "{n} system", "{n} systems"), c.emails.length ? t("Reports go to {list}", { list: c.emails.join(", ") }) : ""].filter(Boolean).join(" · ");
</script>

<PageHeader title={t("Clients")} line={t("Who you look after systems for. AI tools are not told who they are.")} />

{#if error}<ErrorBox text={error} />{/if}
{#if list?.length}
  <ul class="rows lines one">
    {#each list as c (c.id)}
      <li><a class="whole" href={to("client", c.id)}><span class="name">{c.name}</span><span class="line">{line(c)}</span></a></li>
    {/each}
  </ul>
{:else if list}
  <Empty icon="company" title={t("No client yet")}>
    {t("Put each system under the client it is for, and see and report one client at a time. If you look after only your own systems, you don't need this.")}
  </Empty>
{/if}

<form class="add" onsubmit={(e) => { e.preventDefault(); void add(); }}>
  <label class="field">
    <span class="label">{t("Add a client")}</span>
    <input class="in" bind:value={name} maxlength="80" placeholder={t("Such as Example Org")} autocomplete="off" />
  </label>
  <Button kind="primary" type="submit" disabled={busy || !name.trim()}>{busy ? t("Working…") : t("Add")}</Button>
</form>
{#if problem}<ErrorBox text={problem} />{/if}

<Wait on={!list && !error} what={t("Reading your clients")} />

<style>
  .name{flex:0 1 320px;overflow-wrap:anywhere}
  .line{color:var(--t2);overflow-wrap:anywhere}
  .add{display:flex;flex-wrap:wrap;align-items:flex-end;gap:8px}
  .field{flex:1 1 240px;max-width:360px;display:flex;flex-direction:column;gap:4px}
  .label{font-weight:500}
</style>
