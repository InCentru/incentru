<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The first start: what to look after, a first task and an AI tool, one question at a time. Then
  // the app opens on Tasks, with the chosen task and what a first look found. Running it again
  // only adds: it never removes a system.
  import { onMount, tick, untrack } from "svelte";
  import { get, post, put } from "../lib/api";
  import { holdScript } from "../lib/draft";
  import { t } from "../lib/i18n";
  import { app, refreshOverview, toast } from "../lib/store.svelte";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Logo from "../parts/Logo.svelte";
  import Pieces, { type Piece } from "../parts/Pieces.svelte";
  import AI from "./first/AI.svelte";
  import { begin } from "./first/begin";
  import Job from "./first/Job.svelte";
  import Look from "./first/Look.svelte";
  import { first, forget, open, save, take } from "./first/state.svelte";
  import { names, NO_AI, OTHER_AI, setupTool, type Tool } from "./firstrun";

  const MOVE = 420;
  open();
  // "#start/quick" always begins with the first question.
  $effect(() => {
    if (app.route.arg === "quick") untrack(() => (first.saved.step = 0));
  });
  $effect(save);

  let tools = $state.raw<Tool[]>([]);
  let error = $state("");
  let busy = $state(false);
  let stage = $state<"" | "join" | "fly">("");
  onMount(() => {
    get<{ tools: Tool[] | null }>("/api/mcp").then((m) => (tools = m.tools || []), () => {});
  });

  const s = $derived(first.saved);
  const tool = $derived(s.ai === OTHER_AI ? t("Your AI tool") : tools.find((x) => x.id === s.ai)?.name || "");
  const holds = $derived(s.added.length === 1 ? s.added[0].holds || s.added[0].name : names(s.added.map((a) => a.name)));
  const pieces = $derived<[Piece, Piece, Piece]>([
    { look: first.busy || first.reading ? "run" : s.added.length ? "set" : s.step === 0 ? "now" : "dim", title: t("What you look after"), line: holds },
    { look: s.step > 1 ? "set" : s.step === 1 ? "now" : "dim", title: t("The first task"), line: s.step > 1 && s.job ? (s.job.kind === "none" ? t("later") : s.job.title) : "" },
    {
      look: s.ai && s.ai !== NO_AI && s.step === 2 ? "blue" : stage ? "blue" : s.step === 2 ? "now" : "dim", title: t("Your AI, if you use one"),
      line: s.step < 2 ? "" : s.ai === NO_AI ? t("none for now") : tool,
    },
  ]);

  async function to(step: number) {
    error = "";
    s.step = step;
    window.scrollTo(0, 0);
    await tick();
    document.getElementById("title")?.focus({ preventScroll: true });
  }

  /** leave opens the app. The answers go, and the first start doesn't open by itself again. */
  async function leave(hash: string, then?: () => void) {
    await put("/api/first-run", { closed: true }).catch(() => {});
    refreshOverview().catch(() => {});
    if (then) window.addEventListener("hashchange", then, { once: true });
    forget();
    location.hash = hash;
  }

  async function finish() {
    busy = true;
    error = "";
    const add = setupTool(s.ai, tools);
    try {
      if (add) await post("/api/mcp/setup", { id: add.id, project: "", rules: true });
    } catch (e) {
      error = (e as Error).message;
      busy = false;
      return;
    }
    const job = s.job && { ...s.job };
    const script = first.script;
    if (!matchMedia("(prefers-reduced-motion: reduce)").matches && matchMedia("(min-width: 1001px)").matches) {
      stage = "join";
      await new Promise((ok) => setTimeout(ok, MOVE));
      stage = "fly";
      await new Promise((ok) => setTimeout(ok, MOVE));
    }
    if (job?.kind === "script" && script) {
      holdScript(script.src, "");
      await leave("#script");
    } else if (s.ai === OTHER_AI && (!job || job.kind === "none")) await leave("#ai-tools");
    else {
      const paste = s.ai === OTHER_AI;
      await leave("#tasks", job && job.kind !== "none" ? () => void begin(job) : undefined);
      if (add) toast(t("Close {tool} and open it again, so it sees incentru.", { tool: add.name }));
      if (paste) toast(t("To connect your AI tool, open Settings, then AI tools. It shows what to paste."));
    }
  }

  function drop(e: DragEvent) {
    e.preventDefault();
    if (!stage && !busy) void take(e.dataTransfer?.files[0]);
  }
</script>

<!-- A file dropped anywhere is read, never opened by the browser in place of the app. -->
<svelte:window ondragover={(e) => e.preventDefault()} ondrop={drop} />

<div class="start">
  {#if !stage}
    <main>
      <header>
        <Logo size={22} /><span class="name">{"incentru"}</span>
        <Button kind="quiet" onclick={() => leave("#tasks")}>{t("Skip")}</Button>
      </header>
      <p class="step" role="status">{t("Step {n} of {total}", { n: s.step + 1, total: 3 })}</p>
      {#key s.step}
        <div class="question">
          {#if s.step === 0}<Look onnext={() => to(1)} onleave={() => leave("#tasks")} />
          {:else if s.step === 1}<Job onnext={() => to(2)} onback={() => to(0)} />
          {:else}<AI {tools} {busy} onnext={finish} onback={() => to(1)} />{/if}
          {#if error}<ErrorBox text={error} />{/if}
        </div>
      {/key}
    </main>
  {/if}
  <Pieces {pieces} join={!!stage} fly={stage === "fly"} />
</div>

<style>
  .start{display:flex;height:100vh;height:100dvh;overflow:hidden}
  main{flex:1;min-width:0;display:flex;flex-direction:column;overflow-y:auto}
  header{flex:none;display:flex;align-items:center;gap:8px;min-height:54px;padding:0 16px}
  .name{flex:1;font-size:14px;font-weight:600}
  .step{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}
  .question{width:100%;max-width:680px;margin:0 auto;padding:clamp(10px,8vh,96px) 40px 36px;display:flex;flex-direction:column;gap:20px;animation:ic-in var(--in) var(--ease) both}
  .question :global(.words){display:flex;flex-direction:column;gap:8px}
  .question :global(h1){font-size:26px;font-weight:500;line-height:1.25;letter-spacing:-.012em;text-wrap:balance}
  .question :global(h1:focus){outline:none}
  .question :global(.words p){max-width:58ch;color:var(--t2);text-wrap:pretty}
  @media (max-width:1140px){.question{padding-inline:28px}}
  @media (max-width:640px){.question{padding-inline:16px}.question :global(h1){font-size:22px}}
</style>
