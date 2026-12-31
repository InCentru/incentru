<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { isTheirs } from "../lib/target.svelte";
  import { sure } from "../lib/sure.svelte";
  import { onMount, tick } from "svelte";
  import { api, get, post } from "../lib/api";
  import { saw } from "../lib/saw.svelte";
  import { t, tn } from "../lib/i18n";
  import { markdown } from "../lib/markdown";
  import { Values, clearedWords, clock, dayLabel, only, rich, sawLine, toolName, type Call, type ChatMessage, type Cleared, type Lookup, type Piece, type RevealedText, type SessionChat, type SessionDetail } from "../lib/sessions";
  import { app, toast } from "../lib/store.svelte";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import CallLine from "../parts/CallLine.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Markdown from "../parts/Markdown.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Seg from "../parts/Seg.svelte";
  import SessionFields from "../parts/SessionFields.svelte";
  import SessionOrg from "../parts/SessionOrg.svelte";
  import SessionSteps from "../parts/SessionSteps.svelte";
  import Value from "../parts/Value.svelte";
  import Usage from "../parts/Usage.svelte";
  import { hour } from "./entries";
  import { stepRows } from "./sessionSteps";
  import { sessionWords } from "./usage";
  import Wait from "../parts/Wait.svelte";

  const [id = "", at = ""] = (app.route.arg || "").split("/");
  let mark = $state(Number(at) || 0);
  let view = $state<"steps" | "detail">(Number(at) ? "detail" : "steps");
  const path = `/api/sessions/${encodeURIComponent(id)}`;
  const DISMISS = "incentru.chats.dismissed.";
  const PH_KEY = "incentru.timeline.placeholders";

  app.title = t("AI session");

  let d = $state.raw<SessionDetail>();
  let chat = $state.raw<SessionChat>();
  let error = $state("");
  let busy = $state(false);
  saw.ai = read(PH_KEY) === "on";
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
    if (!d.recorded) view = "detail";
    else if (!d.values) view = "steps";
    chat = undefined;
    if (d.values && isTheirs()) {
      try {
        chat = await get<SessionChat>(path + "/chat");
      } catch {
        /* the calls are enough */
      }
    }
    if (first) {
      first = false;
      if (view === "detail") await goto();
    }
  }
  async function goto() {
    await tick();
    const target = mark ? document.getElementById("call-" + mark) : null;
    (target || end)?.scrollIntoView({ block: target ? "center" : "end" });
  }
  function openCall(n: number) {
    mark = n;
    view = "detail";
    goto();
  }
  onMount(load);

  const s = $derived(new Values(d?.lines || []));
  const matched = $derived(chat?.status === "matched");
  const who = $derived(chat?.source?.name || toolName(d?.ai_tool));

  const purpose = $derived((d?.purposes || []).at(-1)?.text || "");
  const steps = $derived(stepRows(d?.steps || [], d?.purposes || []));
  const line = $derived.by(() => {
    if (!d) return "";
    const systems = (d.connections || []).join(", ");
    if (!d.recorded) return [t("Started {when} · {calls} · {values}", { when: when(d.started), calls: tn(d.calls, "{n} call", "{n} calls"), values: tn(d.shown, "{n} real detail", "{n} real details") }), systems].filter(Boolean).join(" · ");
    return [
      purpose ? who : "",
      t("began {time}", { time: hour(d.started) }),
      d.ended ? t("ended {time}", { time: hour(d.ended) }) : t("last step {time}", { time: hour(d.last) }),
      systems,
    ].filter(Boolean).join(" · ");
  });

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
    if (!(await sure(t("Delete this AI session from this computer?"), t("Delete")))) return;
    busy = true;
    try {
      const done = await api<Cleared>("DELETE", path);
      toast(clearedWords(done, t("The session is deleted.")));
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
    saw.ai = on;
    keep(PH_KEY, on ? "on" : "off");
  };
  const moment = (iso: string) => clock(iso);
</script>


