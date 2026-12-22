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
  import { answers, app, ask, refreshOverview, tryCompany } from "../lib/store.svelte";
  import type { ConnectorInfo, TestResult } from "../lib/systemtypes";
  import type { Connection, ReadyRoutine, RoutineRun, RoutineSummary } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ConnectOne from "../parts/ConnectOne.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Logo from "../parts/Logo.svelte";
  import { aiOptions, doneTitle, findings, KINDS, NO_AI, nextLine, OTHER, OTHER_AI, setupTool, signedLine, steps, type Tool } from "./firstrun";
  import { WEBSITE } from "./systems";
  import { problems } from "./home";

  // Where the person is, kept for this window so a reload comes back to the same question.
  const KEY = "incentru.firstrun";
  interface Saved {
    step: number;
    picked: string[];
    at: number;
    ai: string;
    signed: Record<string, string>;
  }
  const fresh = (): Saved => ({ step: 0, picked: [], at: 0, ai: NO_AI, signed: {} });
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
  let taken = $state<string[]>([]);
  let tools = $state<Tool[]>([]);
  let error = $state("");
  let busy = $state("");

  onMount(async () => {
    try {
      const [all, have, mcp] = await Promise.all([
        get<ConnectorInfo[] | null>("/api/connectors"),
        get<Connection[] | null>("/api/connections").catch(() => []),
        get<{ tools: Tool[] | null }>("/api/mcp").catch(() => ({ tools: [] })),
      ]);
      connectors = all || [];
      taken = (have || []).map((c) => c.name);
      tools = mcp.tools || [];
    } catch (e) {
      error = (e as Error).message;
    }
    if (s.step === 4) void check();
  });

  const plan = $derived(steps(s.picked, connectors));
  const here = $derived(plan[Math.min(s.at, plan.length - 1)]);
  let option = $state(0);
  const connector = $derived(here?.options[Math.min(option, here.options.length - 1)]);
  const options = $derived(aiOptions(tools));

  function go(step: number) {
    error = "";
    s.step = step;
    window.scrollTo(0, 0);
  }
  function toggle(key: string) {
    s.picked = s.picked.includes(key) ? s.picked.filter((k) => k !== key) : [...s.picked, key];
  }
  function next() {
    option = 0;
    if (s.step === 1) {
      s.at = 0;
      go(plan.length || s.picked.includes(OTHER) ? 2 : 3);
    } else if (s.at < plan.length - 1) {
      s.at++;
      window.scrollTo(0, 0);
    } else go(3);
  }
  function back() {
    option = 0;
    if (s.step === 2 && s.at > 0) s.at--;
    else if (s.step === 3 && (plan.length || s.picked.includes(OTHER))) go(2);
    else go(s.step - 1);
  }
  function signedIn(name: string, result?: TestResult) {
    taken = [...taken, name];
    s.signed = { ...s.signed, [here.kind.key]: signedLine(name, result?.counts) };
  }

  async function madeUp() {
    busy = "company";
    try {
      await tryCompany();
      location.hash = "#home";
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
    try {
      systems = (await refreshOverview()).connections;
      if (systems) {
        const ready = (await get<ReadyRoutine[] | null>("/api/routines/ready")) || [];
        const plain = ready.filter((r) => r.available && !r.on && !r.task && !(r.inputs || []).some((i) => i.required));
        await Promise.all(
          plain.map(async (r) => {
            try {
              const on = await post<RoutineSummary>("/api/routines", { ready: r.key, inputs: {}, ask_first: true });
              runs.push(await post<RoutineRun>(`/api/routines/${encodeURIComponent(on.id)}/run`));
            } catch {
              /* a check that can't run now runs at its time */
            }
          }),
        );
      }
      await ask("health", "/api/health").catch(() => {});
    } catch {
      /* the screen still says what it can */
    }
    found = findings(runs, problems(answers()));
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
      {#if s.step >= 1 && s.step <= 3}<span class="count">{t("Question {n} of 3", { n: s.step })}</span>{/if}
    </div>

    {#if s.step === 0}
      <section>
        <div class="words">
          <h1 class="big">{t("Look after all your systems from one place.")}</h1>
          <p>{t("Find people, fix accounts and get told when something needs you. Your sign-ins and data stay on this computer. Use it with an AI tool if you like; it works without one.")}</p>
        </div>
        <div class="choices">
          <button type="button" class="choice main" onclick={() => go(1)}>
            <span class="name">{t("Quick start")}</span><span class="hint">{t("3 questions, about 2 minutes. You can change everything later.")}</span>
          </button>
          <button type="button" class="choice" disabled={!!busy} onclick={madeUp}>
            <span class="name">{busy === "company" ? t("Working…") : t("Try it on a made-up company first")}</span><span class="hint">{t("Invented people, tickets, a website and a shop. Nothing real is touched.")}</span>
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
        <div class="tiles" role="group" aria-label={t("What do you look after?")}>
          {#each KINDS as kind (kind.key)}
            <button type="button" class="tile" aria-pressed={s.picked.includes(kind.key)} onclick={() => toggle(kind.key)}>
              <span class="name">{t(kind.name)}</span><span class="hint">{t(kind.hint)}</span>
            </button>
          {/each}
        </div>
        <div class="nav">
          <Button size="large" onclick={back}>{t("Back")}</Button>
          <Button kind="primary" size="large" onclick={next}>{s.picked.length ? t("Next") : t("Skip for now")}</Button>
        </div>
      </section>
    {:else if s.step === 2}
      <section>
        {#if here && connector}
          <div class="words">
            {#if connector.key === WEBSITE}
              <h1>{t("Add {system}", { system: t(here.kind.inSentence ?? here.kind.name) })}</h1>
              <p>{t("Only its address is needed. incentru checks it from this computer, without signing in.")}</p>
            {:else}
              <h1>{t("Sign in to {system}", { system: t(here.kind.inSentence ?? here.kind.name) })}</h1>
              <p>{t("incentru keeps the sign-in encrypted on this computer and never sends it anywhere else.")}</p>
            {/if}
          </div>
          {#if s.signed[here.kind.key]}
            <div class="said" role="status">
              <svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="var(--ok)" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7.5"></path></svg>
              <span>{s.signed[here.kind.key]}</span>
            </div>
          {:else}
            {#if here.options.length > 1}
              <div class="which" role="group" aria-label={t("Which one?")}>
                {#each here.options as o, i (o.key)}
                  <button type="button" class="tile small" aria-pressed={i === option} onclick={() => (option = i)}><span class="name">{o.name || o.key}</span></button>
                {/each}
              </div>
            {/if}
            <div>{#key connector.key}<ConnectOne {connector} {taken} ondone={signedIn} />{/key}</div>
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
          <Button size="large" href="#connect">{t("Add a system")}</Button>
        {/if}
        <div class="nav">
          <Button size="large" onclick={back}>{t("Back")}</Button>
          <Button kind={here && !s.signed[here.kind.key] ? "secondary" : "primary"} size="large" onclick={next}>{here && !s.signed[here.kind.key] ? t("Skip for now") : t("Next")}</Button>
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
        <div class="nav">
          <Button size="large" onclick={back}>{t("Back")}</Button>
          <Button kind="primary" size="large" disabled={!!busy} onclick={finish}>{busy === "finish" ? t("Working…") : t("Finish")}</Button>
        </div>
      </section>
    {:else}
      <section>
        <div class="words">
          <h1>{checking ? t("Running the first checks…") : doneTitle(found.length, systems)}</h1>
          <p>
            {systems
              ? t("It runs in the background and checks your systems every morning. It tells you on this computer when something needs you.")
              : t("Add your first system from Systems whenever you're ready.")}
          </p>
        </div>
        {#if !checking && found.length}
          <ul class="found">
            {#each found as line, i (i)}<li><span class="dot" aria-hidden="true"></span>{line}</li>{/each}
          </ul>
        {/if}
        <div class="end">
          <Button kind="primary" size="large" href="#home" onclick={done}>{t("Open incentru")}</Button>
          {#if s.ai === OTHER_AI}<Button size="large" href="#ai-tools" onclick={done}>{t("Add incentru to your AI tool")}</Button>{/if}
        </div>
      </section>
    {/if}
    {#if error}<ErrorBox text={error} />{/if}
  </div>
</div>

<style>
  .page{min-height:100vh;box-sizing:border-box;padding:48px 24px;display:flex;justify-content:center}
  .column{width:100%;max-width:780px;display:flex;flex-direction:column;gap:30px}
  .top{display:flex;align-items:center;justify-content:space-between;gap:16px}
  .brand{display:flex;align-items:center;gap:12px;font-size:18px;font-weight:600}
  .count{font-size:15px;color:var(--text-2)}
  section{display:flex;flex-direction:column;gap:22px}
  .words{display:flex;flex-direction:column;gap:8px}
  h1{margin:0;font-size:32px;line-height:1.2;font-weight:600}
  h1.big{font-size:40px;line-height:1.15}
  .words p{margin:0;font-size:17px;line-height:1.5;color:var(--text-2)}
  .choices{display:flex;flex-direction:column;gap:12px}
  .choice,.tile{display:flex;flex-direction:column;align-items:flex-start;gap:4px;box-sizing:border-box;font:inherit;text-align:left;cursor:pointer;color:var(--text);text-decoration:none}
  .choice{padding:20px 24px;border-radius:16px;border:1px solid var(--border-strong);background:var(--surface)}
  .choice:hover{background:var(--tile-over)}
  .choice.main{padding:22px 24px;border:0;background:var(--primary);color:var(--on-primary)}
  .choice.main:hover{background:var(--primary-over)}
  .choice .name{font-size:18px;font-weight:600}
  .choice.main .name{font-size:19px}
  .choice .hint{font-size:15px;color:var(--text-2)}
  .choice.main .hint{color:var(--on-primary);opacity:.8}
  .tiles{display:grid;grid-template-columns:repeat(auto-fill,minmax(230px,1fr));gap:12px}
  .tile{min-height:84px;padding:16px 18px;border-radius:14px;background:var(--surface);border:2px solid var(--border)}
  .tile[aria-pressed="true"],.tile[aria-checked="true"]{background:var(--surface-2);border-color:var(--text)}
  .tile .name{font-size:17px;font-weight:600}
  .tile .hint{font-size:14px;color:var(--text-2)}
  .which{display:flex;flex-wrap:wrap;gap:10px}
  .tile.small{min-height:52px;justify-content:center;padding:10px 18px}
  .nav{display:flex;justify-content:space-between;gap:12px}
  .said{display:flex;align-items:center;gap:14px;padding:18px 20px;background:var(--surface);border:1px solid var(--border);border-radius:14px;font-size:17px}
  .dim{margin:0;font-size:15px;color:var(--text-2)}
  .dim:empty{display:none}
  .found{list-style:none;margin:0;padding:0;display:flex;flex-direction:column;gap:10px}
  .found li{display:flex;align-items:center;gap:14px;padding:18px 20px;background:var(--surface);border:1px solid var(--border);border-radius:14px;font-size:17px}
  .dot{width:10px;height:10px;border-radius:50%;background:var(--warn);flex:none}
  .end{display:flex;flex-wrap:wrap;gap:12px}
  @media (max-width:640px){.page{padding:24px 16px} h1{font-size:26px} h1.big{font-size:30px}}
</style>
