<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick } from "svelte";
  import { api, get, post } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { markdown } from "../lib/markdown";
  import { Values, clock, dayLabel, only, rich, sawLine, toolName, type Call, type ChatMessage, type Lookup, type Piece, type RevealedText, type SessionChat, type SessionDetail } from "../lib/sessions";
  import { app, toast } from "../lib/store.svelte";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import CallLine from "../parts/CallLine.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import Markdown from "../parts/Markdown.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SessionFields from "../parts/SessionFields.svelte";
  import Usage from "../parts/Usage.svelte";
  import { sessionWords } from "./usage";

  const [id = "", at = ""] = (app.route.arg || "").split("/");
  const mark = Number(at) || 0;
  const path = `/api/sessions/${encodeURIComponent(id)}`;
  const DISMISS = "incentru.chats.dismissed.";
  const PH_KEY = "incentru.timeline.placeholders";

  app.title = t("AI session");

  let d = $state.raw<SessionDetail>();
  let chat = $state.raw<SessionChat>();
  let error = $state("");
  let busy = $state(false);
  let placeholders = $state(read(PH_KEY) !== "off");
  let hidden = $state(read(DISMISS) === "1");
  let pasted = $state.raw<Pasted[]>([]);
  let paste = $state("");
  let filling = $state(false);
  let end = $state<HTMLElement>();
  let first = true;

  interface Pasted {
    text?: string;
    filled?: number;
    unknown?: string[];
    error?: string;
  }
  type Item =
    | { k: "you"; time: string; blocks: ReturnType<typeof markdown>; look: Lookup }
    | { k: "ai"; time: string; blocks: ReturnType<typeof markdown>; look: Lookup }
    | { k: "note"; time: string; text: string }
    | { k: "call"; time: string; call: Call }
    | { k: "shown"; time: string; call: Call; title: Piece[]; blocks: ReturnType<typeof markdown> };

  function read(key: string): string | null {
    try {
      return localStorage.getItem(key);
    } catch {
      return null;
    }
  }
  function keep(key: string, value: string) {
    try {
      localStorage.setItem(key, value);
    } catch {
      /* not kept */
    }
  }

  async function load() {
    try {
      d = await get<SessionDetail>(path);
      error = "";
    } catch (e) {
      error = (e as Error).message;
      return;
    }
    try {
      chat = await get<SessionChat>(path + "/chat");
    } catch {
      chat = undefined; // the calls are enough
    }
    if (first) {
      first = false;
      await tick();
      const target = mark ? document.getElementById("call-" + mark) : null;
      (target || end)?.scrollIntoView({ block: target ? "center" : "end" });
    }
  }
  onMount(load);

  const s = $derived(new Values(d?.lines || []));
  const matched = $derived(chat?.status === "matched");
  const who = $derived(chat?.source?.name || toolName(d?.ai_tool));

  /** The entries in order, each with its day. */
  const items = $derived.by((): Item[] => {
    if (!d) return [];
    const lines = d.lines;
    const shown = (l: Call): Item => ({ k: "shown", time: l.time, call: l, title: l.title ? rich(s, l.title) : [], blocks: markdown(l.output_ai) });
    const line = (l: Call): Item => (l.kind === "shown" ? shown(l) : { k: "call", time: l.time, call: l });
    if (!matched || !chat) return lines.map(line);
    const byN = new Map(lines.map((l) => [l.n, l]));
    const out: Item[] = [];
    let tools: string[] | null = null;
    let toolNote: { k: "note"; time: string; text: string } | null = null;
    for (const m of (chat.messages || []) as ChatMessage[]) {
      if (m.kind === "tool") {
        if (!tools || !toolNote) {
          tools = [];
          toolNote = { k: "note", time: m.time, text: "" };
          out.push(toolNote);
        }
        if (m.name && !tools.includes(m.name)) tools.push(m.name);
        toolNote.text = t("{tool} used {names}", { tool: who, names: tools.join(", ") });
        continue;
      }
      tools = null;
      toolNote = null;
      if (m.kind === "user" || m.kind === "assistant") {
        const msg = { time: m.time, blocks: markdown(m.text), look: only(s, m.values) };
        out.push(m.kind === "user" ? { k: "you", ...msg } : { k: "ai", ...msg });
      } else if (m.kind === "call" && !m.n) {
        out.push({
          k: "note",
          time: m.time,
          text: m.failed ? t("{tool} used incentru's {name}: it did not run.", { tool: who, name: m.name || "" }) : t("{tool} used incentru's {name}, outside this session.", { tool: who, name: m.name || "" }),
        });
      } else if (m.kind === "call" && m.n && byN.has(m.n)) {
        if (m.outside) out.push({ k: "note", time: m.time, text: t("Not in this chat: a call of the same session, such as one a helper session made.") });
        out.push(line(byN.get(m.n)!));
      }
    }
    return out;
  });

  const days = $derived.by(() => {
    let day = "";
    return items.map((it) => {
      const label = dayLabel(it.time);
      const show = !!label && label !== day;
      if (label) day = label;
      return show ? label : "";
    });
  });

  const notes = $derived.by(() => {
    if (!d) return [];
    if (matched && chat) return [{ text: t("Your chat with {tool}, read from {files} on this computer. Read here only; never changed or sent anywhere.", { tool: who, files: chat.files.join(", ") }) }];
    const out = [{ text: t("This shows what {tool} showed you and did through incentru. Your own messages are not part of it.", { tool: who }) }];
    if (chat && chat.status === "none" || chat?.status === "ambiguous") {
      out.push({ text: t("No chat from {tool} matches this session for certain, so your messages are left out.", { tool: chat.source.name }) });
    }
    return out;
  });
  const asking = $derived(chat?.status === "off" && !hidden);

  async function showMine() {
    if (!chat) return;
    busy = true;
    try {
      await api("PUT", "/api/reveal/chats", { source: chat.source.key, on: true });
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }
  function notNow() {
    if (chat) keep(DISMISS + chat.source.key, "1");
    hidden = true;
  }

  async function remove() {
    if (!confirm(t("Delete this AI session from this computer?"))) return;
    busy = true;
    try {
      await api("DELETE", path);
      toast(t("The session is deleted."));
      location.hash = "#sessions";
    } catch (e) {
      toast((e as Error).message, true);
      busy = false;
    }
  }

  async function fill() {
    if (!paste.trim()) return;
    filling = true;
    try {
      const r = await post<RevealedText>(path + "/text", { text: paste });
      pasted = [...pasted, { text: r.text, filled: r.filled, unknown: r.unknown || [] }];
      paste = "";
    } catch (e) {
      pasted = [...pasted, { error: (e as Error).message }];
    } finally {
      filling = false;
    }
  }
  const keys = (e: KeyboardEvent) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      fill();
    }
  };
  const toggle = (on: boolean) => {
    placeholders = on;
    keep(PH_KEY, on ? "on" : "off");
  };
  const moment = (iso: string) => clock(iso);