{#if d}
  {#snippet words()}<span class="quiet">{t("in the AI's words")}</span>{/snippet}
  <PageHeader title={purpose || who} after={purpose ? words : undefined} {line} />
  <div class="tools">
    {#if d.recorded && d.values}
      <Seg label={t("Show")} value={view} options={[{ value: "steps", label: t("Steps") }, { value: "detail", label: t("In detail") }]} onpick={(v) => (view = v as typeof view)} />
    {/if}
    {#if d.values}
      <label class="toggle"><input type="checkbox" checked={saw.ai} onchange={(e) => toggle(e.currentTarget.checked)} />{t("Show what the AI saw")}</label>
    {:else}<span class="toggle"></span>{/if}
    <Button kind="quiet" disabled={busy} onclick={load}>{t("Refresh")}</Button>
    <Button kind="quiet" disabled={busy} onclick={remove}>{t("Delete")}</Button>
  </div>
  {#if error}<ErrorBox text={error} />{/if}

  {#if view === "steps"}
    <p class="note">
      {t("What you and {tool} wrote to each other is not in this record, and incentru never sends it anywhere.", { tool: who })}
      {#if !d.values}{t("The real details of this session are not kept, so its steps show stand-ins.")}{/if}
    </p>
    <SessionSteps rows={steps} more={d.more} ai={saw.ai || !d.values} oncall={d.values ? openCall : undefined} />
    {#if d.org}<SessionOrg o={d.org} />{/if}
  {:else}
  <SessionFields {id} />
  {#if d.text}<Usage words={sessionWords(d.text)} />{/if}

  <div class="stream">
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
          <div class="bubble"><Markdown blocks={it.blocks} look={it.look} ai={saw.ai} /></div>
        </div>
      {:else if it.k === "ai"}
        <div class="msg">
          <span class="who"><strong>{who}</strong> <span class="when">{moment(it.time)}</span></span>
          <div class="body"><Markdown blocks={it.blocks} look={it.look} ai={saw.ai} /></div>
        </div>
      {:else if it.k === "shown"}
        <div class={["msg", it.call.n === mark && "marked"]} id={"call-" + it.call.n}>
          <span class="who"><strong>{who}</strong> <span class="when">{moment(it.time)}</span></span>
          <div class="body">
            {#if it.title.length}
              <p class="mtitle">{#each it.title as p, pi (pi)}{#if typeof p === "string"}{p}{:else if p.k === "real"}<Value real={p.text} standin={p.ph} ai={saw.ai} title={p.title} tight="always" />{:else if "text" in p}{p.text}{/if}{/each}</p>
            {/if}
            <Markdown blocks={it.blocks} look={s} ai={saw.ai} />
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
  {/if}
{:else if error}
  <PageHeader title={t("This session is not here")} />
  <ErrorBox text={error} />
{:else}
  <Wait what={t("Opening this session")} />
{/if}

<style>
  .tools{display:flex;flex-wrap:wrap;align-items:center;gap:6px 12px}
  .toggle{display:inline-flex;align-items:center;gap:8px;min-height:var(--ctl);margin-right:auto;cursor:pointer}
  .stream{display:flex;flex-direction:column;gap:12px;min-width:0;max-width:860px}
  .note{color:var(--t2);font-size:var(--f-2);overflow-wrap:anywhere}
  .day{color:var(--t3);font-size:var(--f-2)}
  .msg{display:flex;flex-direction:column;gap:4px;min-width:0;max-width:720px}
  .msg.marked{margin:-6px -8px;padding:6px 8px;border-radius:var(--r);background:var(--sel)}
  .msg.you,.paste{align-self:flex-end;align-items:flex-end}
  .who{display:flex;gap:8px;align-items:baseline}
  .when{color:var(--t3);font-size:var(--f-2)}
  .bubble{padding:8px 11px;border-radius:var(--r);background:var(--btn)}
  .mtitle{font-weight:600}
  .banner{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 16px;padding:10px 12px;border-radius:var(--r);background:var(--btn)}
  .words{display:flex;flex-direction:column;gap:2px;flex:1 1 280px}
  .words span{color:var(--t2)}
  .compose{display:flex;flex-direction:column;gap:8px;max-width:860px;padding-top:12px;border-top:1px solid var(--ln)}
</style>
