<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /**
   * Requests of the same kind from the same asker, answered together. Each row says all its change
   * does, or opens to say it, and nothing is approved before every ticked one was in sight.
   */
  import { tick, untrack } from "svelte";
  import { SvelteMap, SvelteSet } from "svelte/reactivity";
  import { decide, forWhom, minutesLeft, sentence, timeLeft, who, type Approval } from "../lib/approvals";
  import { t, tn } from "../lib/i18n";
  import { answer, hour, stateOf } from "../places/entries";
  import Ask from "./Ask.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Wait from "./Wait.svelte";

  let { title, changes, onanswer }: { title: string; changes: Approval[]; onanswer: () => Promise<void> | void } = $props();

  // One that came after the group was opened is not ticked: nobody chose it.
  const ticked = new SvelteSet<string>(untrack(() => changes).filter((c) => stateOf(c) === "waiting").map((c) => c.id));
  const opened = new SvelteSet<string>();
  const looked = new SvelteSet<string>();
  const failed = new SvelteMap<string, string>();
  let busy = $state(false);
  let error = $state("");
  let said = $state("");
  let outcome = $state<HTMLElement>();
  let now = $state(Date.now());
  $effect(() => {
    const clock = setInterval(() => {
      const ended = open.some((c) => !minutesLeft(c.expires, Date.now()));
      now = Date.now();
      if (ended) void onanswer();
    }, 5000);
    return () => clearInterval(clock);
  });

  const open = $derived(changes.filter((c) => stateOf(c) === "waiting" && minutesLeft(c.expires, now) > 0));
  const chosen = $derived(open.filter((c) => ticked.has(c.id)));
  const unseen = $derived(chosen.filter((c) => !c.simple && !looked.has(c.id)).length);
  const newest = $derived(changes.reduce((a, b) => (Date.parse(b.requested) > Date.parse(a.requested) ? b : a)));
  const soonest = $derived(open.length ? Math.min(...open.map((c) => minutesLeft(c.expires, now))) : 0);

  const flip = (set: SvelteSet<string>, id: string) => (set.has(id) ? set.delete(id) : set.add(id));

  async function choose(choice: "approve" | "reject") {
    busy = true;
    error = "";
    const ids = chosen.map((c) => c.id);
    try {
      const results = await decide(ids, choice, "", { quiet: true });
      const done = results.filter((r) => !r.error).length;
      for (const r of results) {
        if (r.error) failed.set(r.id, r.error);
        else failed.delete(r.id);
      }
      said = [
        done ? (choice === "approve" ? tn(done, "You said yes to {n} change.", "You said yes to {n} changes.") : tn(done, "You said no to {n} change.", "You said no to {n} changes.")) : "",
        ids.length > done ? tn(ids.length - done, "{n} was not answered: its row says why.", "{n} were not answered: their rows say why.") : "",
        done && choice === "approve" && !newest.routine ? t("Your AI tool may go ahead once with each.") : "",
      ].filter(Boolean).join(" ");
      await onanswer();
    } catch (e) {
      error = (e as Error).message;
    }
    busy = false;
    await tick();
    if (said) outcome?.focus({ preventScroll: true });
  }
</script>

<article class="group" aria-labelledby="group-title">
  <header>
    <p class="sub first">{t("{tool} asked at {time}", { tool: who(newest), time: hour(newest.requested) })}</p>
    <h2 id="group-title" tabindex="-1">{title}</h2>
  </header>

  <ul class="rows">
    {#each changes as c, i (c.id)}
      {@const waits = open.includes(c)}
      <li>
        <div class="row">
          {#if waits}<label class="pick"><input type="checkbox" checked={ticked.has(c.id)} disabled={busy} onchange={() => flip(ticked, c.id)} aria-label={sentence(c)} /></label>
          {:else if c.state === "approved" || c.state === "used"}<svg class="tick" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" style:--d={`${Math.min(i * 60, 900)}ms`}><path d="M3 8.5 6.5 12 13 4.5" /></svg>
          {:else}<span class="pick"></span>{/if}
          <div class="what">
            <span class="name">{sentence(c)}</span>
            {#if forWhom(c)}<span class="quiet">{forWhom(c)}</span>{/if}
            {#if c.first}<span class="quiet">{c.first}</span>{/if}
            {#if !waits}<span class="sub">{stateOf(c) === "waiting" ? t("it ended before an answer") : answer(c)}</span>{/if}
            {#if failed.has(c.id) && c.state !== "approved" && c.state !== "used"}<ErrorBox text={failed.get(c.id)!} />{/if}
          </div>
          {#if !c.simple}
            <Button size="small" expanded={opened.has(c.id)} label={t("Look at: {what}", { what: sentence(c) })} onclick={() => flip(opened, c.id)}>{opened.has(c.id) ? t("Close") : t("Look")}</Button>
          {/if}
        </div>
        {#if opened.has(c.id)}<div class="inside"><Ask id={c.id} change={c} bare onloaded={() => looked.add(c.id)} /></div>{/if}
      </li>
    {/each}
  </ul>

  <p class="outcome" tabindex="-1" aria-live="polite" bind:this={outcome}>{said}</p>
  {#if error}<ErrorBox text={error} />{/if}
  {#if open.length}
    <div class="buttons">
      <Button kind="primary" disabled={busy || !chosen.length || !!unseen} onclick={() => choose("approve")}>{tn(chosen.length, "Approve {n} change", "Approve {n} changes")}</Button>
      <Button disabled={busy || !chosen.length} onclick={() => choose("reject")}>{t("Refuse")}</Button>
      {#if unseen}<span class="quiet">{tn(unseen, "Look at {n} more first", "Look at {n} more first")}</span>{/if}
    </div>
    <Wait on={busy} what={t("Sending your answer")} />
    <p class="sub">{timeLeft(soonest)}</p>
  {/if}
</article>

<style>
  .group{display:flex;flex-direction:column;gap:16px;min-width:0}
  header{display:flex;flex-direction:column;gap:6px}
  h2{font-size:var(--f-k);font-weight:500;line-height:1.35;letter-spacing:-.005em;text-wrap:balance}
  h2:focus,.outcome:focus{outline:none}
  .first::first-letter{text-transform:uppercase}
  .rows{border-top:1px solid var(--ln)}
  .rows > li{border-bottom:1px solid var(--ln)}
  .row{display:flex;align-items:center;gap:10px;min-height:var(--row);padding:6px 0}
  .pick{flex:none;display:inline-flex;align-items:center;justify-content:center;width:16px;min-height:var(--ctl)}
  .what{flex:1;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  .name,.outcome{font-weight:500}
  .outcome:empty{display:none}
  .inside{padding:6px 0 16px 26px}
  .tick{flex:none}
  .tick path{fill:none;stroke:var(--ok);stroke-width:1.8;stroke-linecap:round;stroke-linejoin:round;stroke-dasharray:24;animation:ic-draw .3s ease-out var(--d,0ms) both}
  @media (pointer:coarse){.pick{width:44px}.inside{padding-left:0}}
</style>
