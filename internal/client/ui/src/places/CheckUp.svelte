<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { saveFile } from "../lib/copies";
  import { setSettings } from "../lib/draft";
  import { t, tn, locale } from "../lib/i18n";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import type { CheckUpStarted, CheckUpView, CopyFile } from "../lib/types";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import ReadySwitch from "../parts/ReadySwitch.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Section from "../parts/Section.svelte";
  import { CHECK_UP, nowLine, SHOWN, shownGroups, subject, toStart } from "./checkup";
  import { WEBSITE } from "./systems";

  const EVERY = 1000;
  const arg = app.route.arg || "";
  const system = toStart(arg);

  let view = $state.raw<CheckUpView | null>(null);
  let error = $state("");
  let busy = $state("");
  let open = $state<Record<string, boolean>>({});
  let sure = $state(false);

  onMount(() => {
    let timer: ReturnType<typeof setTimeout>;
    let here = true;
    async function look() {
      try {
        const v = await get<CheckUpView>(`/api/check-ups/${encodeURIComponent(arg)}`);
        if (!here) return;
        view = v;
        if (v.state === "running") timer = setTimeout(look, EVERY);
      } catch (e) {
        if (here) error = (e as Error).message;
      }
    }
    if (system) void start({ system });
    else void look();
    return () => {
      here = false;
      clearTimeout(timer);
    };
  });

  /** start makes a new check-up and goes to it; the address that asked for one leaves no trace. */
  async function start(of: { system?: string; address?: string }) {
    busy = "start";
    error = "";
    try {
      const at = to("checkup", (await post<CheckUpStarted>("/api/check-ups", of)).id);
      if (system) location.replace(at);
      else location.hash = at;
    } catch (e) {
      error = (e as Error).message;
    }
    busy = "";
  }
  async function pdf() {
    busy = "pdf";
    try {
      const f = await post<CopyFile>("/api/copies", { source: { check_up: arg }, format: "pdf", names: true });
      saveFile(f);
      toast(t("Saved in Downloads: {name}", { name: f.name }));
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = "";
  }
  async function remove() {
    busy = "delete";
    try {
      await api("DELETE", `/api/check-ups/${encodeURIComponent(arg)}`);
      location.hash = "#checkups";
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = "";
  }
  function add() {
    setSettings(WEBSITE, { addresses: view!.address! });
    location.hash = to("connect", WEBSITE);
  }
  const DOTS = { fix_now: "warn", worth_doing: "none", fine: "ok" } as const;
  const again = $derived(view && (view.system ? { system: view.system } : { address: view.address }));
</script>

<a class="back" href="#checkups"><Icon name="back" size={18} />{t("Check-ups")}</a>
{#if error}
  <ErrorBox text={error} />
  {#if system}<div><Button disabled={!!busy} onclick={() => start({ system })}>{t("Try again")}</Button></div>{/if}
{:else if !view}
  <PageHeader title={system || t("Check-up")} line={t("Starting the check-up…")} />
{/if}

{#if view}
  {@const v = view}
  <PageHeader title={subject(v)} above={t("Check-up")}
    line={v.state === "done" ? [t("Checked {when}", { when: when(v.made) }), v.pages ? tn(v.pages, "{n} page read", "{n} pages read") : ""].filter(Boolean).join(" · ") : undefined} />

  {#if v.state === "running"}
    <p class="now" role="status">{nowLine(v)}</p>
  {:else if v.state === "failed"}
    <ErrorBox text={t("The check-up could not be made: {problem}", { problem: v.problem || "" })} />
  {:else}
    <div class="sum">
      <p class="words">{v.words}</p>
      {#if v.change}
        <p>{v.fixed.length || v.groups.some((g) => g.findings.some((f) => f.new)) ? t("Since the last check-up: {change}", { change: v.change }) : t("Nothing changed since the last check-up.")}</p>
        {#if v.fixed.length}<p class="quiet">{t("Fixed: {things}", { things: v.fixed.slice(0, SHOWN).join(" · ") })}{#if v.fixed.length > SHOWN} {tn(v.fixed.length - SHOWN, "and {n} more", "and {n} more")}{/if}</p>{/if}
      {/if}
    </div>
  {/if}
  {#if v.state !== "running" && again}
    <div class="buttons">
      {#if v.state === "done" && v.website}<Button kind="primary" disabled={!!busy} onclick={pdf}>{busy === "pdf" ? t("Working…") : t("Save as a PDF")}</Button>{/if}
      <Button disabled={!!busy} onclick={() => start(again)}>{t("Check again")}</Button>
      {#if v.address}<Button onclick={add}>{t("Add this website")}</Button>{/if}
    </div>
  {/if}

  {#each shownGroups(v) as g (g.key)}
    <section aria-labelledby={g.key}>
      <h2 id={g.key}><Dot state={DOTS[g.key]} size={12} />{g.title}<span class="quiet">{g.findings.length}</span></h2>
      <ul class={["list", g.key]}>
        {#each g.findings as f, i (i)}
          {@const id = `${g.key}/${i}`}
          <li>
            <h3>{#if f.site}<span class="site">{f.site}</span>{/if}{f.title}{#if f.new}<span class="new">{t("New")}</span>{/if}</h3>
            {#if f.means}<p>{f.means}</p>{/if}
            {#if f.do}<p><strong>{t("What to do")}</strong> {f.do}</p>{/if}
            {#if f.items.length}
              <ul class="items">
                {#each open[id] ? f.items : f.items.slice(0, SHOWN) as it, j (j)}
                  <li>{#if it.url}<a href={it.url} target="_blank" rel="noopener noreferrer">{it.title}</a>{:else}{it.title}{/if}{#if it.found_on}<span class="quiet">{t("on {page}", { page: it.found_on })}</span>{/if}</li>
                {/each}
              </ul>
              {#if !open[id] && f.items.length > SHOWN}<div><Button kind="quiet" onclick={() => (open[id] = true)}>{tn(f.items.length, "Show all {n}", "Show all {n}")}</Button></div>
              {:else if f.count > f.items.length}<p class="quiet">{tn(f.count - f.items.length, "and {n} more", "and {n} more")}</p>{/if}
            {/if}
            {#if f.who}<p class="quiet">{t("Who can usually do it: {who}", { who: f.who })}</p>{/if}
          </li>
        {/each}
      </ul>
    </section>
  {/each}

  {#if v.skipped.length}
    <div class="skipped">
      <h3>{t("Could not be checked")}</h3>
      <ul>{#each v.skipped as s, i (i)}<li>{s}</li>{/each}</ul>
    </div>
  {/if}

  {#if v.state === "done"}
    {#if !v.website}<SaveCopy source={{ check_up: arg }} label={t("Save a copy")} names />{/if}
    {#if v.system}
      <ReadySwitch ready={CHECK_UP} what={t("Check every week")} note={t("Every Monday morning, for all your systems. You are told only when something was fixed or is new.")} />
    {/if}
    {#if v.earlier.length}
      <Section id="earlier" title={t("Other check-ups")}>
        <ul class="earlier">
          {#each v.earlier as c (c.id)}<li><a href={to("checkup", c.id)}>{new Date(c.made).toLocaleString(locale())}</a><span class="quiet">{c.words}{#if c.change}{" · " + c.change}{/if}</span></li>{/each}
        </ul>
      </Section>
    {/if}
    <div class="buttons">
      {#if sure}
        <Button kind="quiet" onclick={() => (sure = false)}>{t("Keep it")}</Button>
        <Button disabled={!!busy} onclick={remove}>{t("Delete it for good")}</Button>
      {:else}
        <Button kind="quiet" onclick={() => (sure = true)}>{t("Delete this check-up")}</Button>
      {/if}
    </div>
  {/if}
{/if}

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  .now{color:var(--text-2);font-size:16px}
  .sum{display:flex;flex-direction:column;gap:6px;overflow-wrap:anywhere}
  .words{font-size:20px;font-weight:500}
  .buttons{display:flex;flex-wrap:wrap;gap:10px}
  .quiet{color:var(--text-2);font-size:14px;font-weight:400}
  section{display:flex;flex-direction:column;gap:12px;min-width:0}
  h2{display:flex;align-items:center;gap:12px;font-size:20px;font-weight:600}
  h3{font-size:17px;font-weight:600;line-height:1.35}
  ul{margin:0;padding:0;list-style:none}
  .list{border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .list > li{display:flex;flex-direction:column;gap:8px;padding:18px 20px;overflow-wrap:anywhere}
  .list > li > p{max-width:75ch}
  .list > li + li{border-top:1px solid var(--border)}
  .fine > li{padding:12px 20px}
  .fine h3{font-size:16px;font-weight:400}
  .site{display:block;color:var(--text-2);font-size:14px;font-weight:400}
  .new{margin-left:10px;padding:2px 8px;border:1px solid var(--border-strong);border-radius:6px;font-size:13px;font-weight:500;white-space:nowrap}
  .items{display:flex;flex-direction:column;gap:4px;padding-left:14px;border-left:2px solid var(--border);font-size:15px}
  .items .quiet{display:block}
  .skipped{display:flex;flex-direction:column;gap:6px;color:var(--text-2);font-size:15px}
  .skipped h3{font-size:15px}
  .earlier{display:flex;flex-direction:column;gap:10px}
  .earlier li{display:flex;flex-wrap:wrap;gap:4px 14px;align-items:baseline}
  a{color:inherit;text-underline-offset:3px}
</style>