</script>

<a class="back" href="#sessions"><Icon name="back" size={18} />{t("All activity")}</a>

{#if d}
  <PageHeader
    title={who}
    line={[t("Started {when} · {calls} · {values}", { when: when(d.started), calls: tn(d.calls, "{n} call", "{n} calls"), values: tn(d.values, "{n} real detail", "{n} real details") }), ...(d.connections || []).length ? [(d.connections || []).join(", ")] : []].join(" · ")}
  />
  <div class="tools">
    <label class="toggle"><input type="checkbox" checked={placeholders} onchange={(e) => toggle(e.currentTarget.checked)} />{t("Show what the AI saw")}</label>
    <Button kind="quiet" disabled={busy} onclick={load}>{t("Refresh")}</Button>
    <Button kind="quiet" disabled={busy} onclick={remove}>{t("Delete")}</Button>
  </div>
  {#if error}<ErrorBox text={error} />{/if}

  <SessionFields {id} />
  {#if d.text}<Usage words={sessionWords(d.text)} />{/if}

  <div class={["stream", !placeholders && "no-ph"]}>
    {#each notes as n (n.text)}<p class="note">{n.text}</p>{/each}
    {#if asking && chat}
      <div class="banner">
        <div class="words">
          <strong>{t("See your own messages here too")}</strong>
          <span>{t("incentru can read the chats {tool} keeps on this computer ({where}). They are only read, here: never changed, never sent anywhere.", { tool: chat.source.name, where: chat.source.where || "" })}</span>
        </div>
        <div class="buttons">
          <Button kind="quiet" onclick={notNow}>{t("Not now")}</Button>
          <Button kind="primary" disabled={busy} onclick={showMine}>{t("Show my messages")}</Button>
        </div>
      </div>
    {/if}

    {#each items as it, i (i)}
      {#if days[i]}<p class="day"><span>{days[i]}</span></p>{/if}
      {#if it.k === "note"}
        <p class="note">{it.text}</p>
      {:else if it.k === "you"}
        <div class="msg you">
          <span class="when">{moment(it.time)}</span>
          <div class="bubble"><Markdown blocks={it.blocks} look={it.look} /></div>
        </div>
      {:else if it.k === "ai"}
        <div class="msg">
          <span class="who"><strong>{who}</strong> <span class="when">{moment(it.time)}</span></span>
          <div class="body"><Markdown blocks={it.blocks} look={it.look} /></div>
        </div>
      {:else if it.k === "shown"}
        <div class={["msg", it.call.n === mark && "marked"]} id={"call-" + it.call.n}>
          <span class="who"><strong>{who}</strong> <span class="when">{moment(it.time)}</span></span>
          <div class="body">
            {#if it.title.length}
              <p class="mtitle">{#each it.title as p, pi (pi)}{#if typeof p === "string"}{p}{:else if p.k === "real"}<span class="rv" title={p.title}>{p.text}</span><span class="ph">{p.ph}</span>{:else if "text" in p}{p.text}{/if}{/each}</p>
            {/if}
            <Markdown blocks={it.blocks} look={s} />
            {#if sawLine(it.call)}<p class="note">{sawLine(it.call)}</p>{/if}
          </div>
        </div>
      {:else}
        <CallLine {s} line={it.call} marked={it.call.n === mark} onchanged={load} />
      {/if}
    {/each}
    {#if !d.lines.length && !matched}<p class="note">{t("Nothing in this session yet.")}</p>{/if}

    {#each pasted as p, i (i)}
      {#if p.error}
        <ErrorBox text={p.error} />
      {:else if p.text !== undefined}
        <div class="msg paste" role="status">
          <span class="who"><strong>{t("Pasted text")}</strong> <span class="when">{tn(p.filled || 0, "{n} detail filled in", "{n} details filled in")}</span></span>
          <div class="bubble"><Markdown blocks={markdown(p.text)} /></div>
          {#if p.unknown?.length}<p class="note">{t("Not from this session, left as they are: {list}", { list: p.unknown.join(", ") })}</p>{/if}
        </div>
      {/if}
    {/each}
  </div>

  <div class="compose" bind:this={end}>
    <textarea class="in" rows="3" spellcheck="false" bind:value={paste} onkeydown={keys} aria-label={t("Text from the AI tool")} placeholder={t("Paste text from {tool} to see it with your real details filled in", { tool: who })}></textarea>
    <div class="buttons">
      <Button kind="primary" disabled={filling || !paste.trim()} onclick={fill}>{t("Fill in")}</Button>
      <span class="quiet">{t("The AI tool writes with placeholders. Ctrl+Enter fills them in, here only.")}</span>
    </div>
  </div>
{:else if error}
  <PageHeader title={t("This session is not here")} />
  <ErrorBox text={error} />
{:else}
  <p class="quiet" role="status">{t("Opening…")}</p>
{/if}

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  .tools{display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px}
  .toggle{display:inline-flex;align-items:center;gap:10px;margin-right:auto;font-size:15px}
  .tools :global(.button){min-height:44px;padding:4px 16px;font-size:15px}
  .stream{display:flex;flex-direction:column;gap:14px;min-width:0}
  .note{color:var(--text-2);font-size:14px;text-align:center;overflow-wrap:anywhere}
  .day{display:flex;justify-content:center;color:var(--text-2);font-size:13px}
  .day span{padding:2px 12px;border:1px solid var(--border);border-radius:999px}
  .msg{display:flex;flex-direction:column;gap:6px;min-width:0;max-width:760px}
  .msg.marked{padding:8px 12px;margin:-8px -12px;border-radius:12px;background:var(--surface-2)}
  .msg.you{align-self:flex-end;align-items:flex-end}
  .who{display:flex;gap:10px;align-items:baseline;font-size:15px}
  .when{color:var(--text-2);font-size:13px}
  .bubble{padding:10px 14px;border:1px solid var(--border);border-radius:14px;background:var(--surface-2)}
  .paste{align-self:flex-end}
  .mtitle{font-weight:600}
  .rv{font-weight:500}
  .ph{margin-left:6px;color:var(--text-2);font-family:var(--mono);font-size:.82em}
  .no-ph :global(.ph){display:none}
  .banner{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px;padding:14px 18px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2)}
  .words{display:flex;flex-direction:column;gap:2px;flex:1 1 280px;font-size:15px}
  .words span{color:var(--text-2)}
  .buttons{display:flex;flex-wrap:wrap;align-items:center;gap:10px}
  .banner :global(.button){min-height:44px;padding:4px 16px;font-size:15px}
  .compose{display:flex;flex-direction:column;gap:10px}
  .compose textarea{min-height:80px}
  .quiet{color:var(--text-2);font-size:14px}
</style>
