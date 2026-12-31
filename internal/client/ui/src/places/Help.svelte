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
  import { install, update } from "../lib/update.svelte";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Wait from "../parts/Wait.svelte";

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
  const progress = $derived.by(() => {
    switch (update.now.state) {
      case "installing": return t("Downloading and checking the update…");
      case "restarting": return t("Restarting InCentru…");
      default: return "";
    }
  });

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

  /** Installs the newer release and says how that went. */
  async function installUpdate() {
    await install();
    const u = update.now;
    if (u.state === "failed") throw new Error(u.text);
    if (u.state === "lost") throw new Error(t("InCentru did not restart. Open it again from your apps."));
    if (u.state === "installed") toast(t("InCentru {version} is installed.", { version: u.version ?? "" }));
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
          <Dot state={a.ok ? "ok" : "warn"} />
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
          {#if working === key && progress}<p class="quiet" role="status">{progress}</p>
          {:else}<Wait on={working === key} what={t("Putting this right")} kinds={["test", "install", "list"]} />{/if}
        {/each}
      </div>
    {/each}
    <div class="foot">
      <Button disabled={checking} onclick={again}>{checking ? t("Checking…") : t("Check again")}</Button>
      <span class="quiet">{when(check.checked) ? t("Checked {when}", { when: when(check.checked) }) : t("Not checked yet")}</span>
      <Wait on={checking} what={t("Checking your AI tools and systems…")} kinds={["test", "check"]} />
    </div>
  </section>

  {#if guides.length}
    <section class="panel" aria-labelledby="guides">
      <h2 id="guides">{t("Guides")}</h2>
      <ul class="lines one">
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
  strong{font-weight:500}
  .panel{max-width:760px}
  .head{display:flex;align-items:baseline;justify-content:space-between;gap:8px}
  .area{display:flex;flex-direction:column;gap:7px;padding-top:9px;border-top:1px solid var(--ln)}
  .title{display:flex;gap:8px;align-items:baseline}
  .item{display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin-left:15px}
  .item.bad .text{color:var(--ba)}
  .text{flex:1;min-width:220px}
  .foot{display:flex;flex-wrap:wrap;gap:8px;align-items:center}
  .sum{display:block}
  .sr{position:absolute;width:1px;height:1px;overflow:hidden;clip:rect(0 0 0 0)}
</style>
