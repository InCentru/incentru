<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { post, put } from "../lib/api";
  import type { Answers } from "../lib/cache";
  import { copyText } from "../lib/copies";
  import { setDraft, setSteps } from "../lib/draft";
  import { locale, t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, find, keep, learnRights, redraw, refreshOverview, shownSystems, toast, tryCompany as startCompany, whileOpen } from "../lib/store.svelte";
  import type { Fix, Health, HealthItem, Routine } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ClientPick from "../parts/ClientPick.svelte";
  import Card from "../parts/Card.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import IconBox from "../parts/IconBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SearchField from "../parts/SearchField.svelte";
  import Section from "../parts/Section.svelte";
  import Tile from "../parts/Tile.svelte";
  import { isTheirs, manages, onServer } from "../lib/target.svelte";
  import { leavingFor } from "./access";
  import { homeView, type Offer } from "./home";

  let now = $state(new Date());
  const view = $derived(homeView(answers(), now, shownSystems()));
  const date = $derived(now.toLocaleDateString(locale(), { weekday: "long", day: "numeric", month: "long" }));

  // Each part of Home has its own request, so a slow or broken one holds up only its own part.
  let errors = $state<Partial<Record<keyof Answers, string>>>({});
  async function load(part: keyof Answers, path: string) {
    try {
      await ask(part, path);
      delete errors[part];
    } catch (e) {
      errors[part] = (e as Error).message;
    }
  }
  async function loadOverview() {
    try {
      const o = await refreshOverview();
      delete errors.overview;
      if (o.approvals_pending) load("approvals", "/api/approvals?names=1");
      else keep({ approvals: undefined });
    } catch (e) {
      errors.overview = (e as Error).message;
    }
  }
  /** lookAgain asks for what may wait for the person by now. A failure shows when Home loads in full. */
  async function lookAgain() {
    now = new Date();
    const o = await refreshOverview();
    if (o.approvals_pending) await ask("approvals", "/api/approvals?names=1");
    else keep({ approvals: undefined });
    await Promise.all([ask("findings", "/api/routine-findings"), ask("activity", "/api/activity?days=1")]);
  }
  function loadAll() {
    now = new Date();
    loadOverview();
    load("connections", "/api/connections");
    load("tasks", "/api/tasks");
    load("index", "/api/index");
    load("activity", "/api/activity?days=1");
    load("findings", "/api/routine-findings");
    learnRights().catch(() => {}).then(() => {
      if (isTheirs()) load("offer", "/api/ai-job-offer");
      // Testing the systems can take seconds: the last answer stays on the screen until then.
      if (manages()) load("health", "/api/health");
    });
  }
  $effect(() => {
    void app.routeId;
    untrack(loadAll);
  });
  onMount(() => {
    const back = () => {
      if (document.visibilityState === "visible") loadAll();
    };
    document.addEventListener("visibilitychange", back);
    const stop = whileOpen(() => lookAgain().catch(() => {}));
    return () => {
      stop();
      document.removeEventListener("visibilitychange", back);
    };
  });

  let marked = false;
  $effect(() => {
    if (marked || !(view.empty || view.systems.length)) return;
    marked = true;
    performance.mark("home");
  });

  // busy is the button that works now, so it can't be pressed twice.
  let busy = $state("");
  let failed = $state<Record<string, string>>({});
  async function repair(key: string, item: HealthItem, fix: Fix) {
    busy = key + fix.action;
    delete failed[key];
    try {
      const health = await post<Health>("/api/health/fix", { action: fix.action, subject: item.subject || "" });
      keep({ health });
      if (health.message) toast(health.message);
    } catch (e) {
      failed[key] = (e as Error).message;
    }
    busy = "";
  }

  /** takeAway opens "Someone is leaving" for the one person who left, or the list of them. */
  async function takeAway(e: MouseEvent) {
    e.preventDefault();
    const href = await leavingFor(answers().tasks || []).catch(() => "");
    location.hash = href || to("people", "left");
  }

  async function gotIt(key: string, run: string) {
    busy = key;
    delete failed[key];
    try {
      await post(`/api/routine-runs/${encodeURIComponent(run)}/seen`);
      keep({ findings: (answers().findings || []).filter((r) => r.id !== run) });
    } catch (e) {
      failed[key] = (e as Error).message;
    }
    busy = "";
  }

  const answerOffer = (key: string, answer: "shown" | "opened" | "no") => put("/api/ai-job-offer", { key, answer });
  let told = "";
  $effect(() => {
    const key = view.offer?.from.key;
    if (!key || key === told) return;
    told = key;
    // Nobody asked for the offer, so a problem with it is not worth a message.
    answerOffer(key, "shown").catch(() => {});
  });
  async function openOffer(o: Offer) {
    if (o.from.steps?.length) setSteps(o.from.steps);
    if (o.from.routine) setDraft($state.snapshot(o.from.routine) as Routine);
    await answerOffer(o.from.key, "opened").catch(() => {});
    keep({ offer: null });
    location.hash = o.href;
  }
  async function copyRequest(text: string) {
    toast((await copyText(text)) ? t("Copied") : t("Couldn't copy"), false);
  }
  async function noThanks(o: Offer) {
    busy = "offer";
    delete failed.offer;
    try {
      await answerOffer(o.from.key, "no");
      keep({ offer: null });
    } catch (e) {
      failed.offer = (e as Error).message;
    }
    busy = "";
  }

  async function tryMadeUp() {
    busy = "company";
    delete failed.company;
    try {
      await startCompany();
      redraw();
    } catch (e) {
      failed.company = (e as Error).message;
    }
    busy = "";
  }
