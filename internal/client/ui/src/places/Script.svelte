<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import { api, get, getHere } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { setSettings, holdScript, takeScript } from "../lib/draft";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { at, correct, lineSet, source, type Mark, type ScriptView, type Source, type System } from "../lib/script";
  import type { OwnTaskLook, TaskForm } from "../lib/types";
  import { app, overview, toast } from "../lib/store.svelte";
  import { sure } from "../lib/sure.svelte";
  import { manages } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import ScriptText from "../parts/ScriptText.svelte";
  import Slab from "../parts/Slab.svelte";
  import Wait from "../parts/Wait.svelte";

  const id = untrack(() => app.route.arg);
  const kinds = ["password", "key", "login", "server", "file", "folder", "person", "mail", "number"];
  let picker = $state<HTMLInputElement>();
  let editor = $state<HTMLDivElement>();
  let paste = $state("");
  let extra = $state("");
  let src = $state.raw<Source>();
  let view = $state.raw<ScriptView>();
  let selected = $state.raw<Mark>();
  let busy = $state(false);
  let problem = $state("");
  let keep = $state(false);
  let fallback = $state("");
  let closed = false;

  /** 0 while the script is read, 1 while its values are taken out, 2 when that is done. */
  let stage = $state(2);
  let ai = $state(true);
  let timers: ReturnType<typeof setTimeout>[] = [];
  const still = () => !window.matchMedia || window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const later = (ms: number, fn: () => void) => timers.push(setTimeout(fn, ms));

  let look = $state.raw<OwnTaskLook>();
  let shown = $state(0);
  let pointed = $state<number | null>(null);

  const tool = $derived.by(() => {
    const o = overview();
    return o && (o.ai_used || o.ai_connected) && o.ai_tool && o.ai_tool !== "your AI tool" ? o.ai_tool : "";
  });
  const lit = $derived(lineSet(look?.steps[pointed ?? (look && shown < look.steps.length ? shown - 1 : -1)]?.lines));

  /** why says what becomes of a value that stays here. */
  function why(m: Mark): string {
    const system = view?.Systems?.find((s, i) => s.Name && Object.values(view?.Settings?.[i] || {}).includes(m.Value || ""));
    const safe = m.Sure ? "" : t("Hidden to be safe") + ". ";
    if (system && !m.SignIn) return safe + t("{name} already has it.", { name: system.Name });
    if (m.SignIn && !m.Sure) return t("Hidden to be safe");
    if (m.SignIn) return safe + (m.Kind === "login" ? t("The connection signs in.") : t("Change this password or key. Anyone who could open the file could read it."));
    return safe + t("Becomes a setting of the task.");
  }
  const kept = $derived.by(() => {
    const groups = new Map<string, Mark[]>();
    for (const m of view?.Marks || []) {
      const say = why(m);
      groups.set(say, [...(groups.get(say) || []), m]);
    }
    return [...groups];
  });
  const count = $derived(view?.Marks?.length || 0);
  const where = $derived(!view ? "" : id || stage === 2 ? t("this is what your AI would get") : t("read on this computer"));
  const say = $derived(
    stage === 0 ? t("Reading your script.")
    : stage === 1 ? t("Taking out what your AI should not see.")
    : count ? tn(count, "{n} value stays on this computer.", "{n} values stay on this computer.")
    : t("Nothing to hide was found."));

  /** read the script again on the page: the line goes down it, and the values fold into their stand-ins. */
  function reading() {
    if (still()) return;
    stage = 0;
    ai = false;
    later(700, () => { stage = 1; ai = true; });
    later(1600, () => (stage = 2));
  }

  async function steps(task: string) {
    try {
      const form = await get<TaskForm>(`/api/tasks/${encodeURIComponent(task)}`);
      if (closed) return;
      look = form.look;
      const n = look?.steps.length || 0;
      shown = still() || n > 20 ? n : Math.min(n, 1);
      for (let i = 2; i <= n && shown < n; i++) later(420 * (i - 1), () => (shown = i));
    } catch { /* the task's own page says what is wrong with it */ }
  }

  onMount(() => {
    let timer: ReturnType<typeof setTimeout>;
    async function check() {
      if (!id || closed) return;
      try {
        const next = await getHere<ScriptView>("/api/scripts/" + encodeURIComponent(id));
        if (closed) return;
        view = next;
        if (next.Task) void steps(next.Task);
        if (!next.Task) timer = setTimeout(check, 3500);
      } catch (e) { problem = (e as Error).message; }
    }
    const waiting = takeScript();
    if (id) void check();
    else if (waiting) void read(waiting);
    return () => { closed = true; clearTimeout(timer); timers.forEach(clearTimeout); };
  });

  /** hand keeps the copy. With copy, the request for an AI tool goes to the clipboard. */
  async function read(input: Source, hand = false, copyIt = true) {
    if (busy) return;
    busy = true;
    problem = "";
    try {
      const next = await api<ScriptView>("POST", hand ? "/api/scripts" : "/api/scripts/read", { ...input, Reviewed: hand ? view?.Text : undefined, KeepOriginal: hand && keep }, true);
      if (closed) return;
      if (hand) {
        if (copyIt) {
          if (await copyText(next.Request)) toast(t("Request copied."));
          else toast(t("Use Copy the request to copy it by hand."));
        }
        location.hash = to("script", next.ID);
        return;
      }
      paste = "";
      selected = undefined;
      const first = !view;
      src = input;
      view = next;
      if (first) reading();
    } catch (e) { problem = (e as Error).message; }
    finally { busy = false; }
  }

  async function file(f?: File) {
    if (!f) return;
    if (f.size > 131072) { problem = t("Choose a script no larger than 128 KB."); return; }
    try { await read(source(f.name, new Uint8Array(await f.arrayBuffer()))); }
    catch (e) { problem = (e as Error).message; }
  }

  async function choose(m: Mark) {
    selected = m;
    await tick();
    editor?.focus();
  }

  async function show(m: Mark) {
    if (!m.Value || !src) return;
    if (m.SignIn && m.Sure && !(await sure(t("This looks like a sign-in. Anyone who gets the copy will see this value."), t("Let your AI see it")))) return;
    await read(correct(src, m.Value));
  }

  function hide(value: string) {
    if (src && value && view?.Text.includes(value)) {
      void read(correct(src, value, "key"));
      extra = "";
    } else problem = t("Choose text that is visible in the AI copy.");
  }

  function connect(sys: System, i: number) {
    if (!src || !view) return;
    const set = view.Settings?.[i] || {};
    const lines: Record<string, number> = {};
    for (const [k, v] of Object.entries(set)) {
      const m = view.Marks?.find((x) => x.Value === v);
      lines[k] = m?.Lines[0] || sys.Lines[0];
    }
    holdScript(src, sys.Key);
    setSettings(sys.Key, set, true, lines);
    location.hash = to("connect", sys.Key);
  }

  async function forget() {
    if (!id || !(await sure(t("Delete the copy and any original kept with it?"), t("Delete")))) return;
    try {
      await api("DELETE", "/api/scripts/" + encodeURIComponent(id), {}, true);
      location.hash = "#tasks";
    } catch (e) { problem = (e as Error).message; }
  }

  async function copy(request: string) {
    if (await copyText(request)) toast(t("Request copied."));
    else fallback = request;
  }
