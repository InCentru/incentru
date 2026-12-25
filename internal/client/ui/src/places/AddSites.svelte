<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { post } from "../lib/api";
  import { readFile } from "../lib/copies";
  import { takeSites } from "../lib/draft";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, ask, refreshOverview, toast } from "../lib/store.svelte";
  import type { SiteRow, SitesAdded, SitesDraft } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import { aside, ready, under, wrongFirst } from "./sites";

  // Adding many websites: a list pasted or chosen, its rows to check, and one button that adds them.
  let source = $state.raw<{ name?: string; data?: string; text?: string }>();
  let pasted = $state("");
  let draft = $state.raw<SitesDraft>();
  let rows = $state<SiteRow[]>([]);
  let order = $state.raw<number[]>([]);
  let all = $state("");
  let busy = $state("");
  let error = $state("");
  let over = $state(false);

  onMount(() => {
    ask("clients", "/api/clients").catch(() => {});
    pasted = takeSites();
    if (pasted) void read({ text: pasted });
  });

  async function act(what: string, fn: () => Promise<void>) {
    busy = what;
    error = "";
    try {
      await fn();
    } catch (e) {
      error = (e as Error).message;
    }
    busy = "";
  }
  const read = (from: { name?: string; data?: string; text?: string }, sheet = "") => act("read", async () => {
    const got = await post<SitesDraft>("/api/sites/read", { ...from, sheet });
    source = from;
    show(got);
  });
  function show(got: SitesDraft) {
    draft = got;
    rows = got.rows;
    order = wrongFirst(got.rows).map((r) => r.n);
  }
  async function choose(e: Event & { currentTarget: HTMLInputElement }) {
    const file = e.currentTarget.files?.[0];
    e.currentTarget.value = "";
    if (file) await open(file);
  }
  const open = async (file: File) => read({ name: file.name, data: await readFile(file) });
  function drop(e: DragEvent) {
    e.preventDefault();
    over = false;
    const file = e.dataTransfer?.files[0];
    if (file) void open(file);
  }

  const sorted = $derived(order.map((n) => rows.find((r) => r.n === n)).filter((r) => r !== undefined));
  const good = $derived(ready(rows));
  const groups = $derived(under(rows, all));
  const left = $derived(aside(rows));
  const named = $derived(answers().clients?.map((c) => c.name) || []);

  // A corrected address is checked by the same rules as the list was, among the rows it is in.
  const correct = (row: SiteRow, address: string) => act("row", async () => {
    row.address = address;
    const lines = [["Address", "Name", "Client", "Email"], ...rows.map((r) => [r.address || "?", r.state === "ready" ? r.name : "", r.client, r.email || ""])];
    const text = lines.map((l) => l.map((c) => `"${c.replaceAll('"', '""')}"`).join(",")).join("\n");
    const got = await post<SitesDraft>("/api/sites/read", { name: "sites.csv", text });
    const at = rows.map((r) => r.n);
    rows = got.rows.map((r, i) => ({ ...r, n: at[i] ?? r.n }));
  });
  const remove = (row: SiteRow) => {
    rows = rows.filter((r) => r.n !== row.n);
  };

  const add = () => act("add", async () => {
    const got = await post<SitesAdded>("/api/sites", { rows: good, client: all.trim() });
    refreshOverview().catch(() => {});
    toast(tn(got.added.length, "{n} website is added.", "{n} websites are added."));
    location.hash = "#systems";
  });
  function again() {
    draft = undefined;
    rows = [];
    error = "";
  }
</script>

<PageHeader title={t("Add many websites")} line={t("Each address becomes a system of its own, checked for being up, its certificate, its domain and broken links.")}>
  <Button href="#connect">{t("Back")}</Button>
</PageHeader>