</script>

{#snippet fixButton(key: string, item: HealthItem, fix: Fix, first: boolean)}
  {#if fix.link}
    <Button kind={first ? "primary" : "secondary"} href={fix.link}>{fix.label}</Button>
  {:else}
    <Button kind={first ? "primary" : "secondary"} disabled={!!busy} onclick={() => repair(key, item, fix)}>
      {busy === key + fix.action ? t("Working…") : fix.label}
    </Button>
  {/if}
{/snippet}

{#snippet needs()}
  {#if view.needs.length || errors.overview || errors.health || errors.approvals || errors.findings}
    <Section id="needs" title={t("Needs you")}>
      {#each view.needs as need (need.key)}
        <Card title={need.title}>
          {#snippet dot()}<Dot state={need.dot} size={12} />{/snippet}
          {#if need.lines.length}
            <ul class="lines">{#each need.lines as line, i (i)}<li>{line}</li>{/each}</ul>
          {/if}
          {#if failed[need.key]}<ErrorBox text={failed[need.key]} />{/if}
          {#snippet buttons()}
            {#if need.button}<Button kind="primary" href={need.button.href} onclick={need.left ? takeAway : undefined}>{need.button.label}</Button>{/if}
            {#if need.item?.fix}{@render fixButton(need.key, need.item, need.item.fix, true)}{/if}
            {#if need.item?.more}{@render fixButton(need.key, need.item, need.item.more, false)}{/if}
            {#if need.seen}
              {@const run = need.seen}
              <Button kind="secondary" disabled={!!busy} onclick={() => gotIt(need.key, run)}>
                {busy === need.key ? t("Working…") : t("Got it")}
              </Button>
            {/if}
          {/snippet}
        </Card>
      {/each}
      {#each new Set([errors.overview, errors.approvals, errors.findings, errors.health].filter((e) => e !== undefined)) as text (text)}
        <ErrorBox {text} />
      {/each}
    </Section>
  {/if}
{/snippet}

<PageHeader above={date} title={view.title}>{#if !view.empty}<ClientPick />{/if}</PageHeader>

{#if view.empty && !manages()}
  <Empty icon="plug" title={t("No system yet")}><p>{t("The people who look after incentru have not given you a system yet.")}</p></Empty>
  {@render needs()}
{:else if view.empty}
  <section class="start" aria-labelledby="start">
    <h2 id="start">{t("Look after all your systems from one place.")}</h2>
    {#if onServer()}
      <p>{t("Find people, fix accounts and get told when something needs you. Your sign-ins and data stay on this server. It works with or without an AI tool.")}</p>
    {:else}
      <p>{t("Find people, fix accounts and get told when something needs you. Your sign-ins and data stay on this computer. It works with or without an AI tool.")}</p>
    {/if}
    <div class="choices">
      <Tile href="#start/quick" title={t("Quick start")}>
        {#snippet picture()}<IconBox name="start" />{/snippet}
        {#snippet line()}{t("3 questions, about 2 minutes. You can change everything later.")}{/snippet}
      </Tile>
      <Tile onclick={tryMadeUp} disabled={!!busy} title={busy === "company" ? t("Working…") : t("Try it on a made-up company first")}>
        {#snippet picture()}<IconBox name="company" />{/snippet}
        {#snippet line()}{t("Invented people, tickets, laptops, a chat, files, a website and a shop. Nothing real is touched.")}{/snippet}
      </Tile>
      <Tile href="#data/import" title={t("Bring my setup from another computer")}>
        {#snippet picture()}<IconBox name="box" />{/snippet}
        {#snippet line()}{t("Open the file you saved, with its passphrase.")}{/snippet}
      </Tile>
    </div>
    {#if failed.company}<ErrorBox text={failed.company} />{/if}
  </section>
  {@render needs()}
{:else if answers().connections || errors.connections}
  <SearchField onsearch={find} />

  {@render needs()}

  {#if view.offer}
    {@const offer = view.offer}
    <Card title={offer.title}>
      {#each offer.lines as line, i (i)}<p>{line}</p>{/each}
      {#if failed.offer}<ErrorBox text={failed.offer} />{/if}
      {#snippet buttons()}
        <Button kind="secondary" disabled={!!busy} onclick={() => openOffer(offer)}>{offer.button}</Button>
        {#if offer.from.request}<Button kind="secondary" onclick={() => copyRequest(offer.from.request!)}>{t("Copy the request for your AI tool")}</Button>{/if}
        <Button kind="quiet" disabled={!!busy} onclick={() => noThanks(offer)}>{t("No thanks")}</Button>
      {/snippet}
    </Card>
  {/if}

  <Section id="do" title={t("Do something")} more={{ label: t("All tasks"), href: "#tasks" }}>
    <div class="jobs">
      {#each view.jobs as job (job.key)}
        <Tile href={job.href} title={job.title}>
          {#snippet picture()}<IconBox name={job.icon} />{/snippet}
          {#snippet line()}{job.line}{/snippet}
        </Tile>
      {/each}
    </div>
  </Section>

  <Section id="systems" title={t("Your systems")} more={{ label: t("All systems"), href: "#systems" }}>
    {#if errors.connections}<ErrorBox text={errors.connections} />{/if}
    <div class="systems">
      {#each view.systems as system (system.name)}
        <Tile small href={to("connections", system.name)} title={system.name}>
          {#snippet picture()}<Mark url={system.logo} label={system.connector} />{/snippet}
          {#snippet line()}<Dot state={system.dot} />{system.words}{/snippet}
        </Tile>
      {:else}
        {#if answers().connections}<p class="today">{t("No system is under this client yet.")}</p>{/if}
      {/each}
    </div>
    {#if view.more}<p class="today"><a href="#systems">{tn(view.more, "and {n} more", "and {n} more")}</a></p>{/if}
  </Section>

  {#if errors.activity}
    <ErrorBox text={errors.activity} />
  {:else if view.today}
    <p class="today">{view.today} <a href="#activity">{t("See activity")}</a></p>
  {/if}
  {#if view.unfinished && manages()}<p class="today"><a href="#start">{t("Finish setup")}</a></p>{/if}
{/if}

<style>
  .lines{padding-left:20px;list-style:disc}
  .jobs,.systems,.choices{display:grid;gap:12px}
  .jobs{grid-template-columns:repeat(auto-fill,minmax(min(300px,100%),1fr))}
  .systems{grid-template-columns:repeat(auto-fill,minmax(min(250px,100%),1fr))}
  .today{color:var(--text-2);font-size:15px}
  .today a{color:var(--text);text-underline-offset:3px}
  .start{display:flex;flex-direction:column;gap:14px;max-width:720px}
  .start h2{font-size:20px;font-weight:600}
  .start p{color:var(--text-2)}
  .choices{margin-top:8px}
</style>
