<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { names, p } from "../places/privacy.svelte";
  import { when } from "../lib/when";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Seg from "./PrivacySeg.svelte";

  interface Call { time: string; tool: string; connection: string; action?: string; lock: string; why: string }
  interface Trial {
    calls: number; oldest?: string; refused_n: number; refused?: Call[]; let_through_n?: number; let_through?: Call[];
    by_lock?: Record<string, number>; titles?: Record<string, string>; not_judged?: { lock: string; n: number; reason: string }[];
  }

  const kinds = $derived(p.m?.kinds || []);
  let adding = $state(false);
  let from = $state("");
  let to = $state("");
  let chosen = $state<string[]>([]);
  let trial = $state<Trial | null>(null);
  let failed = $state("");
  let trying = $state(false);

  const title = (lock: string) => trial?.titles?.[lock] || lock;
  const ordered = (list: string[]) => kinds.filter((k) => list.includes(k));

  function toggle(f: { kinds: string[] }, k: string) {
    const has = f.kinds.includes(k);
    if (has && f.kinds.length === 1) {
      toast(t("A flow needs at least one kind of value. Remove it to stop it."));
      return;
    }
    f.kinds = has ? f.kinds.filter((x) => x !== k) : ordered([...f.kinds, k]);
    p.dirty = true;
  }
  function remove(i: number) {
    p.flows.splice(i, 1);
    p.dirty = true;
  }
  function openAdd() {
    const all = names();
    from = all[0] || "";
    to = all[1] || all[0] || "";
    chosen = [];
    adding = true;
  }
  function allow() {
    if (from === to) return toast(t("Pick two different systems."), true);
    if (!chosen.length) return toast(t("Pick the kinds of value that may go."), true);
    const have = p.flows.find((f) => f.from === from && f.to === to);
    if (have) have.kinds = ordered([...have.kinds, ...chosen]);
    else p.flows.push({ from, to, kinds: ordered(chosen) });
    adding = false;
    p.dirty = true;
  }
  async function tryFlows() {
    trying = true;
    failed = "";
    try {
      trial = await post<Trial>("/api/locks/try", { flows: p.flows });
    } catch (e) {
      trial = null;
      failed = (e as Error).message;
    } finally {
      trying = false;
    }
  }
  const stamp = (iso: string) => when(iso);
</script>

