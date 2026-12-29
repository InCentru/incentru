<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { post, put } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask, looking, toast } from "../lib/store.svelte";
  import type { AccessCell, AccessRow, AccessView, ReviewSummary } from "../lib/types";
  import { keeps, manages } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import Card from "../parts/Card.svelte";
  import Chip from "../parts/Chip.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Section from "../parts/Section.svelte";
  import { askedOf, cellFacts, filterName, forMany, foundIn, leaving, MAX_PEOPLE, pickLeaver, saidOf, startFor, stateWords, takeFound, unsaidWords, unsays } from "./access";
  import { single } from "./tasks";

  let view = $state.raw<AccessView | null>(null);
  let error = $state("");
  let busy = $state(false);
  let choosing = $state(false);
  let text = $state(looking.text);

  const filter = $derived(app.route.name === "people" ? app.route.arg || "" : "");
  const tasks = $derived(single(answers().tasks || []));
  const main = $derived(view?.main || null);
  // Without a main list, or with only a part of it, nobody found does not mean there is nobody.
  const canTell = $derived((filter !== "left" && filter !== "not_in_main") || !!main?.whole);
  const columns = $derived((view?.systems || []).filter((s) => looking.system ? s.system === looking.system : s.own > 0 || looking.outside));

  // What a system says of no account is told once, below the table, and not again for each filter.
  const silent = $derived(columns.filter((s) => s.unsaid?.length));
  const notSaid = $derived((view?.not_said || []).filter((n) => !silent.some((s) => s.system === n.system && unsays(s.unsaid, saidOf(filter)))));

  const ticks = $derived(new Set(looking.ticked.map((r) => r.id)));
  const canTick = $derived(tasks.some((k) => k.many));
  const offered = $derived(forMany(tasks, looking.ticked));
  const allShown = $derived(!!view?.rows.length && view.rows.every((r) => ticks.has(r.id)));
  const tick = (row: AccessRow) => (looking.ticked = ticks.has(row.id) ? looking.ticked.filter((r) => r.id !== row.id) : [...looking.ticked, row]);
  function tickShown() {
    const shown = new Set((view?.rows || []).map((r) => r.id));
    looking.ticked = allShown ? looking.ticked.filter((r) => !shown.has(r.id)) : [...looking.ticked, ...(view?.rows || []).filter((r) => !ticks.has(r.id))];
  }

  let asked = 0;
  async function load(offset = 0) {
    const mine = ++asked;
    const q = { filter, text: looking.text, systems: looking.system ? [looking.system] : [], outside: looking.outside, offset };
    try {
      const got = await post<AccessView>("/api/access", q);
      if (mine !== asked) return;
      view = offset && view ? { ...got, rows: [...view.rows, ...got.rows] } : got;
      error = "";
    } catch (e) {
      if (mine === asked) error = (e as Error).message;
    }
  }
  $effect(() => {
    void [filter, looking.text, looking.system, looking.outside];
    untrack(() => load());
  });

  let timer: ReturnType<typeof setTimeout>;
  function soon() {
    clearTimeout(timer);
    timer = setTimeout(() => (looking.text = text.trim()), 200);
  }
  onMount(() => {
    ask("tasks", "/api/tasks").catch(() => {});
    return () => clearTimeout(timer);
  });

  async function change(what: () => Promise<unknown>) {
    busy = true;
    try {
      await what();
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = false;
  }
  const picked = $derived({ filter: filter || undefined, systems: looking.system ? [looking.system] : undefined, outside: looking.outside || undefined });
  const source = $derived({ access: { ...picked, text: looking.text || undefined } });
  const review = () =>
    change(async () => {
      location.hash = to("review", (await post<ReviewSummary>("/api/access/reviews", picked)).id);
    });
  const choose = (system: string) =>
    change(async () => {
      await put("/api/access/main", { system });
      choosing = false;
    });
  const fine = (row: AccessRow) =>
    change(async () => {
      for (const c of stillIn(row)) await post("/api/access/fine", { account: c.account, reason: row.left, fine: true });
      toast(t("This is fine from now on. You can take it back below."));
    });
  const notFine = (account: string) => change(() => post("/api/access/fine", { account, reason: "", fine: false }));

  const stillIn = (row: AccessRow) => row.cells.filter((c) => c.left && !c.fine);
  const of = (row: AccessRow, system: string): AccessCell[] => row.cells.filter((c) => c.system === system);
</script>

{#snippet picker(label: string)}
  <select class="in" aria-label={label} disabled={busy} value={main?.system || ""} onchange={(e) => choose(e.currentTarget.value)}>
    {#if !main}<option value="" disabled>{t("Choose a system")}</option>{/if}
    {#each (view?.systems || []).filter((s) => s.own) as s (s.system)}<option value={s.system}>{s.system} · {tn(s.people, "{n} account", "{n} accounts")}</option>{/each}
  </select>
{/snippet}

<PageHeader title={t("Who has access")} line={t("Everyone's accounts in all your systems, side by side, from the lists kept on this computer.")} />
{#if error}<ErrorBox text={error} />{/if}

{#if view && !view.systems.length}
  <Empty icon="find" title={view.filling ? t("incentru is still listing the people in your systems") : t("No system's people are listed yet")}>
    {t("Add a system with accounts, such as a staff directory or a website. incentru then keeps a list of its people on this computer.")}
    {#snippet buttons()}{#if manages()}<Button kind="primary" href="#connect">{t("Add a system")}</Button>{/if}{/snippet}
  </Empty>
{:else if view}
  {#if !main}
    <Card title={t("Which system is your main list of people?")}>
      <p>{t("Usually the staff directory or the HR system. Whoever is turned off in it, or not in it any more, has left.")}</p>
      {#snippet buttons()}{@render picker(t("Main list of people"))}{/snippet}
    </Card>
  {:else}
    <div class="main">
      <p>{t("Main list of people: {system}", { system: main.system })}{#if !main.chosen}<span class="quiet">{" · " + t("the only one that looks like it")}</span>{/if}</p>
      {#if choosing}{@render picker(t("Main list of people"))}{:else if view.systems.length > 1}<Button kind="quiet" onclick={() => (choosing = true)}>{t("Change")}</Button>{/if}
    </div>
    {#if !main.whole}
      <p class="note">{t("{system} was not read to its end, so incentru can't tell who is missing from it. It shows only who is turned off there.", { system: main.system })}</p>
    {/if}
  {/if}

  <div class="tools">
    <div class="chips" role="group" aria-label={t("Show")}>
      <Chip label={`${filterName("")} · ${view.everyone}`} on={!filter} onclick={() => (location.hash = to("people"))} />
      {#each view.filters.filter((f) => f.ready) as f (f.key)}
        <Chip label={`${filterName(f.key, main?.system)} · ${f.known ? f.count : t("not known")}`} on={filter === f.key} onclick={() => (location.hash = to("people", f.key))} />
      {/each}
    </div>
    <div class="narrow">
      <input class="in" type="search" bind:value={text} oninput={soon} placeholder={t("Name, email address or login")} aria-label={t("Name, email address or login")} autocomplete="off" spellcheck="false">
      <select class="in" aria-label={t("System")} bind:value={looking.system}>
        <option value="">{t("All systems")}</option>
        {#each view.systems as s (s.system)}<option value={s.system}>{s.system}</option>{/each}
      </select>
      <label class="check"><input type="checkbox" bind:checked={looking.outside}>{t("Customers and contacts too")}</label>
    </div>
  </div>

  {#if filter && notSaid.length}
    <ul class="note plain">
      {#each notSaid as n (n.system)}<li>{tn(n.of, "{what}: not known for {count} of {n} account in {system}.", "{what}: not known for {count} of {n} accounts in {system}.", { what: askedOf(filter), count: n.count, system: n.system })}</li>{/each}
    </ul>
  {/if}

  {#if view.rows.length}
    <div class="scroll">
      <table>
        <thead>
          <tr><th scope="col">{#if canTick}<label class="tick"><input type="checkbox" checked={allShown} onchange={tickShown} aria-label={t("Choose everyone shown")}>{t("Person")}</label>{:else}{t("Person")}{/if}</th>{#each columns as s (s.system)}<th scope="col">{s.system}</th>{/each}</tr>
        </thead>
        <tbody>
          {#each view.rows as row (row.id)}
            {@const still = stillIn(row)}
            <tr>
              <th scope="row">
                {#if canTick}<label class="tick"><input type="checkbox" checked={ticks.has(row.id)} onchange={() => tick(row)} aria-label={t("Choose {name}", { name: row.name })}><a href={to("person", row.id)}>{row.name}</a></label>
                {:else}<a href={to("person", row.id)}>{row.name}</a>{/if}
                {#if row.email && row.email !== row.name}<span class="quiet">{row.email}</span>{/if}
                {#if still.length}<span class="why"><Dot state="warn" />{row.words}</span>{/if}
                {#if filter === "left" && still.length}
                  {#each row.maybe || [] as m (m.id)}
                    <span class="quiet">{t("Someone with the same name is in {system}.", { system: main?.system || "" })} <a href={to("person", row.id)}>{t("Is it the same person?")}</a></span>
                  {/each}
                  <span class="do">
                    {#if leaving(tasks, row)}<Button onclick={() => (location.hash = pickLeaver(row))}>{t("Someone is leaving")}</Button>{/if}
                    {#if manages()}<Button kind="quiet" disabled={busy} onclick={() => fine(row)}>{t("This is fine")}</Button>{/if}
                  </span>
                {:else if filter && filter !== "left" && foundIn(tasks, row).length}
                  <span class="do"><Button onclick={() => (location.hash = takeFound(tasks, row))}>{t("Take access away")}</Button></span>
                {/if}
              </th>
              {#each columns as s (s.system)}
                {@const cells = of(row, s.system)}
                <td data-system={s.system} class:none={!cells.length}>
                  {#each cells as c (c.account)}
                    <div class="cell">
                      <span class="state"><Dot state={c.on ? "ok" : "none"} />{stateWords(c, s.unsaid)}</span>
                      {#each cellFacts(c, s.unsaid) as f, i (i)}<span class="quiet">{f}</span>{/each}
                    </div>
                  {:else}<span class="quiet">{t("No account")}</span>{/each}
                </td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if view.rows.length < view.total}
      <div class="more">
        <span class="quiet">{t("Showing {shown} of {total}", { shown: view.rows.length, total: view.total })}</span>
        <Button onclick={() => load(view!.rows.length)}>{t("Show more")}</Button>
      </div>
    {/if}
  {:else}
    <p class="note">{looking.text ? t("Nobody matches “{text}” here.", { text: looking.text }) : !canTell ? t("incentru can't tell yet: it needs your main list of people, read to its end.") : filter === "left" ? t("Nobody who left still has access, as far as your systems say.") : t("Nobody here.")}</p>
  {/if}
  {#if silent.length}
    <ul class="quiet plain">
      {#each silent as s (s.system)}<li>{t("{system} doesn't say: {things}", { system: s.system, things: unsaidWords(s.unsaid || []) })}</li>{/each}
    </ul>
  {/if}

  {#if view.rows.length}
    <div class="buttons">
      <Button disabled={busy} onclick={review}>{t("Start an access review")}</Button>
      {#if keeps()}<Button kind="quiet" href="#reviews">{t("Access reviews")}</Button>{/if}
    </div>
    {#key JSON.stringify(source)}<SaveCopy {source} label={t("Save this list")} names />{/key}
  {/if}

  {#if looking.ticked.length}
    <div class="bar" role="region" aria-label={t("Chosen people")}>
      <p>{tn(looking.ticked.length, "{n} person chosen", "{n} people chosen")}</p>
      {#if looking.ticked.length > MAX_PEOPLE}<p class="quiet">{t("Choose at most {n} people at once.", { n: MAX_PEOPLE })}</p>
      {:else}<div class="offers">{#each offered as f (f.id)}<Button onclick={() => (location.hash = startFor(f.id, looking.ticked))}>{f.label}</Button>{/each}</div>{/if}
      <Button kind="quiet" onclick={() => (looking.ticked = [])}>{t("Choose nobody")}</Button>
    </div>
  {/if}

  {#if filter === "left" && view.fine.length}
    <Section id="fine" title={t("Accounts you said are fine")}>
      <ul class="fine">
        {#each view.fine as f (f.account)}
          <li>
            <p><a href={to("person", f.person)}>{f.name}</a> · {f.system}<span class="quiet">{f.words}</span></p>
            <Button disabled={busy} onclick={() => notFine(f.account)}>{t("Check it again")}</Button>
          </li>
        {/each}
      </ul>
    </Section>
  {/if}
{/if}

<style>
  .quiet,.note{color:var(--text-2);font-size:14px}
  .note{font-size:15px}
  .plain{margin:0;padding:0;list-style:none}
  .main{display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px}
  .tools{display:flex;flex-direction:column;gap:14px}
  .buttons{display:flex;flex-wrap:wrap;gap:10px}
  .chips,.narrow{display:flex;flex-wrap:wrap;align-items:center;gap:8px}
  .narrow{gap:12px}
  .narrow input[type=search]{flex:1 1 260px;max-width:420px}
  .narrow select{width:auto;max-width:100%}
  .check{display:flex;align-items:center;gap:8px;min-height:44px;font-size:15px}
  .scroll{overflow-x:auto;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  table{width:100%;border-collapse:collapse;font-size:15px}
  th,td{padding:14px 18px;border-bottom:1px solid var(--border);text-align:left;vertical-align:top}
  tbody tr:last-child > *{border-bottom:0}
  thead th{color:var(--text-2);font-size:14px;font-weight:500;white-space:nowrap}
  th:first-child{position:sticky;left:0;min-width:240px;background:var(--surface)}
  tbody th{font-weight:400}
  .tick{display:flex;align-items:center;gap:12px}
  .tick input{flex:none}
  .bar{position:sticky;bottom:16px;z-index:2;display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px;padding:12px 18px;border:1px solid var(--border-strong);border-radius:16px;background:var(--surface-2)}
  .offers{display:flex;flex-wrap:wrap;gap:8px 16px}
  .bar p:first-child{margin-right:auto;font-weight:600}
  tbody th > a,.tick > a{display:block;font-weight:600;overflow-wrap:anywhere}
  tbody th > .quiet{display:block;overflow-wrap:anywhere}
  a{color:var(--text);text-underline-offset:3px}
  td{min-width:160px}
  .why,.state{display:flex;align-items:center;gap:8px}
  .why{margin-top:8px;font-size:14px}
  .do{display:flex;flex-wrap:wrap;gap:8px;margin-top:12px}
  .cell{display:flex;flex-direction:column;gap:2px}
  .cell + .cell{margin-top:12px}
  .more{display:flex;flex-wrap:wrap;align-items:center;gap:12px 20px}
  .fine{display:flex;flex-direction:column;margin:0;padding:0;list-style:none}
  .fine li{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 20px;padding:12px 0;border-bottom:1px solid var(--border)}
  .fine .quiet{display:block}
  @media (max-width:640px){
    .bar{bottom:88px}
    .offers{order:1;flex:1 0 100%;flex-wrap:nowrap;gap:8px;overflow-x:auto;scrollbar-width:none;white-space:nowrap}
    .chips{flex-wrap:nowrap;margin:0 -16px;padding:2px 16px;overflow-x:auto;scrollbar-width:none}
    .scroll{overflow:visible;border:0;background:none}
    thead{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
    table,tbody,tr,th,td{display:block}
    tr{margin-bottom:12px;padding:16px 18px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
    th,td{padding:0;border:0}
    th:first-child{position:static;min-width:0;background:none}
    td{margin-top:12px}
    td.none{display:none}
    td::before{content:attr(data-system);display:block;color:var(--text-2);font-size:14px}
  }
</style>