{#if !draft}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div class={["panel", { over }]} ondragover={(e) => { e.preventDefault(); over = true; }} ondragleave={() => (over = false)} ondrop={drop}>
    <label class="field">
      <span class="label">{t("Paste the addresses")}</span>
      <textarea class="in" rows="8" bind:value={pasted} placeholder={"example.org\nexample.com\nexample.net"} autocomplete="off" autocapitalize="off" spellcheck="false"></textarea>
      <span class="quiet">{t("One on each line. Rows copied from a spreadsheet work too.")}</span>
    </label>
    {#if error}<ErrorBox text={error} />{/if}
    <div class="buttons">
      <Button kind="primary" size="large" disabled={!!busy || !pasted.trim()} onclick={() => read({ text: pasted })}>{busy ? t("Working…") : t("Next")}</Button>
      <label class="pick">
        <input type="file" accept=".csv,.tsv,.txt,.xlsx,text/csv,text/plain,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" onchange={choose} disabled={!!busy} />
        <span>{t("Choose a spreadsheet")}</span>
      </label>
    </div>
    <p class="quiet">{t("A spreadsheet needs a column called Address. Columns called Name, Client and Email are read too: Email is where that client's reports go.")}</p>
  </div>
{:else}
  <section class="panel" aria-labelledby="rows">
    <h2 id="rows">{tn(good.length, "{n} website is ready to add", "{n} websites are ready to add")}</h2>
    {#if left}<p class="quiet">{left}</p>{/if}
    {#if draft.sheets.length > 1}
      <label class="field">
        <span class="label">{t("Sheet")}</span>
        <select class="in" value={draft.sheet} disabled={!!busy} onchange={(e) => read(source!, e.currentTarget.value)}>
          {#each draft.sheets as s (s)}<option>{s}</option>{/each}
        </select>
      </label>
    {/if}
    <label class="field">
      <span class="label">{t("Client")} <span class="quiet">· {t("optional")}</span></span>
      <input class="in" list="clients" bind:value={all} maxlength="80" placeholder={t("Such as Example Org")} autocomplete="off" />
      <span class="quiet">{rows.some((r) => r.client) ? t("For the websites whose row names no client.") : t("Who these websites are for. You can see and report each client by itself.")}</span>
      <datalist id="clients">{#each named as n (n)}<option value={n}></option>{/each}</datalist>
    </label>
    {#if groups.length > 1}<p class="quiet">{groups.map((g) => `${g.name}: ${g.count}`).join(" · ")}</p>{/if}

    <ul class="rows">
      {#each sorted as r (r.n)}
        <li class:out={r.state !== "ready"}>
          <Dot state={r.state === "ready" ? "ok" : r.state === "wrong" ? "bad" : "none"} />
          {#if r.state === "wrong"}
            <span class="site">
              <input class="in" value={r.address} aria-label={t("The website's address")} disabled={!!busy} onchange={(e) => correct(r, e.currentTarget.value)} autocomplete="off" autocapitalize="off" spellcheck="false" />
              <span class="quiet">{r.why}</span>
            </span>
          {:else}
            <span class="site"><span class="name">{r.address}</span><span class="quiet">{r.state === "ready" ? t("It will be called {name}", { name: r.name }) : r.why}</span></span>
          {/if}
          <span class="who">{r.client || (r.state === "ready" ? all.trim() : "")}</span>
          <Button kind="quiet" disabled={!!busy} label={t("Leave out {name}", { name: r.address })} onclick={() => remove(r)}>{t("Leave out")}</Button>
        </li>
      {/each}
    </ul>
    {#if error}<ErrorBox text={error} />{/if}
    <div class="buttons">
      <Button kind="primary" size="large" disabled={!!busy || !good.length} onclick={add}>
        {busy === "add" ? t("Working…") : tn(good.length, "Add {n} website", "Add {n} websites")}
      </Button>
      <Button size="large" disabled={!!busy} onclick={again}>{t("Use another list")}</Button>
    </div>
    <p class="quiet">{t("incentru checks them one after another in the next few minutes and tells you when one is down.")} <a href={to("routines")}>{t("Change that")}</a></p>
  </section>
{/if}

<style>
  .panel{display:flex;flex-direction:column;gap:20px;padding:28px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .over{border-color:var(--focus);outline:1px solid var(--focus)}
  h2{font-size:20px;font-weight:600}
  .field{display:flex;flex-direction:column;gap:8px;max-width:640px}
  .label{font-size:16px;font-weight:500}
  .quiet a{color:var(--text);text-underline-offset:3px}
  .pick{position:relative;display:inline-flex;align-items:center;justify-content:center;min-height:52px;padding:0 24px;border:1px solid var(--border-strong);border-radius:12px;font-weight:500;cursor:pointer}
  .pick:hover{background:var(--surface-2)}
  .pick:focus-within{outline:2px solid var(--focus);outline-offset:2px}
  .pick input{position:absolute;width:1px;height:1px;opacity:0}
  .rows{max-height:560px;overflow-y:auto;border:1px solid var(--border);border-radius:14px}
  .rows li{display:flex;align-items:center;gap:14px;min-height:56px;padding:8px 8px 8px 18px}
  .rows li + li{border-top:1px solid var(--border)}
  .site{flex:2 1 0;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  .name{font-weight:500}
  .out .name{color:var(--text-2);font-weight:400}
  .who{flex:1 1 0;min-width:0;font-size:15px;color:var(--text-2);overflow-wrap:anywhere}
  @media (max-width:640px){.panel{padding:20px 16px}.rows li{flex-wrap:wrap;padding-left:14px}.site{flex-basis:70%}.who{flex-basis:50%}.who:empty{display:none}}
</style>
