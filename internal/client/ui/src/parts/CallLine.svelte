<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { decide } from "../lib/approvals";
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { MAX_ROWS, callState, callView, clock, pretty, sawLine, summaryView, valuePieces, type Block, type Call, type Piece, type Values } from "../lib/sessions";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";

  /**
   * One call of an AI session: a line saying what it did, opening to the records, the change or the
   * error. Changes, and calls that need a look, start open. A change waiting for approval can be
   * approved or declined here; onchanged runs after it was.
   */
  let { s, line, marked = false, onchanged }: { s: Values; line: Call; marked?: boolean; onchanged?: () => void } = $props();

  const view = $derived(callView(s, line));
  const st = $derived(callState(line));
  const saw = $derived(sawLine(line));
  const pairs = $derived((line.summaries || []).map((p) => ({ original: p.original, ...summaryView(s, p) })));
  // svelte-ignore state_referenced_locally
  let open = $state(marked || callState(line).pending || callState(line).bad || line.change);
  let busy = $state(false);
  let all = $state(false);
  let detailsOpen = $state(false);
  let copied = $state("");

  async function choose(choice: "approve" | "reject") {
    if (!line.approval_id) return;
    busy = true;
    try {
      await decide([line.approval_id], choice, "");
      onchanged?.();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }

  const raw = $derived(
    detailsOpen
      ? [
          { label: t("Request, as the AI tool sent it"), text: line.input_ai ? pretty(line.input_ai) : "" },
          { label: t("Answer, as the AI tool got it"), text: line.output_ai ? pretty(line.output_ai) : "" },
          { label: t("Request, with the actual values"), text: line.input || "" },
          { label: t("Answer, with the actual values"), text: line.output || "" },
          { label: t("The system’s own message (not sent to the AI tool)"), text: line.detail || "" },
        ].filter((x) => x.text)
      : [],
  );
  async function copy(text: string) {
    if (await copyText(text)) {
      copied = text;
      setTimeout(() => (copied = ""), 1500);
    }
  }
  const stamp = (v: unknown) => (v ? clock(String(v)) : "");
</script>

{#snippet pieces(list: Piece[])}
  {#each list as p, i (i)}{#if typeof p === "string"}{p}{:else if p.k === "real"}<span class="rv" title={p.title}>{p.text}</span><span class="ph">{p.ph}</span>{:else if p.k === "held"}<span class="held" title={p.title}>{@render pieces(p.kids)}</span>{:else if p.k === "date"}<span title={p.title}>{p.text}</span>{:else}<span class={p.k}>{p.text}</span>{/if}{/each}
{/snippet}

{#snippet value(v: unknown)}{@render pieces(valuePieces(s, v))}{/snippet}

{#snippet blk(b: Block)}
  {#if b.k === "text"}
    <p class={["text", b.tone]}>{@render pieces(b.pieces)}</p>
  {:else if b.k === "stack"}
    <div class="stack">{#each b.kids as k, i (i)}{@render blk(k)}{/each}</div>
  {:else if b.k === "list"}
    <ul class="ul">{#each b.items as k, i (i)}<li>{@render blk(k)}</li>{/each}</ul>
  {:else if b.k === "kv"}
    <dl class="kv">
      {#each b.rows as r, i (i)}<div class={["row", r.nested && "nest"]}><dt>{r.label}</dt><dd>{@render blk(r.value)}</dd></div>{/each}
    </dl>
  {:else if b.k === "table"}
    <div class="stack">
      <div class="wrap">
        <table>
          <thead><tr>{#each b.cols as c, i (i)}<th scope="col">{c}</th>{/each}</tr></thead>
          <tbody>
            {#each all ? b.rows : b.rows.slice(0, MAX_ROWS) as r, ri (ri)}<tr>{#each r as c, ci (ci)}<td>{@render pieces(c)}</td>{/each}</tr>{/each}
          </tbody>
        </table>
      </div>
      {#if b.more > 0 || (!all && b.rows.length > MAX_ROWS)}
        <div class="row-end">
          {#if b.more > 0}<span class="faint small">{b.more === 1 ? t("+ {n} more field, under Details", { n: b.more }) : t("+ {n} more fields, under Details", { n: b.more })}</span>{/if}
          {#if !all && b.rows.length > MAX_ROWS}<Button size="medium" onclick={() => (all = true)}>{t("Show all {n}", { n: b.rows.length })}</Button>{/if}
        </div>
      {/if}
    </div>
  {:else if b.k === "change"}
    <div class="wrap">
      <table class="chg">
        <thead><tr><th scope="col">{t("Field")}</th>{#if b.hasBefore}<th scope="col">{t("Before")}</th>{/if}<th scope="col">{t("After")}</th></tr></thead>
        <tbody>
          {#each b.rows as r, i (i)}
            <tr>
              <th scope="row">{r.field}</th>
              {#if b.hasBefore}
                <td>
                  {#if r.before}{@render value(r.before.value)}{#if stamp(r.before.time)}<span class="faint small asof">{t("as read at {time}", { time: stamp(r.before.time) })}</span>{/if}{:else}<span class="faint">—</span>{/if}
                </td>
              {/if}
              <td>{#if r.op && r.op !== t("set to")}<span class="mute">{r.op} </span>{/if}{@render value(r.after)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {:else}
    <div class="stack">
      <p class={["status", b.tone]} role="status">{b.text}</p>
      {#if b.problems.length}<ul class="ul">{#each b.problems as p, i (i)}<li>{p}</li>{/each}</ul>{/if}
    </div>
  {/if}
{/snippet}

<details class={["call", marked && "marked", st.pending && "attn"]} id={"call-" + line.n} bind:open>
  <summary>
    <Dot state={st.dot} />
    <span class="head">{view.head}</span>
    <span class="meta">{st.kind}{#if line.connection} · {line.connection}{/if} · {clock(line.time)}</span>
  </summary>
  <div class="body">
    {#each view.body as b, i (i)}{@render blk(b)}{/each}
    {#if st.pending && line.approval_id}
      <div class="decide">
        <p>{t("Your AI tool makes this change once you approve it, the next time it asks.")}</p>
        <div class="buttons">
          <Button kind="primary" disabled={busy} onclick={() => choose("approve")}>{t("Approve")}</Button>
          <Button disabled={busy} onclick={() => choose("reject")}>{t("Decline")}</Button>
          <Button kind="quiet" href={"#approvals/" + encodeURIComponent(line.approval_id)}>{t("Before and after")}</Button>
        </div>
      </div>
    {/if}
    {#each pairs as p, i (i)}
      <div class="cols">
        <div class="stack"><span class="gl">{t("Original text")}</span><p class="text">{p.original}</p></div>
        <div class="stack">
          <span class="gl">{t("Summary the AI got")}</span>
          {#if p.intent}<p class="text">{@render pieces(p.intent)}</p>{/if}
          {#if p.facts.length}<ul class="ul">{#each p.facts as f, fi (fi)}<li>{@render pieces(f)}</li>{/each}</ul>{/if}
          {#if p.concerns}<p class="faint small">{p.concerns}</p>{/if}
        </div>
      </div>
    {/each}
    {#if saw}<p class="faint small">{saw}</p>{/if}
    <details class="raw" bind:open={detailsOpen}>
      <summary>{t("Details")}</summary>
      {#each raw as r (r.label)}
        <div class="stack">
          <div class="row-end"><span class="gl">{r.label}</span><button type="button" class="copy" onclick={() => copy(r.text)}>{copied === r.text ? t("Copied") : t("Copy")}</button></div>
          <pre>{r.text}</pre>
        </div>
      {/each}
    </details>
  </div>
</details>

<style>
  .call{border:1px solid var(--border);border-radius:12px;background:var(--surface);min-width:0}
  .call.marked{border-color:var(--text-2)}
  .call.attn{border-color:var(--warn)}
  summary{display:flex;align-items:center;gap:10px;min-height:48px;padding:8px 14px;cursor:pointer;list-style:none}
  summary::-webkit-details-marker{display:none}
  .head{flex:1;min-width:0;font-weight:500;overflow-wrap:anywhere}
  .meta{flex:none;color:var(--text-2);font-size:13px}
  .body{display:flex;flex-direction:column;gap:12px;padding:4px 14px 14px;min-width:0}
  .stack{display:flex;flex-direction:column;gap:6px;min-width:0}
  .text{overflow-wrap:anywhere;white-space:pre-line}
  .text.faint,.faint{color:var(--text-2)}
  .small,.text.small{font-size:14px}
  .text.mute,.mute{color:var(--text-2)}
  .text.strong,.strong{font-weight:600}
  .ul{display:flex;flex-direction:column;gap:4px;padding-left:18px;list-style:disc;font-size:15px}
  .kv{display:flex;flex-direction:column;gap:6px;margin:0}
  .kv .row{display:grid;grid-template-columns:minmax(80px,200px) 1fr;gap:4px 16px}
  .kv .row.nest{grid-template-columns:1fr}
  dt{color:var(--text-2);font-size:14px}
  dd{margin:0;min-width:0}
  .wrap{overflow-x:auto}
  table{border-collapse:collapse;font-size:15px}
  th,td{padding:6px 12px;border-bottom:1px solid var(--border);text-align:left;vertical-align:top;overflow-wrap:anywhere}
  thead th{color:var(--text-2);font-size:13px;font-weight:500}
  tbody th{font-weight:500;white-space:nowrap}
  .asof{display:block}
  .row-end{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px}
  .status{font-size:15px}
  .status.ok{color:var(--ok)}
  .status.bad{color:var(--bad)}
  .decide{display:flex;flex-direction:column;gap:10px;padding:12px 14px;border:1px solid var(--border-strong);border-radius:10px;background:var(--surface-2)}
  .decide p{font-size:15px}
  .buttons{display:flex;flex-wrap:wrap;gap:10px}
  .decide :global(.button){min-height:44px;padding:6px 18px;font-size:15px}
  .cols{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(260px,100%),1fr));gap:14px}
  .gl{color:var(--text-2);font-size:13px;font-weight:500}
  .raw>summary{min-height:36px;padding:0;color:var(--text-2);font-size:14px}
  .raw[open]{display:flex;flex-direction:column;gap:12px}
  pre{margin:0;padding:10px 12px;border:1px solid var(--border);border-radius:10px;background:var(--surface-2);font-family:var(--mono);font-size:13px;line-height:1.5;white-space:pre-wrap;overflow-wrap:anywhere;max-height:360px;overflow:auto}
  .copy{min-height:32px;padding:0 10px;border:0;border-radius:8px;background:transparent;color:var(--text-2);cursor:pointer}
  .copy:hover{background:var(--surface-2);color:var(--text)}
  .rv{font-weight:500}
  .ph{margin-left:6px;color:var(--text-2);font-family:var(--mono);font-size:.82em}
  .held{text-decoration:underline dotted;text-underline-offset:3px}
  :global(.no-ph) .ph{display:none}
</style>
