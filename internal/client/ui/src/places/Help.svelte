<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { apiText, get, post } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { refreshOverview, toast } from "../lib/store.svelte";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import ToSettings from "../parts/ToSettings.svelte";

  interface Fix { label: string; action?: string; link?: string }
  interface Item { id: string; subject?: string; problem: boolean; text: string; fix?: Fix; more?: Fix }
  interface Area { id: string; title: string; ok: boolean; summary: string; items: Item[] | null }
  interface Check { checked?: string; report?: string; areas: Area[] | null }
  interface Guide { key: string; title: string; summary?: string; url: string }

  let check = $state<Check | null>(null);
  let guides = $state<Guide[]>([]);
  let error = $state("");
  let checking = $state(false);
  let working = $state("");
  let problems = $state<Record<string, string>>({});
  let progress = $state("");

  const areas = $derived(check?.areas ?? []);
  const count = $derived(areas.reduce((n, a) => n + (a.items ?? []).filter((i) => i.problem).length, 0));

  onMount(async () => {
    try {
      check = await get<Check>("/api/health");
    } catch (e) {
      error = (e as Error).message;
    }
    get<Guide[] | null>("/api/guides").then((l) => (guides = Array.isArray(l) ? l : []), () => {});
  });

  async function again() {
    checking = true;
    try {
      check = await post<Check>("/api/health/check");
      error = "";
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      checking = false;
    }
  }

  /** Installs the newer release and waits for incentru to come back when it restarts. */
  async function installUpdate() {
    progress = t("Downloading and checking the update…");
    const r = await post<{ restarting?: boolean; version?: string; note?: string }>("/api/machine/update");
    if (!r.restarting) {
      progress = t("InCentru {version} is installed.", { version: r.version ?? "" });
      return;
    }
    progress = t("Restarting InCentru…");
    for (let i = 0; i < 60; i++) {
      await new Promise((done) => setTimeout(done, 1000));
      try {
        const m = await get<{ version: string }>("/api/machine");
        if (m.version === r.version) { location.reload(); return; }
      } catch { /* incentru is restarting */ }
    }
    throw new Error(t("InCentru did not restart. Open it again from your apps."));
  }

  /** Carries out one fix: an action incentru runs, or a link to another page. */
  async function fix(item: Item, f: Fix) {
    working = item.id + (item.subject ?? "");
    problems[working] = "";
    try {
      if (f.action === "install-update") {
        await installUpdate();
      } else {
        const v = await post<Check & { message?: string }>("/api/health/fix", { action: f.action, subject: item.subject || "" });
        if (v.message) toast(v.message);
        check = v;
        if (f.action === "resume") refreshOverview().catch(() => {});
      }
    } catch (e) {
      problems[working] = (e as Error).message;
    } finally {
      working = "";
    }
  }

  async function copyDetails() {
    try {
      const copied = await copyText(await apiText("/api/health/diagnostics"));
      toast(copied ? t("Copied") : t("Select the text and copy it yourself."), !copied);
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
</script>

<ToSettings />
<PageHeader title={t("Help")} line={t("See whether everything works, and find help when something doesn't.")} />

{#if error}
  <ErrorBox text={error} />
{:else if !check}
  <p class="quiet">{t("Checking your AI tools and systems…")}</p>
{:else}
  <section class="panel" aria-labelledby="doing">
    <div class="head">
      <h2 id="doing">{t("How incentru is doing")}</h2>
      <span class="quiet" role="status">{count ? tn(count, "{n} thing needs you", "{n} things need you") : t("All good")}</span>
    </div>
    {#each areas as a (a.id)}
      <div class="area">
        <div class="title">
          <Dot state={a.ok ? "ok" : "warn"} size={12} />
          <div><strong>{a.title}</strong><span class="sr">{a.ok ? t(": fine") : t(": needs attention")}</span><p class="quiet">{a.summary}</p></div>
        </div>
        {#each a.items ?? [] as item (item.id + (item.subject ?? ""))}
          {@const key = item.id + (item.subject ?? "")}
          <div class="item" class:bad={item.problem}>
            <span class="text">{item.text}</span>
            {#each [item.fix, item.more] as f, i}
              {#if f}
                {#if f.link}
                  <Button kind={i ? "quiet" : "secondary"} href={f.link}>{f.label}</Button>
                {:else}
                  <Button kind={i ? "quiet" : "secondary"} disabled={!!working} onclick={() => fix(item, f)}>{working === key ? t("Working…") : f.label}</Button>
                {/if}
              {/if}
            {/each}
          </div>
          {#if problems[key]}<ErrorBox text={problems[key]} />{/if}
          {#if working === key && progress}<p class="quiet" role="status">{progress}</p>{/if}
        {/each}
      </div>
    {/each}
    <div class="foot">
      <Button disabled={checking} onclick={again}>{checking ? t("Checking…") : t("Check again")}</Button>
      <span class="quiet">{when(check.checked) ? t("Checked {when}", { when: when(check.checked) }) : t("Not checked yet")}</span>
    </div>
  </section>

  {#if guides.length}
    <section class="panel" aria-labelledby="guides">
      <h2 id="guides">{t("Guides")}</h2>
      <ul>
        {#each guides as g (g.key)}<li><a href={g.url} target="_blank" rel="noopener noreferrer">{g.title}</a>{#if g.summary}<span class="quiet sum">{g.summary}</span>{/if}</li>{/each}
      </ul>
    </section>
  {/if}

  <section class="panel" aria-labelledby="still">
    <h2 id="still">{t("Still stuck?")}</h2>
    <p class="quiet">{t("Copy a short text about incentru on this computer and add it to a report. It has no passwords, access keys, addresses, names or data from your systems.")}</p>
    <div class="foot">
      <Button onclick={copyDetails}>{t("Copy details for a bug report")}</Button>
      {#if check.report}<Button kind="quiet" href={check.report}>{t("Report a problem")}</Button>{/if}
    </div>
  </section>
{/if}

<style>
  .panel{display:flex;flex-direction:column;gap:16px;max-width:75ch;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  h2{margin:0;font-size:20px}
  p{margin:0}
  .head{display:flex;align-items:baseline;justify-content:space-between;gap:12px}
  .quiet{color:var(--text-2)}
  .area{display:flex;flex-direction:column;gap:10px;padding-top:14px;border-top:1px solid var(--border)}
  .title{display:flex;gap:12px;align-items:flex-start}
  .item{display:flex;flex-wrap:wrap;gap:10px;align-items:center;margin-left:24px}
  .item.bad .text{color:var(--bad)}
  .text{flex:1;min-width:220px}
  .foot{display:flex;flex-wrap:wrap;gap:12px;align-items:center}
  .sum{display:block}
  ul{margin:0;padding-left:22px;display:flex;flex-direction:column;gap:8px}
  a{color:var(--text)}
  .sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0)}
</style>
