<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { post, put } from "../lib/api";
  import { locale, t, tn } from "../lib/i18n";
  import { app, toast } from "../lib/store.svelte";
  import type { Mark, ReviewPerson, ReviewRow, ReviewView } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Chip from "../parts/Chip.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Section from "../parts/Section.svelte";
  import { cellFacts, filterName, stateWords, takeAway } from "./access";

  const id = app.route.arg || "";
  const path = `/api/access/reviews/${encodeURIComponent(id)}`;

  let view = $state.raw<ReviewView | null>(null);
  let error = $state("");
  let busy = $state(false);
  let only = $state<"" | "open" | Mark>("");
  let text = $state("");
  let by = $state("");

  const open = $derived(view ? view.accounts - view.keep - view.remove : 0);
  const done = $derived(!!view?.finished);

  let asked = 0;
  async function load(offset = 0, limit?: number) {
    const mine = ++asked;
    try {
      const got = await post<ReviewView>(path, { text: text.trim(), only, offset, limit });
      if (mine !== asked) return;
      // The accounts to remove by hand stay as they were shown: a search is only about the people.
      view = { ...got, by_hand: view?.finished ? view.by_hand : got.by_hand, rows: offset && view ? [...view.rows, ...got.rows] : got.rows };
      error = "";
    } catch (e) {
      if (mine === asked) error = (e as Error).message;
    }
  }
  onMount(() => {
    void load();
    return () => clearTimeout(timer);
  });
  let timer: ReturnType<typeof setTimeout>;
  function soon() {
    clearTimeout(timer);
    timer = setTimeout(() => load(), 200);
  }
  function show(what: typeof only) {
    only = what;
    void load();
  }

  // The rows stay in place while they are marked, also under a filter they no longer match, so
  // nothing moves under the finger.
  async function mark(rows: ReviewRow[], to: Mark, over = true) {
    if (!view || busy) return;
    const marks: Record<string, Mark | ""> = {};
    let keep = view.keep;
    let remove = view.remove;
    const next = view.rows.map((r) => {
      if (!rows.includes(r)) return r;
      return { ...r, cells: r.cells.map((c) => {
        if (c.mark === to || (c.mark && !over)) return c;
        if (c.mark === "keep") keep--;
        if (c.mark === "remove") remove--;
        if (to === "keep") keep++;
        else remove++;
        marks[c.account] = to;
        return { ...c, mark: to };
      }) };
    });
    await send(marks, { ...view, rows: next, keep, remove });
  }
  async function markOne(row: ReviewRow, account: string, to: Mark) {
    const one = { ...row, cells: row.cells.filter((c) => c.account === account) };
    if (!view || busy || one.cells[0].mark === to) return;
    const was = one.cells[0].mark;
    await send({ [account]: to }, {
      ...view,
      keep: view.keep + Number(to === "keep") - Number(was === "keep"),
      remove: view.remove + Number(to === "remove") - Number(was === "remove"),
      rows: view.rows.map((r) => (r === row ? { ...r, cells: r.cells.map((c) => (c.account === account ? { ...c, mark: to } : c)) } : r)),
    });
  }
  async function send(marks: Record<string, Mark | "">, after: ReviewView) {
    if (!Object.keys(marks).length) return;
    busy = true;
    try {
      await put(`${path}/marks`, { marks });
      view = after;
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = false;
  }

  async function finish() {
    busy = true;
    try {
      await post(`${path}/finish`, { by: by.trim() });
      only = "";
      await load();
      window.scrollTo?.(0, 0);
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = false;
  }
  // The list stays as long as it is while its accounts are ticked.
  function tick(account: string, isDone: boolean) {
    const was = view?.by_hand.find((h) => h.account === account);
    if (!view || !was || was.done === isDone) return;
    const n = isDone ? 1 : -1;
    view = { ...view, taken: view.taken + n, hand_left: view.hand_left - n, by_hand: view.by_hand.map((h) => (h === was ? { ...h, done: isDone } : h)) };
  }
  async function byHand(account: string, isDone: boolean) {
    tick(account, isDone);
    try {
      await put(`${path}/hand`, { account, done: isDone });
    } catch (e) {
      tick(account, !isDone);
      toast((e as Error).message, true);
    }
  }
  let loadingHand = $state(false);
  async function moreByHand() {
    if (!view) return;
    loadingHand = true;
    try {
      const got = await post<ReviewView>(path, { limit: 1, hand_offset: view.by_hand.length });
      const have = new Set(view.by_hand.map((h) => h.account));
      view = { ...view, taken: got.taken, hand_total: got.hand_total, hand_left: got.hand_left, by_hand: [...view.by_hand, ...got.by_hand.filter((h) => !have.has(h.account))] };
    } catch (e) {
      toast((e as Error).message, true);
    }
    loadingHand = false;
  }
  const go = (people: ReviewPerson[]) => (location.hash = takeAway(people));
  const count = (people: ReviewPerson[]) => new Set(people.map((p) => p.id)).size;
  const day = (iso: string) => new Date(iso).toLocaleDateString(locale(), { dateStyle: "long" });
</script>

<a class="back" href="#reviews"><Icon name="back" size={18} />{t("Access reviews")}</a>
{#if error}<ErrorBox text={error} />{/if}

{#if view}
  <PageHeader title={t("Access review of {day}", { day: day(view.made) })}
    line={[filterName(view.filter || "", view.main), ...view.systems, tn(view.people, "{n} person", "{n} people"), tn(view.accounts, "{n} account", "{n} accounts")].join(" · ")} />

  {#if done}
    <p class="state"><Dot state="ok" />{view.by ? t("Finished on {day} by {name}", { day: day(view.finished!), name: view.by }) : t("Finished on {day}", { day: day(view.finished!) })}</p>
    {#if view.remove}
      <Section id="away" title={tn(view.remove, "{n} account to take away", "{n} accounts to take away")} note={view.taken ? t("{n} done", { n: view.taken }) : undefined}>
        {#if view.rounds.length}
          <p class="quiet">{t("The task turns off each person's accounts only in the systems you marked. You see every change before it is made.")}</p>
          {#if view.rounds_total > 1}<p class="quiet">{t("One task takes at most 100 people, so this is done in {n} rounds.", { n: view.rounds_total })}</p>{/if}
          <div class="buttons">
            {#each view.rounds as r, i (i)}
              <Button kind={i ? "secondary" : "primary"} onclick={() => go(r)}>
                {view.rounds_total > 1 ? t("Round {i}: {people}", { i: i + 1, people: tn(count(r), "{n} person", "{n} people") }) : tn(count(r), "Take access away from {n} person", "Take access away from {n} people")}
              </Button>
            {/each}
          </div>
          {#if view.rounds_total > view.rounds.length}<p class="quiet">{t("The next rounds show here once these are done.")}</p>{/if}
        {/if}
        {#if view.by_hand.length}
          <h3>{t("Do this by hand")}</h3>
          <p class="quiet">{t("incentru has no task that takes accounts away in these systems. Tick each one when you have done it.")}</p>
          <ul class="hand">
            {#each view.by_hand as h (h.account)}
              <li><label><input type="checkbox" checked={h.done} onchange={(e) => byHand(h.account, e.currentTarget.checked)}><span>{h.name} · {h.system}{#if h.login && h.login !== h.name}<span class="quiet">{h.login}</span>{/if}</span></label></li>
            {/each}
          </ul>
          {#if view.by_hand.length < view.hand_total}
            <div class="buttons">
              <span class="quiet">{t("Showing {shown} of {total}", { shown: view.by_hand.length, total: view.hand_total })}</span>
              <Button disabled={loadingHand} onclick={moreByHand}>{t("Show more")}</Button>
            </div>
          {/if}
        {/if}
        {#if !view.rounds_total && !view.hand_left}<p>{t("Everything you marked is taken away.")}</p>{/if}
      </Section>
    {/if}
    <SaveCopy source={{ review: id }} label={t("Save the result")} names />
  {/if}

  <div class="tools">
    <div class="chips" role="group" aria-label={t("Show")}>
      <Chip label={`${t("All")} · ${view.accounts}`} on={!only} onclick={() => show("")} />
      {#if !done}<Chip label={`${t("No answer")} · ${open}`} on={only === "open"} onclick={() => show("open")} />{/if}
      <Chip label={`${t("Keep")} · ${view.keep}`} on={only === "keep"} onclick={() => show("keep")} />
      <Chip label={`${t("Remove")} · ${view.remove}`} on={only === "remove"} onclick={() => show("remove")} />
    </div>
    <div class="narrow">
      <input class="in" type="search" bind:value={text} oninput={soon} placeholder={t("Name, email address or login")} aria-label={t("Name, email address or login")} autocomplete="off" spellcheck="false">
      {#if !done && view.rows.length}<Button disabled={busy} onclick={() => mark(view!.rows, "keep", false)}>{t("Keep all shown without an answer")}</Button>{/if}
    </div>
  </div>

  {#if view.rows.length}
    <ul class="people">
      {#each view.rows as row (row.id)}
        <li>
          <div class="who">
            <strong>{row.name}</strong>
            {#if row.email && row.email !== row.name}<span class="quiet">{row.email}</span>{/if}
            {#if row.words}<span class="state"><Dot state="warn" />{row.words}</span>{/if}
          </div>
          <div class="accounts">
            {#each row.cells as c (c.account)}
              <div class="account">
                <div class="facts">
                  <span><b>{c.system}</b> · {stateWords(c)}</span>
                  {#each cellFacts(c) as f, i (i)}<span class="quiet">{f}</span>{/each}
                </div>
                {#if done}<span class="state"><Dot state={c.mark === "remove" ? "warn" : "ok"} />{c.mark === "remove" ? t("Remove") : t("Keep")}</span>
                {:else}
                  <div class="marks" role="group" aria-label={`${row.name} · ${c.system}`}>
                    <Chip label={t("Keep")} on={c.mark === "keep"} onclick={() => markOne(row, c.account, "keep")} />
                    <Chip label={t("Remove")} on={c.mark === "remove"} onclick={() => markOne(row, c.account, "remove")} />
                  </div>
                {/if}
              </div>
            {/each}
          </div>
        </li>
      {/each}
    </ul>
    {#if view.rows.length < view.total}
      <div class="buttons">
        <span class="quiet">{t("Showing {shown} of {total}", { shown: view.rows.length, total: view.total })}</span>
        <Button onclick={() => load(view!.rows.length)}>{t("Show more")}</Button>
      </div>
    {/if}
  {:else}
    <p class="quiet">{t("Nobody here.")}</p>
  {/if}

  {#if !done}
    <section class="panel" aria-labelledby="finish">
      <h2 id="finish">{t("Finish the review")}</h2>
      {#if open}<p>{tn(open, "{n} account has no answer yet.", "{n} accounts have no answer yet.")}</p>
      {:else}<p class="quiet">{t("Your answers can't be changed after this. Nothing is taken away yet: you start that on the next page.")}</p>{/if}
      <label class="by">{t("Reviewed by")} <span class="quiet">{t("optional, it goes in the file")}</span><input class="in" bind:value={by} autocomplete="name" maxlength="120"></label>
      <div class="buttons"><Button kind="primary" disabled={busy || open > 0} onclick={finish}>{t("Finish")}</Button></div>
    </section>
  {/if}
{/if}

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  h2{font-size:20px;font-weight:600}
  h3{font-size:17px;font-weight:600}
  .quiet{color:var(--text-2);font-size:14px;font-weight:400;overflow-wrap:anywhere}
  .state{display:flex;align-items:center;gap:8px;font-size:15px}
  .tools{display:flex;flex-direction:column;gap:14px}
  .chips,.narrow,.buttons,.marks{display:flex;flex-wrap:wrap;align-items:center;gap:8px 12px}
  .marks{gap:8px}
  .narrow input{flex:1 1 260px;max-width:420px}
  ul{margin:0;padding:0;list-style:none}
  .people{border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .people > li{display:grid;grid-template-columns:minmax(200px,1fr) 2.4fr;gap:12px 24px;padding:16px 20px}
  .people > li + li{border-top:1px solid var(--border)}
  .who,.facts{display:flex;flex-direction:column;gap:3px;min-width:0;overflow-wrap:anywhere}
  .accounts{display:flex;flex-direction:column;gap:14px}
  .account{display:flex;flex-wrap:wrap;align-items:flex-start;justify-content:space-between;gap:8px 20px}
  .facts{flex:1 1 220px}
  .hand{display:flex;flex-direction:column}
  .hand label{display:flex;align-items:center;gap:12px;min-height:48px}
  .hand .quiet{display:block}
  .by{display:flex;flex-direction:column;gap:6px;max-width:420px;font-weight:500}
  @media (max-width:640px){.people > li{grid-template-columns:1fr;padding:16px 18px}}
</style>