{#snippet call(c: Call)}
  <li><span class="quiet">{stamp(c.time)}</span> <span class="mono">{c.tool}</span> <span class="quiet">{c.connection}{c.action ? " " + c.action : ""}</span>
    <span class="tag">{title(c.lock)}</span> <span class="quiet">{c.why}</span></li>
{/snippet}

<section class="panel" aria-labelledby="flows">
  <div class="top">
    <h2 id="flows">{t("Between systems")}</h2>
    <Button disabled={trying} onclick={tryFlows}>{t("Try these flows")}</Button>
    <Button disabled={names().length < 2} onclick={openAdd}>{t("Allow a flow")}</Button>
  </div>
  <p class="quiet">{t("A placeholder is filled in only on the system its value came from. Allow a flow to let one kind of value go from one system to another.")}</p>
  {#if p.m?.enrolled}<p class="quiet">{t("Flows still apply to AI tools connected to this computer.")}</p>{/if}

  {#if adding}
    <div class="add">
      <select class="in" aria-label={t("From system")} bind:value={from}>{#each names() as n}<option value={n}>{n}</option>{/each}</select>
      <span aria-hidden="true">→</span>
      <select class="in" aria-label={t("To system")} bind:value={to}>{#each names() as n}<option value={n}>{n}</option>{/each}</select>
      <div class="kinds" role="group" aria-label={t("Kinds of value")}>
        {#each kinds as k}
          <button type="button" aria-pressed={chosen.includes(k)} onclick={() => (chosen = chosen.includes(k) ? chosen.filter((x) => x !== k) : [...chosen, k])}>{k}</button>
        {/each}
      </div>
      <Button kind="primary" onclick={allow}>{t("Allow")}</Button>
      <Button kind="quiet" onclick={() => (adding = false)}>{t("Cancel")}</Button>
    </div>
  {/if}

  {#if !p.flows.length}
    <p class="quiet">{t("No flows: every value stays in the system it came from.")}</p>
  {:else}
    <ul class="flows">
      {#each p.flows as f, i (f.from + ">" + f.to)}
        <li>
          <span class="who"><span class="mono">{f.from} → {f.to}</span><span class="quiet">{t("values filled in on {system}", { system: f.to })}</span></span>
          <Seg label={t("Kinds of value from {from} to {to}", { from: f.from, to: f.to })} value="" options={kinds.map((k) => ({ value: k, label: k }))}
            onpick={(k) => toggle(f, k)} chosen={f.kinds} />
          <Button kind="quiet" onclick={() => remove(i)}>{t("Remove")}</Button>
        </li>
      {/each}
    </ul>
  {/if}
  <p class="quiet">{t("Try these flows shows which recorded AI requests they would have stopped or let through, before you save them.")}</p>

  <div role="status">
    {#if failed}<ErrorBox text={failed} />{/if}
    {#if trial}
      <div class="trial">
        {#if !trial.calls}
          <p>{t("Your AI tool made no requests in this time, so there is nothing to try this on.")}</p>
        {:else}
          <p>{tn(trial.calls, "Checked {n} request since {date}.", "Checked {n} requests since {date}.", { date: when(trial.oldest) })}
            {trial.refused_n === 0 ? t("None would have been stopped.") : tn(trial.refused_n, "{n} would have been stopped:", "{n} would have been stopped:")}</p>
        {/if}
        {#if Object.keys(trial.by_lock || {}).length > 1}
          <p>{#each Object.entries(trial.by_lock || {}) as [k, n]}<span class="tag">{title(k)}: {n}</span> {/each}</p>
        {/if}
        <ul class="calls">{#each trial.refused || [] as c}{@render call(c)}{/each}</ul>
        {#if trial.refused_n > (trial.refused || []).length}
          <p class="quiet">{tn(trial.refused_n - (trial.refused || []).length, "and {n} more", "and {n} more")}</p>
        {/if}
        {#if trial.let_through_n}
          <p>{tn(trial.let_through_n, "{n} request that was stopped would have run:", "{n} requests that were stopped would have run:")}</p>
          <ul class="calls">{#each trial.let_through || [] as c}{@render call(c)}{/each}</ul>
        {/if}
        {#each trial.not_judged || [] as g}
          <p class="quiet">{tn(g.n, "{rule} could not be checked on {n} request: {reason}.", "{rule} could not be checked on {n} requests: {reason}.", { rule: title(g.lock), reason: g.reason })}</p>
        {/each}
      </div>
    {/if}
  </div>
</section>

<style>
  .panel{display:flex;flex-direction:column;gap:14px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  h2{flex:1 1 200px;font-size:20px;font-weight:600}
  .top{display:flex;flex-wrap:wrap;align-items:center;gap:12px}
  .quiet{color:var(--text-2);font-size:15px}
  .mono{font-family:var(--mono)}
  .tag{padding:2px 8px;border:1px solid var(--border-strong);border-radius:8px;font-size:13px;color:var(--text-2)}
  .add{display:flex;flex-wrap:wrap;align-items:center;gap:12px;padding:14px;border:1px solid var(--border);border-radius:12px}
  .kinds{display:inline-flex;flex-wrap:wrap;gap:6px}
  .kinds button{min-height:44px;padding:6px 14px;border:1px solid var(--border-strong);border-radius:10px;background:transparent;cursor:pointer}
  .kinds button[aria-pressed="true"]{background:var(--primary);color:var(--on-primary)}
  .flows{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:12px}
  .flows > li{display:flex;flex-wrap:wrap;align-items:center;gap:10px 20px;padding:12px 16px}
  .flows > li + li{border-top:1px solid var(--border)}
  .who{display:flex;flex-direction:column;gap:4px;flex:1 1 220px;min-width:0;overflow-wrap:anywhere}
  .trial{display:flex;flex-direction:column;gap:10px}
  .calls{display:flex;flex-direction:column;gap:8px}
</style>
