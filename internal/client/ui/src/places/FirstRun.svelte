<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The first run: a quick start in three questions (what you look after, sign in, an AI tool),
  // then what the first checks found. Running it again only adds: it never removes a system.
  import { onMount } from "svelte";
  import { get, post, put } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, refreshOverview, tryCompany } from "../lib/store.svelte";
  import type { ConnectionDetail, ConnectorInfo, Integrations, TestResult } from "../lib/systemtypes";
  import type { Connection, ReadyRoutine, RoutineRun, RoutineSummary, TaskSummary } from "../lib/types";
  import PrivacyRecord from "../parts/PrivacyRecord.svelte";
  import Slab from "../parts/Slab.svelte";
  import Suggestions from "../parts/Suggestions.svelte";
  import Button from "../parts/Button.svelte";
  import ConnectOne from "../parts/ConnectOne.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Found from "../parts/Found.svelte";
  import Logo from "../parts/Logo.svelte";
  import Mark from "../parts/Mark.svelte";
  import SiteDown from "../parts/SiteDown.svelte";
  import {
    aiOptions, doneTitle, findings, foundLines, guideFor, kindOf, KINDS, NO_AI, nextLine, nextTasks, offered, OTHER, OTHER_AI, setupTool, signedLine, steps, toTurnOn,
    type Guide, type Offered, type Tool,
  } from "./firstrun";
  import { CHECK_UP, newCheckUp } from "./checkup";
  import { looksLikeAddress } from "./recognise";
  import { WEBSITE } from "./systems";
  import { problems } from "./waiting";

  // Where the person is, kept for this window so a reload comes back to the same question.
  const KEY = "incentru.firstrun";
  interface Saved {
    step: number;
    picked: string[];
    at: number;
    ai: string;
    signed: Record<string, string>;
    /** The names of the systems added. */
    added: string[];
  }
  const fresh = (): Saved => ({ step: 0, picked: [], at: 0, ai: NO_AI, signed: {}, added: [] });
  function load(): Saved {
    try {
      const s = JSON.parse(sessionStorage.getItem(KEY) || "null") as Saved | null;
      if (s && typeof s.step === "number") return { ...fresh(), ...s };
    } catch {
      /* storage unavailable */
    }
    return fresh();
  }
  const s = $state<Saved>(load());
  // "#start/quick" opens the first question, also when the choice screen is already open.
  $effect(() => {
    if (app.route.arg === "quick" && s.step === 0) s.step = 1;
  });
  $effect(() => {
    try {
      sessionStorage.setItem(KEY, JSON.stringify(s));
    } catch {
      /* storage unavailable */
    }
  });

  let connectors = $state<ConnectorInfo[]>([]);
  let offers = $state<Offered[]>([]);
  // looking is set until the marketplace has answered, or can't be reached.
  let looking = $state(true);
  let taken = $state<string[]>([]);
  let tools = $state<Tool[]>([]);
  let guides = $state<Guide[]>([]);
  let error = $state("");
  let busy = $state("");

  onMount(async () => {
    // The questions work without the guides.
    get<Guide[] | null>("/api/guides").then((l) => (guides = l || []), () => {});
    try {
      const [all, have, mcp] = await Promise.all([
        get<ConnectorInfo[] | null>("/api/connectors"),
        get<Connection[] | null>("/api/connections").catch(() => []),
        get<{ tools: Tool[] | null }>("/api/mcp").catch(() => ({ tools: [] })),
      ]);
      connectors = all || [];
      taken = (have || []).map((c) => c.name);
      tools = mcp.tools || [];
      // The marketplace is optional: what is on this computer works without it.
      get<Integrations>("/api/integrations")
        .then((m) => (offers = offered(m.entries || [], connectors)), () => {})
        .finally(() => (looking = false));
    } catch (e) {
      error = (e as Error).message;
    }
    // Opening the page again only reads: the checks were turned on when the questions ended.
    if (s.step === 4) void look();
  });

  const plan = $derived(steps<ConnectorInfo | Offered>(s.picked, [...connectors, ...offers]));
  // The question about signing in is asked only when there is something to sign in to.
  const signsIn = $derived(plan.length > 0 || s.picked.includes(OTHER));
  const total = $derived(signsIn || (s.step === 1 && !s.picked.length && !s.added.length) ? 3 : 2);
  const here = $derived(plan[Math.min(s.at, plan.length - 1)]);
  let option = $state("");
  const chosen = $derived(here?.options.find((o) => o.key === option) || here?.options[0]);
  const offer = $derived(chosen && "offer" in chosen ? chosen : undefined);
  const connector = $derived(chosen && !("offer" in chosen) ? chosen : undefined);
  const guide = $derived(here && guideFor(guides, here.kind.key));
  const options = $derived(aiOptions(tools));
  // An installation that had choices before may show the AI more than a new one does.
  const hidesAll = $derived(!!answers().overview?.hides_all);

  function go(step: number) {
    error = "";
    s.step = step;
    window.scrollTo(0, 0);
  }
  function toggle(key: string) {
    s.picked = s.picked.includes(key) ? s.picked.filter((k) => k !== key) : [...s.picked, key];
  }
  function next() {
    option = "";
    if (s.step === 1) {
      s.at = 0;
      go(signsIn ? 2 : 3);
    } else if (s.at < plan.length - 1) {
      s.at++;
      window.scrollTo(0, 0);
    } else go(3);
  }
  function back() {
    option = "";
    if (s.step === 2 && s.at > 0) s.at--;
    else if (s.step === 3 && signsIn) go(2);
    else go(s.step - 1);
  }
  function signedIn(name: string, result?: TestResult) {
    taken = [...taken, name];
    s.signed = { ...s.signed, [here.kind.key]: signedLine(name, result?.counts) };
    s.added = [...s.added, name];
  }

  let typed = $state("");
  // The address being looked at: only once the person asks, never while they type.
  let looked = $state("");
  // names are the ones taken when the address was looked at; the systems added there add theirs.
  let names = $state.raw<string[]>([]);
  function lookAt(e: Event) {
    e.preventDefault();
    if (!looksLikeAddress(typed)) return;
    names = taken;
    looked = typed.trim();
  }
  function foundOne(name: string, key: string, result?: TestResult) {
    taken = [...taken, name];
    s.added = [...s.added, name];
    const kind = kindOf(key);
    if (kind) s.signed = { ...s.signed, [kind]: signedLine(name, result?.counts) };
  }

  /** bring installs a system from the marketplace; its sign-in follows on the same screen. */
  async function bring(o: Offered) {
    busy = "bring";
    error = "";
    try {
      await post("/api/integrations/install", { key: o.key, version: "" });
      connectors = (await get<ConnectorInfo[] | null>("/api/connectors")) || [];
      offers = offers.filter((x) => !connectors.some((c) => c.key === x.key));
      option = o.key;
    } catch (e) {
      error = (e as Error).message;
    }
    busy = "";
  }

  async function madeUp() {
    busy = "company";
    try {
      await tryCompany();
      location.hash = "#tasks";
    } catch (e) {
      error = (e as Error).message;
    }
    busy = "";
  }

  async function finish() {
    busy = "finish";
    error = "";
    try {
      const tool = setupTool(s.ai, tools);
      if (tool) await post("/api/mcp/setup", { id: tool.id, project: "", rules: true });
      await put("/api/first-run", { closed: true });
      go(4);
      void check();
    } catch (e) {
      error = (e as Error).message;
    }
    busy = "";
  }

  // The first checks: every ready check that needs no answers and makes no change is turned on and
  // run once. What they and the health check find is shown on the last screen.
  let checking = $state(false);
  let found = $state<string[]>([]);
  let systems = $state(0);
  async function check() {
    checking = true;
    const runs: RoutineRun[] = [];
    void see();
    try {
      systems = (await refreshOverview()).connections;
      if (systems) {
        const ready = (await get<ReadyRoutine[] | null>("/api/routines/ready")) || [];
        await Promise.all(
          toTurnOn(ready).map(async (r) => {
            try {
              // The check-up reads whole websites; the person opens it from the last screen.
              const later = r.key === CHECK_UP;
              const on = await post<RoutineSummary>("/api/routines", { ready: r.key, inputs: {}, ask_first: true });
              if (!later) runs.push(await post<RoutineRun>(`/api/routines/${encodeURIComponent(on.id)}/run`));
            } catch {
              /* a check that can't run now runs at its time */
            }
          }),
        );
      }
    } catch {
      /* the screen still says what it can */
    }
    await look(runs);
  }

  // What the first check of each system added found, and what to do next with them.
  let cards = $state.raw<ConnectionDetail[]>([]);
  let todo = $state.raw<TaskSummary[]>([]);
  const website = $derived(cards.some((c) => c.connector === WEBSITE));
  // The system whose check-up is offered: a website when there is one.
  const first = $derived((cards.find((c) => c.connector === WEBSITE) || cards[0])?.name);
  const websites = $derived((answers().connections || []).filter((c) => c.connector === WEBSITE).length);

  async function see() {
    const [seen, tasks] = await Promise.all([
      Promise.all(s.added.map((name) => get<ConnectionDetail>(`/api/connections/${encodeURIComponent(name)}`).catch(() => null))),
      get<TaskSummary[] | null>("/api/tasks").catch(() => null),
      ask("connections", "/api/connections").catch(() => {}),
      refreshOverview().then((o) => (systems = o.connections), () => {}),
    ]);
    cards = seen.filter((d) => d !== null);
    todo = nextTasks(tasks || [], s.added, cards.filter((c) => c.connector === WEBSITE).map((c) => c.name));
  }
  async function look(runs?: RoutineRun[]) {
    checking = true;
    const [told] = await Promise.all([
      runs || get<RoutineRun[] | null>("/api/routine-findings").catch(() => []),
      see(),
      ask("health", "/api/health").catch(() => {}),
    ]);
    found = findings(told || [], problems(answers()));
    checking = false;
  }

  function done() {
    try {
      sessionStorage.removeItem(KEY);
    } catch {
      /* storage unavailable */
    }
  }
