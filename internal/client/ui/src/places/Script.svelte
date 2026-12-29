<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import { api, getHere } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { setSettings, holdScript, takeScript } from "../lib/draft";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { at, correct, source, type Mark, type ScriptView, type Source, type System } from "../lib/script";
  import { app, toast } from "../lib/store.svelte";
  import { sure } from "../lib/sure.svelte";
  import { manages } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import ScriptText from "../parts/ScriptText.svelte";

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

  onMount(() => {
    let timer: ReturnType<typeof setTimeout>;
    async function check() {
      if (!id || closed) return;
      try {
        const next = await getHere<ScriptView>("/api/scripts/" + encodeURIComponent(id));
        if (closed) return;
        view = next;
        if (!next.Task) timer = setTimeout(check, 3500);
      } catch (e) { problem = (e as Error).message; }
    }
    const waiting = takeScript();
    if (id) void check();
    else if (waiting) void read(waiting);
    return () => { closed = true; clearTimeout(timer); };
  });

  async function read(input: Source, hand = false) {
    if (busy) return;
    busy = true;
    problem = "";
    try {
      const next = await api<ScriptView>("POST", hand ? "/api/scripts" : "/api/scripts/read", { ...input, Reviewed: hand ? view?.Text : undefined, KeepOriginal: hand && keep }, true);
      if (closed) return;
      if (hand) {
        if (await copyText(next.Request)) toast(t("Request copied."));
        else toast(t("Use Copy the request to copy it by hand."));
        location.hash = to("script", next.ID);
        return;
      }
      paste = "";
      selected = undefined;
      src = input;
      view = next;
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

<PageHeader back={{ href: "#tasks", label: t("Tasks") }} title={t("Start from a script")} line={t("It stays on this computer.")}>
  {#if view}<Button href="#script" onclick={() => { view = undefined; src = undefined; selected = undefined; keep = false; }}>{t("Choose another script")}</Button>{/if}
</PageHeader>
{#if problem}<ErrorBox text={problem} />{/if}
{#if !view && !id}
  <section class="panel entry" aria-label={t("Script")} ondragover={(e) => e.preventDefault()} ondrop={(e) => { e.preventDefault(); void file(e.dataTransfer?.files[0]); }}>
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
  {#if id}
    <section class="panel entry" aria-live="polite">
      {#if view.Task}
        <h2>{t("Your task is ready to review")}</h2>
        <div><Button kind="primary" href={to("task", view.Task)}>{t("See the task")}</Button></div>
      {:else}
        <p>{t("Paste the request into your AI tool. If it is connected, you can just ask it to turn your script into a task. The task will appear here.")}</p>
      {/if}
      <div class="buttons">
        <Button onclick={() => view && copy(view.Request)}>{t("Copy the request")}</Button>
        <Button kind="quiet" onclick={forget}>{t("Delete the copy")}</Button>
      </div>
      {#if fallback}<textarea class="in" readonly rows="6" aria-label={t("Copy the request")} value={fallback}></textarea>{/if}
    </section>
  {/if}
  <div class="review">
    <section class="panel entry">
      <h2>{view.Name} · {view.Language}</h2>
      <ScriptText {view} {choose} {hide} />
      {#if !id}
        <form class="buttons" onsubmit={(e) => { e.preventDefault(); hide(extra); }}>
          <input class="in" aria-label={t("Text to hide")} placeholder={t("Text to hide")} bind:value={extra} autocomplete="off" />
          <Button type="submit" disabled={!extra || busy}>{t("Hide this")}</Button>
        </form>
      {/if}
    </section>
    <aside class="entry">
      {#if selected && !id}
        {@const m = selected}
        <div class="panel entry" bind:this={editor} tabindex="-1">
          <strong>{m.Token}</strong>
          <label>{t("Replace with")}
            <select class="in" value={m.Kind} onchange={(e) => src && m.Value && read(correct(src, m.Value, e.currentTarget.value))}>
              {#each kinds as k (k)}<option value={k}>[{k}]</option>{/each}
            </select>
          </label>
          <div class="buttons"><Button onclick={() => show(m)}>{t("Let your AI see it")}</Button><Button kind="quiet" onclick={() => selected = undefined}>{t("Close")}</Button></div>
        </div>
      {/if}
      <section class="panel entry">
        <h2>{t("It works with")}</h2>
        {#each view.Systems || [] as sys, i (i)}
          <div>
            <strong>{sys.Is}</strong>
            <span class="quiet"> · {at(sys.Lines)}</span>
            <p>{sys.State === "given" ? t("You supply this file.") : sys.Name ? t("Connected as {name}", { name: sys.Name }) : sys.State === "choose" ? t("Choose a connection") : t("Not connected yet")}</p>
            {#if !id && sys.State !== "given"}
              {#if sys.Suggest && !sys.Name}<p>{t("Could this be {name}?", { name: sys.Suggest })}</p>{/if}
              {#if sys.Choices?.length}
                <select class="in" aria-label={sys.Is} value={sys.Connection} onchange={(e) => src && read({ ...src, Choose: { ...src.Choose, [i]: e.currentTarget.value } })}>
                  <option value="">{t("Choose a connection")}</option>
                  {#each sys.Choices as c (c.ID)}<option value={c.ID}>{c.Name}</option>{/each}
                </select>
              {/if}
              {#if !sys.Name && manages()}<Button size="small" onclick={() => connect(sys, i)}>{t("Connect")}</Button>{/if}
            {/if}
          </div>
        {:else}<p class="quiet">{t("No systems recognised. Tell your AI which systems to use.")}</p>{/each}
      </section>
      {#if !id}
        <section class="panel entry">
          <h2>{t("What was hidden")}</h2>
          <div class="marks">
            {#each view.Marks || [] as m (m.Token)}
              {@const system = view.Systems?.find((s, i) => s.Name && Object.values(view?.Settings?.[i] || {}).includes(m.Value || ""))}
              <div>
                <Button size="small" onclick={() => choose(m)}>{m.Token}</Button>
                <span class="quiet">{at(m.Lines)}</span>
                {#if !m.Sure}<p>{t("Hidden to be safe")}</p>{/if}
                {#if system && !m.SignIn}<p>{t("{name} already has it.", { name: system.Name })}</p>
                {:else if m.Sure || !m.SignIn}<p>{m.SignIn ? m.Kind === "login" ? t("The connection signs in.") : t("Change this password or key. Anyone who could open the file could read it.") : t("Becomes a setting of the task.")}</p>{/if}
              </div>
            {:else}<p>{t("No values found to hide.")}</p>{/each}
          </div>
        </section>
        <section class="panel entry">
          <p>{t("Read the copy before you hand it over. Rules can miss secrets.")}</p>
          {#if view.Ask}<p>{t("Values cannot be kept here. Your task will ask for them.")}</p>
          {:else}<label class="keep"><input type="checkbox" bind:checked={keep} />{t("Keep the original too, encrypted")}</label>{/if}
          <Button kind="primary" disabled={busy} onclick={() => src && read(src, true)}>{t("Hand it to your AI")}</Button>
        </section>
      {/if}
    </aside>
  </div>
{/if}

<style>
  .entry{display:flex;flex-direction:column;gap:12px;min-width:0;overflow-wrap:anywhere}
  .review{display:grid;grid-template-columns:minmax(0,1.8fr) minmax(270px,1fr);align-items:start;gap:16px;margin-top:16px}
  .marks{display:grid;gap:12px;max-height:35vh;overflow:auto}
  textarea.in{width:100%;height:auto;font:13px/1.6 var(--mono);resize:vertical}
  @media (pointer:coarse){textarea.in{font-size:var(--f-in)}}
  form input.in{flex:1;min-width:120px}
  .keep{display:flex;align-items:center;gap:8px}
  .entry select{max-width:100%}
  @media(max-width:900px){.review{grid-template-columns:minmax(0,1fr)}}
</style>
