<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { doing, dueWords, farWords, hour, stopWork } from "../lib/doing.svelte";
  import { locale, t } from "../lib/i18n";
  import { isTheirs, mayOpen } from "../lib/target.svelte";
  import type { Ended, Work } from "../lib/types";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import SideHead from "./SideHead.svelte";
  import Slab from "./Slab.svelte";

  /** What incentru is doing: what runs, what just ended and what comes by itself. */
  const now = $derived([...(doing.view?.now || [])].reverse());
  const just = $derived((doing.view?.just || []).slice(0, 6));
  const next = $derived((doing.view?.next || []).slice(0, 6));

  // Work asked to stop is over a moment later; until then its button says so.
  let stopping = $state<string[]>([]);
  let problem = $state("");
  async function stop(w: Work) {
    problem = "";
    stopping = [...stopping, w.id];
    try {
      await stopWork(w.id);
      document.getElementById("side-title")?.focus({ preventScroll: true });
    } catch (e) {
      stopping = stopping.filter((id) => id !== w.id);
      // It may have ended by itself in the meantime.
      if (doing.view?.now?.some((x) => x.id === w.id)) problem = (e as Error).message;
    }
  }
  const asked = (w: Work) => (w.asked_by === "you" ? t("asked by you") : w.asked_by === "incentru" ? t("by itself") : t("asked by {who}", { who: w.who }));
  const under = (w: Work) => [w.step, farWords(w), t("since {time}", { time: hour(w.since) }), asked(w)].filter(Boolean).join(" · ");
  const took = (e: Ended) => {
    if (e.state !== "finished") return e.outcome;
    if (e.took_ms === undefined) return "";
    const s = e.took_ms / 1000;
    return s < 60 ? t("{n} s", { n: s.toLocaleString(locale(), { maximumFractionDigits: s < 10 ? 1 : 0 }) }) : t("{n} min", { n: Math.round(s / 60) });
  };
</script>

<SideHead title={t("What incentru is doing")} line={t("In your systems, for you, your tasks and your AI")} />
{#if problem}<ErrorBox text={problem} />{/if}

<section aria-labelledby="doing-now">
  <h3 id="doing-now">{t("Now")}</h3>
  {#if now.length}
    <ul class="now">
      {#each now as w (w.id)}
        <li>
          <Slab state="run" />
          <div><span class="what">{w.what}</span><span class="under">{under(w)}</span></div>
          {#if w.stoppable}<Button size="small" disabled={stopping.includes(w.id)} label={t("Stop: {what}", { what: w.what })} onclick={() => stop(w)}>{stopping.includes(w.id) ? t("Stopping…") : t("Stop")}</Button>
          {:else if w.asked_by === "tool" && isTheirs()}<Button size="small" href="#sessions" label={t("Look at what {tool} does", { tool: w.who })}>{t("Look")}</Button>{/if}
        </li>
      {/each}
    </ul>
  {:else}<p class="under">{t("Nothing running")}{doing.view?.read ? " · " + t("all read {when}", { when: hour(doing.view.read) }) : ""}</p>{/if}
</section>

{#if just.length}
  <section aria-labelledby="doing-just">
    <h3 id="doing-just">{t("Just now")}</h3>
    <ul class="times">
      {#each just as e, i (i)}
        <li><span class="time">{hour(e.when)}</span><span class="name">{e.what}</span><span class="end">{#if e.state === "failed"}<Dot state="bad" />{:else if e.state === "waiting"}<Dot state="warn" />{/if}{took(e)}</span></li>
      {/each}
    </ul>
  </section>
{/if}

{#if next.length}
  <section aria-labelledby="doing-next">
    <h3 id="doing-next">{t("Next, by itself")}</h3>
    <ul class="times">
      {#each next as d, i (i)}<li><span class="time">{dueWords(d.when)}</span><span class="name">{d.what}</span></li>{/each}
    </ul>
  </section>
{/if}

{#if mayOpen("activity")}<div><Button href="#activity">{t("All of it, in Activity")}</Button></div>{/if}

<style>
  h3{padding-bottom:6px;color:var(--t3);font-size:var(--f-2);font-weight:400}
  .now li{display:flex;align-items:center;gap:11px;padding:8px 0;border-top:1px solid var(--ln)}
  .now div{flex:1;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  .what{font-weight:500}
  .under,.end{color:var(--t3);font-size:var(--f-2);font-variant-numeric:tabular-nums}
  .times li{display:flex;align-items:baseline;gap:12px;padding:6px 0}
  .time{flex:0 0 58px;white-space:nowrap;color:var(--t3);font-size:var(--f-2);font-variant-numeric:tabular-nums}
  .name{flex:1;min-width:0;overflow-wrap:anywhere}
  .end{flex:none;display:flex;align-items:center;gap:6px}
</style>