</script>

<div class="page">
  <div class="column">
    <div class="top">
      <span class="brand"><Logo size={34} />{"incentru"}</span>
      {#if s.step >= 1 && s.step <= 3}<span class="count">{t("Question {n} of {total}", { n: s.step === 3 ? total : s.step, total })}</span>{/if}
    </div>

    {#if s.step === 0}
      <section>
        <div class="words">
          <h1 class="big">{t("Look after all your systems from one place.")}</h1>
          <p>{t("Find people, fix accounts and get told when something needs you. Your sign-ins and data stay on this computer. Use it with an AI tool if you like; it works without one.")}</p>
        </div>
        <div class="choices">
          <div class="choice first">
            <span class="about"><span class="name">{t("3 questions, about 2 minutes.")}</span><span class="hint">{t("You can change everything later.")}</span></span>
            <Button kind="primary" onclick={() => go(1)}>{t("Quick start")}</Button>
          </div>
          <button type="button" class="choice" disabled={!!busy} onclick={madeUp}>
            <span class="name">{busy === "company" ? t("Working…") : t("Try it on a made-up company first")}</span><span class="hint">{t("Invented people, tickets, laptops, a chat, files, a website and a shop. Nothing real is touched.")}</span>
          </button>
          <a class="choice" href="#data/import">
            <span class="name">{t("Bring my setup from another computer")}</span><span class="hint">{t("Open the file you saved, with its passphrase.")}</span>
          </a>
        </div>
      </section>
    {:else if s.step === 1}
      <section>
        <div class="words">
          <h1>{t("What do you look after?")}</h1>
          <p>{t("Pick all that apply. incentru will help you connect them, one at a time.")}</p>
        </div>
        <form class="ask" onsubmit={lookAt}>
          <label for="quick-address">{t("Have a website or a system with an address? Type it, and incentru says what is there.")}</label>
          <div>
            <input id="quick-address" class="in" type="text" inputmode="url" bind:value={typed} oninput={() => (looked = "")} placeholder={t("example.org")} autocomplete="off" autocapitalize="off" spellcheck="false" />
            <Button type="submit" disabled={!looksLikeAddress(typed)}>{t("See what is there")}</Button>
          </div>
        </form>
        {#if looked}<Found address={looked} taken={names} onadded={foundOne} />{/if}
        <div class="tiles" role="group" aria-label={t("What do you look after?")}>
          {#each KINDS as kind (kind.key)}
            <button type="button" class="tile" aria-pressed={s.picked.includes(kind.key)} onclick={() => toggle(kind.key)}>
              <span class="name">{t(kind.name)}</span><span class="hint">{t(kind.hint)}</span>
            </button>
          {/each}
        </div>
        <div class="nav">
          <Button onclick={back}>{t("Back")}</Button>
          <Button kind="primary" onclick={next}>{s.picked.length || s.added.length ? t("Next") : t("Skip for now")}</Button>
        </div>
      </section>
    {:else if s.step === 2}
      <section>
        {#if here}
          <div class="words">
            {#if !connector}
              <h1>{t("Add {system}", { system: t(here.kind.inSentence ?? here.kind.name) })}</h1>
              {#if !chosen}<p>{looking ? t("Looking for it…") : t("This can't be added right now, because the list of systems can't be reached. You can add it later from Systems.")}</p>{/if}
            {:else if connector.key === WEBSITE}
              <h1>{t("Add {system}", { system: t(here.kind.inSentence ?? here.kind.name) })}</h1>
              <p>{t("Only its address is needed. incentru checks it from this computer, without signing in.")}</p>
            {:else}
              <h1>{t("Sign in to {system}", { system: t(here.kind.inSentence ?? here.kind.name) })}</h1>
              <p>{t("incentru keeps the sign-in encrypted on this computer and never sends it anywhere else.")}</p>
            {/if}
            {#if guide}<a class="guide" href={guide.url} target="_blank" rel="noopener noreferrer">{t("Step-by-step guide: {title}", { title: guide.title })}</a>{/if}
          </div>
          {#if s.signed[here.kind.key]}
            <div class="said" role="status">
              <Slab state="done" />
              <span>{s.signed[here.kind.key]}</span>
            </div>
          {:else}
            {#if here.options.length > 1}
              <div class="which" role="group" aria-label={t("Which one?")}>
                {#each here.options as o (o.key)}
                  <button type="button" class="tile small" aria-pressed={o === chosen} onclick={() => (option = o.key)}><span class="name">{o.name || o.key}</span></button>
                {/each}
              </div>
            {/if}
            {#if connector}
              <div>{#key connector.key}<ConnectOne {connector} {taken} ondone={signedIn} />{/key}</div>
            {:else if offer}
              <div class="bring">
                <p><strong>{offer.name || offer.key}</strong>{#if offer.description}<span class="dim">{offer.description}</span>{/if}</p>
                <Button kind="primary" disabled={!!busy} onclick={() => bring(offer)}>{busy === "bring" ? t("Working…") : t("Set up")}</Button>
              </div>
            {/if}
          {/if}
          {#if s.at === plan.length - 1 && s.picked.includes(OTHER)}
            <p class="dim">{t("For anything else, pick it from all the systems incentru can connect:")} <a href="#connect">{t("Add a system")}</a></p>
          {/if}
          <p class="dim">{nextLine(plan.slice(s.at + 1))}</p>
        {:else}
          <div class="words">
            <h1>{t("Add your other systems")}</h1>
            <p>{t("Pick them from all the systems incentru can connect. You can do it now or later from Systems.")}</p>
          </div>
          <Button href="#connect">{t("Add a system")}</Button>
        {/if}
        <div class="nav">
          <Button onclick={back}>{t("Back")}</Button>
          <Button kind={here && !s.signed[here.kind.key] ? "secondary" : "primary"} onclick={next}>{here && !s.signed[here.kind.key] ? t("Skip for now") : t("Next")}</Button>
        </div>
      </section>
    {:else if s.step === 3}
      <section>
        <div class="words">
          <h1>{t("Do you use an AI tool?")}</h1>
          <p>{t("You don't need one. If you use one, incentru lets it work on your systems while it only sees stand-ins such as [name 1] instead of people's details.")}</p>
        </div>
        <div class="choices" role="radiogroup" aria-label={t("Do you use an AI tool?")}>
          {#each options as o (o.id)}
            <button type="button" class="tile" role="radio" aria-checked={s.ai === o.id} onclick={() => (s.ai = o.id)}>
              <span class="name">{o.name}</span><span class="hint">{o.hint}</span>
            </button>
          {/each}
        </div>
        {#if s.ai !== NO_AI && hidesAll}
          <p>{t("Your AI starts with field names and counts only, and you choose what else it sees.")}</p>
          <PrivacyRecord example={{ name: "Mei", status: "open" }} masked={{ name: "[name 1]", status: "[value 1]" }} />
        {/if}
        <div class="nav">
          <Button onclick={back}>{t("Back")}</Button>
          <Button kind="primary" disabled={!!busy} onclick={finish}>{busy === "finish" ? t("Working…") : t("Finish")}</Button>
        </div>
      </section>
    {:else}
      <section>
        <div class="words">
          <h1>{checking ? t("Running the first checks…") : doneTitle(found.length, systems, cards.length)}</h1>
          <p>
            {systems
              ? t("It runs in the background and checks your systems every morning. It tells you on this computer when something needs you.")
              : t("Add your first system from Systems whenever you're ready.")}
          </p>
        </div>
        {#if s.ai !== NO_AI && systems && !checking}<Suggestions />{/if}
        {#if cards.length}
          <ul class="added" aria-label={t("Systems you added")}>
            {#each cards as c (c.name)}
              <li>
                <Mark url={c.logo} label={c.name} />
                <div>
                  <h2>{c.name}</h2>
                  <ul>
                    {#each foundLines(c) as line, i (i)}<li><Dot state={line.state} /><span>{line.text}{#if line.fix}<span class="fix">{line.fix}</span>{/if}</span></li>{/each}
                  </ul>
                </div>
              </li>
            {/each}
          </ul>
        {/if}
        {#if !checking && found.length}
          <ul class="found">
            {#each found as line, i (i)}<li><Dot state="warn" />{line}</li>{/each}
          </ul>
        {/if}
        {#if website && !checking}<SiteDown several={websites > 1} />{/if}
        <div class="end">
          {#if first}<Button kind="primary" href={newCheckUp(first)} onclick={done}>{t("See what to fix")}</Button>{/if}
          <Button kind={first ? "secondary" : "primary"} href="#tasks" onclick={done}>{t("Open incentru")}</Button>
          {#if cards.length && !checking}
            {#each todo as k (k.id)}<Button href={to("task", k.id)} onclick={done}>{k.title}</Button>{/each}
            <Button href="#connect" onclick={done}>{t("Add another system")}</Button>
          {/if}
          {#if s.ai === OTHER_AI}<Button href="#ai-tools" onclick={done}>{t("Add incentru to your AI tool")}</Button>{/if}
        </div>
      </section>
    {/if}
    {#if error}<ErrorBox text={error} />{/if}
  </div>
</div>

<style>
  .page{display:flex;justify-content:center;min-height:100vh;padding:9vh var(--gut) 40px}
  .column{width:100%;max-width:620px;display:flex;flex-direction:column;gap:24px}
  .top{display:flex;align-items:center;justify-content:space-between;gap:12px}
  .brand{display:flex;align-items:center;gap:8px;font-weight:600}
  .count{color:var(--t3);font-size:var(--f-2)}
  section{display:flex;flex-direction:column;gap:16px;animation:ic-in var(--in) var(--ease) both}
  .words{display:flex;flex-direction:column;gap:5px}
  h1{font-size:var(--f-k);line-height:1.25;font-weight:600}
  .words p{color:var(--t2)}
  .guide{align-self:flex-start}
  .choices,.tiles{display:flex;flex-direction:column;border-top:1px solid var(--ln)}
  .choice,.tile{display:flex;flex-direction:column;justify-content:center;gap:1px;width:100%;min-height:56px;padding:8px 10px;border:0;border-bottom:1px solid var(--ln);background:none;color:var(--t1);text-align:left;text-decoration:none;cursor:pointer;transition:background var(--fast)}
  .choice:hover,.tile:hover{background:var(--hov)}
  .choice.first{flex-direction:row;align-items:center;justify-content:space-between;gap:12px;background:none;cursor:auto}
  .about{display:flex;flex-direction:column;gap:1px;min-width:0}
  .name{font-weight:500}
  .hint{color:var(--t2);font-size:var(--f-2)}
  .tile{position:relative;padding-right:36px}
  .tile[aria-pressed="true"],.tile[aria-checked="true"]{background:var(--sel)}
  .tile[aria-pressed="true"]::after,.tile[aria-checked="true"]::after{content:"";position:absolute;right:13px;top:50%;width:10px;height:5px;margin-top:-5px;border:solid var(--acl);border-width:0 0 2px 2px;rotate:-45deg}
  .ask{display:flex;flex-direction:column;gap:6px;color:var(--t2)}
  .ask div{display:flex;flex-wrap:wrap;gap:6px}
  .ask input{flex:1 1 280px;min-width:0}
  .which{display:flex;flex-wrap:wrap;gap:4px}
  .tile.small{width:auto;min-height:var(--ctl);border:0;border-radius:var(--r);background:var(--btn);padding:4px 11px}
  .tile.small[aria-pressed="true"]{background:var(--sel);color:var(--acl)}
  .tile.small::after{display:none}
  .nav{display:flex;justify-content:space-between;gap:8px}
  .said{display:flex;align-items:center;gap:9px}
  .dim{color:var(--t2)}
  .dim:empty{display:none}
  .found,.added,.added ul{display:flex;flex-direction:column;gap:7px}
  .found li,.added ul li{display:flex;align-items:baseline;gap:8px;overflow-wrap:anywhere}
  .added > li{display:flex;gap:11px;padding:9px 0;border-top:1px solid var(--ln)}
  .added > li > div{min-width:0;display:flex;flex-direction:column;gap:5px}
  .added h2{overflow-wrap:anywhere}
  .added .fix{display:block;color:var(--t2)}
  .bring{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px}
  .bring p{flex:1 1 320px;display:flex;flex-direction:column}
  .end{display:flex;flex-wrap:wrap;gap:6px}
  @media (max-width:640px){.page{padding-top:24px}}
</style>