</script>

<svelte:window ondragover={(e) => { if (!id) e.preventDefault(); }} ondrop={(e) => { if (!id) { e.preventDefault(); void file(e.dataTransfer?.files[0]); } }} />

<PageHeader back={{ href: "#tasks", label: t("Tasks") }} title={view?.Name || t("Start from a script")} line={view ? undefined : t("It stays on this computer.")}>
  {#snippet after()}{#if view}<span class="quiet">{where}</span>{/if}{/snippet}
  {#if view}<Button href="#script" onclick={() => { view = undefined; src = undefined; selected = undefined; keep = false; stage = 2; ai = true; }}>{t("Choose another script")}</Button>{/if}
</PageHeader>
{#if problem}<ErrorBox text={problem} />{/if}
{#if !view && !id}
  <section class="panel entry" aria-label={t("Script")}>
    <h2>{t("Drop a file or paste a script")}</h2>
    <p class="quiet">{t("PowerShell, Python, Bash or any text file up to 128 KB.")}</p>
    <input hidden type="file" bind:this={picker} onchange={(e) => { void file(e.currentTarget.files?.[0]); e.currentTarget.value = ""; }} />
    <textarea class="in" rows="12" bind:value={paste} autocomplete="off" spellcheck="false" aria-label={t("Paste your script")} placeholder={t("Paste your script")}></textarea>
    <div class="buttons">
      <Button disabled={busy} onclick={() => picker?.click()}>{t("Choose a file")}</Button>
      <Button kind="primary" disabled={busy || !paste.trim()} onclick={() => read(source("script", new TextEncoder().encode(paste)))}>{t("Check the copy")}</Button>
    </div>
  </section>
{:else if view}
  <div class="split start">
    <div class="script">
      <ScriptText {view} {choose} {hide} bind:ai scan={stage === 1} {lit} />
      {#if !id}
        <form class="buttons own" onsubmit={(e) => { e.preventDefault(); hide(extra); }}>
          <input class="in" aria-label={t("Text to hide")} placeholder={t("Text to hide")} bind:value={extra} autocomplete="off" />
          <Button type="submit" disabled={!extra || busy}>{t("Hide this")}</Button>
        </form>
      {/if}
    </div>
    <aside class="pane" aria-label={t("What becomes of the script")}>
      {#if !id}
        <h2 class="says" role="status">{say}</h2>
        {#if stage > 0 && kept.length}
          <div class="kept">
            {#each kept as [text, marks], g (text)}
              <div class="rw" style:--d={`${Math.min(g, 6) * 120}ms`}>
                <span class="tokens">{#each marks as m (m.Token)}<button class="token" title={at(m.Lines)} aria-expanded={selected === m} onclick={() => choose(m)}>{m.Token}</button>{/each}</span>
                <span class="quiet">{text}</span>
              </div>
              {#if selected && marks.includes(selected)}
                {@const m = selected}
                <div class="edit" bind:this={editor} tabindex="-1">
                  <strong>{m.Token}</strong><span class="quiet">{at(m.Lines)}</span>
                  <label>{t("Replace with")}
                    <select class="in" value={m.Kind} onchange={(e) => src && m.Value && read(correct(src, m.Value, e.currentTarget.value))}>
                      {#each kinds as k (k)}<option value={k}>[{k}]</option>{/each}
                    </select>
                  </label>
                  <div class="buttons"><Button size="small" onclick={() => show(m)}>{t("Let your AI see it")}</Button><Button kind="quiet" size="small" onclick={() => selected = undefined}>{t("Close")}</Button></div>
                </div>
              {/if}
            {/each}
          </div>
        {/if}
      {:else if view.Task}
        <h2 class="says" role="status">{look ? tn(look.steps.length, "{n} step", "{n} steps") : t("Your task is ready to review")}</h2>
        {#if look}
          <ol class="steplist">
            {#each look.steps.slice(0, shown) as step, i (i)}
              <li class={{ go: i < shown - 1 }} onpointerenter={() => (pointed = i)} onpointerleave={() => (pointed = null)}>
                <Slab state={i === shown - 1 && shown < look.steps.length ? "ask" : "done"} />
                <span class="in-step">
                  <strong>{step.title}</strong>
                  <span class="sub">{[...step.systems, ...(step.each || []), ...(step.if || []), ...(step.list || [])].join(" · ")}</span>
                  {#each step.steps || [] as sub, j (j)}<span class="sub">{sub.title}</span>{/each}
                </span>
                {#if step.lines}<span class="sub">{at(step.lines)}</span>{:else}<span></span>{/if}
              </li>
            {/each}
          </ol>
          {#if look.task.left_out?.length}
            <section class="part"><h3>{t("Left out")}</h3>
              <ul>{#each look.task.left_out as x, i (i)}<li>{x.what}{#if x.why}<span class="quiet">{" · "}{x.why}</span>{/if}{#if x.lines}<span class="sub">{" "}{at(x.lines)}</span>{/if}</li>{/each}</ul>
            </section>
          {/if}
          {#if look.questions.length}
            <section class="part"><h3>{t("Asks for")}</h3>
              <ul>{#each look.questions as q, i (i)}<li>{q.label}{#if q.lines}<span class="sub">{" "}{at(q.lines)}</span>{/if}{#if !q.required}<span class="sub">{" · "}{t("optional")}</span>{/if}{#if q.preset}<span class="sub">{" · "}{t("filled in beforehand with “{value}”", { value: q.preset })}</span>{/if}</li>{/each}</ul>
            </section>
          {/if}
        {/if}
        <div class="buttons">
          {#if view.Task.startsWith("own:")}
            <Button kind="primary" href={to("beside", view.Task)}>{t("Try it beside the old script")}</Button>
            <Button href={to("task", view.Task)}>{t("See the task")}</Button>
          {:else}
            <Button kind="primary" href={to("task", view.Task)}>{t("See the task")}</Button>
          {/if}
        </div>
      {:else}
        <h2 class="says" role="status">{tool ? t("Ask {tool} to turn your script into a task.", { tool }) : t("Ask your AI to turn your script into a task.")}</h2>
        <p>{t("Paste the request into your AI tool. If it is connected, you can just ask it to turn your script into a task. The task will appear here.")}</p>
      {/if}

      {#if id || stage === 2}
      <section class="part">
        <h3>{t("It works with")}</h3>
          <ul class="systems">
            {#each view.Systems || [] as sys, i (i)}
              <li>
                <Dot state={sys.Name || sys.State === "given" ? "ok" : "none"} />
                <strong>{sys.Is}</strong>
                <span class="quiet">{sys.State === "given" ? t("You supply this file.") : sys.Name ? t("Connected as {name}", { name: sys.Name }) : sys.State === "choose" ? t("Choose a connection") : t("Not connected yet")}</span>
                <span class="sub">{at(sys.Lines)}</span>
                {#if !id && sys.State !== "given"}
                  {#if sys.Suggest && !sys.Name}<span class="quiet">{t("Could this be {name}?", { name: sys.Suggest })}</span>{/if}
                  {#if sys.Choices?.length}
                    <select class="in" aria-label={sys.Is} value={sys.Connection} onchange={(e) => src && read({ ...src, Choose: { ...src.Choose, [i]: e.currentTarget.value } })}>
                      <option value="">{t("Choose a connection")}</option>
                      {#each sys.Choices as c (c.ID)}<option value={c.ID}>{c.Name}</option>{/each}
                    </select>
                  {/if}
                  {#if !sys.Name && manages()}<span class="connect"><Button size="small" onclick={() => connect(sys, i)}>{t("Connect")}</Button></span>{/if}
                {/if}
              </li>
            {:else}<li class="quiet">{t("No systems recognised. Tell your AI which systems to use.")}</li>{/each}
          </ul>
      </section>
      {/if}

      {#if !id}
        <p class="quiet">{t("Read the copy before you hand it over. Rules can miss secrets.")}</p>
        {#if view.Ask}<p class="quiet">{t("Values cannot be kept here. Your task will ask for them.")}</p>
        {:else}<label class="keep"><input type="checkbox" bind:checked={keep} />{t("Keep the original too, encrypted")}</label>{/if}
        <div class="buttons">
          <Button kind="primary" disabled={busy} onclick={() => src && read(src, true, !tool)}>{tool ? t("Hand it to {tool}", { tool }) : t("Hand it to your AI")}</Button>
          {#if tool}<Button disabled={busy} onclick={() => src && read(src, true)}>{t("Copy it for another AI")}</Button>{/if}
        </div>
      {:else}
        <div class="buttons">
          <Button onclick={() => view && copy(view.Request)}>{t("Copy the request")}</Button>
          <Button kind="quiet" onclick={forget}>{t("Delete the copy")}</Button>
        </div>
        {#if fallback}<textarea class="in" readonly rows="6" aria-label={t("Copy the request")} value={fallback}></textarea>{/if}
      {/if}
    </aside>
  </div>
{/if}

<Wait on={!!id && !view && !problem} what={t("Opening this script")} />

<style>
  .entry{display:flex;flex-direction:column;gap:12px;min-width:0;overflow-wrap:anywhere}
  textarea.in{width:100%;height:auto;font:13px/1.6 var(--mono);resize:vertical}
  @media (pointer:coarse){textarea.in{font-size:var(--f-in)}}
  .split{margin:calc(-1 * var(--gap,20px)) calc(-1 * var(--gut)) -40px}
  .script{min-width:0}
  .own{padding:4px var(--gut) 0}
  .own input.in{flex:1;min-width:120px;max-width:320px}
  .pane{gap:20px;padding:22px 24px;overflow-wrap:anywhere}
  .pane > :global(*){flex:none}
  .says{font-size:18px;line-height:1.35;font-weight:500;text-wrap:balance}
  .kept{display:flex;flex-direction:column}
  .rw{display:grid;grid-template-columns:128px minmax(0,1fr);gap:10px;padding:9px 0;border-top:1px solid var(--ln);animation:ic-in var(--in) var(--ease) var(--d,0ms) both}
  .tokens{display:flex;flex-direction:column;align-items:flex-start}
  .token{min-height:16px;padding:0;border:0;background:none;color:var(--acl);font:.92em var(--mono);text-align:left;cursor:pointer}
  .token:hover{text-decoration:underline}
  @media (pointer:coarse){.token{min-height:44px}}
  .edit{display:flex;flex-wrap:wrap;align-items:center;gap:8px;padding:10px 12px;border-radius:var(--r);background:var(--btn)}
  .edit label{flex:1 0 100%;display:flex;align-items:center;gap:8px}
  .edit select{max-width:180px}
  .part{display:flex;flex-direction:column;gap:6px}
  .part h3{font-weight:500}
  .systems{display:flex;flex-direction:column;gap:6px}
  .systems li{display:flex;flex-wrap:wrap;align-items:center;gap:4px 9px;min-height:var(--ctl-s)}
  .systems strong{font-weight:500}
  .systems select{width:auto;max-width:100%}
  .connect{margin-left:auto}
  .steplist li{animation:ic-in var(--in) var(--ease) both}
  .in-step{display:flex;flex-direction:column;min-width:0}
  .in-step strong{font-weight:500}
  .keep{display:flex;align-items:center;gap:8px}
  @media(min-width:901px){.split{grid-template-columns:minmax(0,1fr) min(46%,520px)}}
  @media(max-width:900px){.split{margin:0 calc(-1 * var(--gut))}.pane{margin:0;padding:16px var(--gut)}.script{padding-bottom:0}}
</style>
