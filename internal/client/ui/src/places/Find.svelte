<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { doing as now, farWords, shortWords } from "../lib/doing.svelte";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, ask, finding, keep } from "../lib/store.svelte";
  import type { FindGroup, FindResult, IndexView } from "../lib/types";
  import { names, when } from "../lib/when";
  import { keeps, manages } from "../lib/target.svelte";
  import ActionRows from "../parts/ActionRows.svelte";
  import Button from "../parts/Button.svelte";
  import Card from "../parts/Card.svelte";
  import Chip from "../parts/Chip.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Rows from "../parts/Rows.svelte";
  import SearchField from "../parts/SearchField.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Section from "../parts/Section.svelte";
  import { matching } from "./actions";
  import { once } from "./tasks";
  import { asksCheckUp } from "./checkup";
  import Wait from "../parts/Wait.svelte";

  const EACH = 10; // of each kind in Everything
  const ONE = 50; // with one kind chosen

  let text = $state(finding.text);
  let error = $state("");
  const none = $derived(answers().connections?.length === 0);
  const size = (g: FindGroup) => g.items.length + (g.more || 0);
  const groups = $derived(finding.all?.groups || []);
  // Tasks and actions are searched here, among the lists the app already has.
  const DO = "actions"; // the chip of things to do
  const FEW = 6;
  const todo = $derived(matching(once(answers().tasks || []), answers().actions || [], finding.text));
  const doing = $derived(finding.chip === DO);
  const things = $derived(groups.reduce((n, g) => n + size(g), 0));
  const total = $derived(things + todo.found.length);
  const shown = $derived(
    finding.chip ? groups.filter((g) => g.key === finding.chip).map((g) => (finding.one?.key === g.key ? finding.one : g)) : groups,
  );

  // Where each system's list stands.
  const systems = $derived(answers().index?.systems || []);
  const inState = (state: string) => systems.filter((s) => s.state === state).map((s) => s.system);
  const waiting = $derived(inState("waiting"));
  const first = $derived(systems.filter((s) => s.state === "waiting" || (s.state === "refreshing" && !s.last)).map((s) => s.system));
  const failed = $derived(inState("failed"));
  const unsupported = $derived(inState("unsupported"));
  const short = $derived(systems.filter((s) => s.short && s.state !== "off").map((s) => s.system));
  // The oldest list says how old the answers can be.
  const refreshed = $derived(systems.filter((s) => s.state !== "off" && s.last).map((s) => s.last!).sort()[0]);

  async function look(q: string) {
    finding.asked = q;
    error = "";
    if (!q) return;
    try {
      const got = await get<FindResult>(`/api/find?limit=${EACH}&q=${encodeURIComponent(q)}`);
      if (finding.asked !== q) return;
      finding.all = got;
      const chosen = got.groups?.find((g) => g.key === finding.chip);
      if (chosen) lookIn(chosen);
      else if (finding.chip !== DO) finding.chip = "";
    } catch (e) {
      if (finding.asked !== q) return;
      finding.all = finding.one = null;
      error = (e as Error).message;
    }
  }
  /** lookIn asks for more of one kind than Everything shows. */
  async function lookIn(group: FindGroup) {
    if (!group.more) {
      finding.one = null;
      return;
    }
    const q = finding.asked;
    try {
      const got = await get<FindResult>(`/api/find?limit=${ONE}&kinds=${encodeURIComponent(group.kind)}&q=${encodeURIComponent(q)}`);
      if (finding.asked === q && finding.chip === group.key) finding.one = got.groups?.find((g) => g.key === group.key) || null;
    } catch (e) {
      if (finding.asked === q) error = (e as Error).message;
    }
  }
  function pick(group?: FindGroup) {
    finding.chip = group?.key || "";
    finding.one = null;
    if (group) lookIn(group);
  }

  let timer: ReturnType<typeof setTimeout>;
  function search(q: string) {
    clearTimeout(timer);
    if (q) finding.system = finding.kind = finding.label = "";
    if (q !== finding.text) finding.chip = "";
    if (!q) finding.all = finding.one = null;
    error = "";
    finding.text = q;
    finding.asked = "";
  }
  const soon = (q: string) => {
    clearTimeout(timer);
    timer = setTimeout(() => q !== finding.text && search(q), 200);
  };
  // The search changes from outside too: in "Find or do", or with a link. Coming back from a page finds
  // its results still here, and asks for nothing.
  $effect(() => {
    const q = finding.text;
    if (q === finding.asked) return;
    untrack(() => {
      if (text.trim() !== q) text = q;
      look(q);
    });
  });

  // While a list is being made, ask how far it is, and search again once it is there.
  let asking = $state(false); // "look now" was pressed, and no list has moved yet
  let problem = $state("");
  // The lists being read now, whoever asked for them, each with how far it is.
  const reading = $derived((now.view?.now || []).filter((w) => w.kind === "list"));
  const busy = $derived(asking || first.length > 0 || systems.some((s) => s.state === "refreshing"));
  $effect(() => {
    if (!busy) return;
    const every = setInterval(() => ask("index", "/api/index").catch(() => {}), 3000);
    return () => {
      clearInterval(every);
      if (here) untrack(() => (finding.asked = ""));
    };
  });
  let patience: ReturnType<typeof setTimeout>;
  $effect(() => {
    if (systems.some((s) => s.state === "refreshing")) asking = false;
  });
  async function refresh() {
    problem = "";
    asking = true;
    clearTimeout(patience);
    patience = setTimeout(() => (asking = false), 15000);
    try {
      keep({ index: await post<IndexView>("/api/index/refresh") });
    } catch (e) {
      asking = false;
      problem = (e as Error).message;
    }
  }

  let here = true;
  onMount(() => {
    ask("connections", "/api/connections").catch(() => {});
    ask("index", "/api/index").catch(() => {});
    ask("tasks", "/api/tasks").catch(() => {});
    ask("actions", "/api/actions").catch(() => {});
    return () => {
      here = false;
      clearTimeout(timer);
      clearTimeout(patience);
    };
  });

  // Browsing lists one system's things, without a search.
  let browsed = $state.raw<FindResult | null>(null);
  const browsing = $derived(!!finding.system && !finding.text);
  const listed = $derived((browsed?.groups || []).filter((g) => !finding.label || g.label === finding.label));
  $effect(() => {
    const system = finding.system;
    const kind = finding.kind;
    browsed = null;
    if (!system) return;
    untrack(async () => {
      try {
        const kinds = kind ? `&kinds=${encodeURIComponent(kind)}` : "";
        const got = await get<FindResult>(`/api/find?limit=${ONE}&system=${encodeURIComponent(system)}${kinds}`);
        if (finding.system === system && finding.kind === kind) browsed = got;
      } catch (e) {
        error = (e as Error).message;
      }
    });
  });
  const everything = () => {
    finding.system = finding.kind = finding.label = "";
  };

  const title = (g: FindGroup) => (g.systems?.length === 1 ? t("{label} in {system}", { label: g.label, system: g.systems[0] }) : g.label);
</script>

{#snippet toDo()}
  {#if keeps() && asksCheckUp(finding.text) && !finding.chip}
    <Section id="check-up" title={t("Check-up")}>
      <p><a href="#checkups">{t("See what to fix on a website or in a system")}</a></p>
    </Section>
  {/if}
  {#if todo.found.length && (!finding.chip || doing)}
    <Section id="things-to-do" title={t("Things you can do")}>
      <ActionRows items={doing ? todo.found : todo.found.slice(0, FEW)} systems />
      {#if !doing && todo.found.length > FEW}
        <div><Button onclick={() => (finding.chip = DO)}>{t("Show all {n}", { n: todo.found.length })}</Button></div>
      {/if}
    </Section>
  {/if}
{/snippet}

<PageHeader title={t("Find")} line={t("Looks in all your systems at once. The search runs on this computer.")} />
<div class="search">
  <SearchField bind:value={text} onsearch={search} oninput={soon}
    count={finding.text && finding.all ? tn(total, "{n} found", "{n} found") : undefined} />
  {#if groups.length + Number(todo.found.length > 0) > 1}
    <div class="chips" role="group" aria-label={t("Show")}>
      <Chip label={`${t("Everything")} · ${total}`} on={!finding.chip} onclick={() => pick()} />
      {#if todo.found.length}<Chip label={`${t("Things you can do")} · ${todo.found.length}`} on={doing} onclick={() => ((finding.chip = DO), (finding.one = null))} />{/if}
      {#each groups as group (group.key)}
        <Chip label={`${group.label} · ${size(group)}`} on={finding.chip === group.key} onclick={() => pick(group)} />
      {/each}
    </div>
  {/if}
</div>

<Wait on={!!finding.text && !finding.all && !error} what={t("Looking for “{text}” in your systems", { text: finding.text })} kinds={["search"]} />
{#if error}<ErrorBox text={error} />{/if}

{#if none}
  <Empty icon="plug" title={t("No system to look in yet")}>
    {t("Add a system first. incentru then keeps a list of the people and things in it, so you can find them here.")}
    {#snippet buttons()}{#if manages()}<Button kind="primary" href="#connect">{t("Add a system")}</Button>{/if}{/snippet}
  </Empty>
{:else}
  {#if browsing}
    <div class="browse">
      <h2>{finding.label ? t("{label} in {system}", { label: finding.label, system: finding.system }) : t("Everything in {system}", { system: finding.system })}</h2>
      <Button onclick={everything}>{t("Back to everything")}</Button>
    </div>
    {#each listed as group (group.key)}
      {#if finding.label}
        <Rows items={group.items} count={size(group)} />
      {:else}
        <Section id={`kind-${listed.indexOf(group)}`} title={title(group)}>
          <Rows items={group.items} count={size(group)} />
        </Section>
      {/if}
    {:else}
      {#if browsed}<p class="note">{t("Nothing is listed here yet.")}</p>{/if}
    {/each}
    {#if listed.length}
      {@const src = { find: { q: "", systems: [finding.system], kinds: finding.label ? listed.map((g) => g.kind) : [] } }}
      {#key JSON.stringify(src)}<SaveCopy source={src} label={t("Save these results without names")} />{/key}
    {/if}
  {:else if finding.text && (finding.all || todo.found.length)}
    {#if todo.titled}{@render toDo()}{/if}
    {#each shown as group (group.key)}
      <Section id={`kind-${groups.indexOf(group)}`} title={title(group)}>
        <Rows items={group.items} count={finding.chip ? size(group) : group.items.length} systems={(group.systems?.length || 0) > 1} />
        {#if !finding.chip && group.more}
          <div><Button onclick={() => pick(group)}>{t("Show all {n}", { n: size(group) })}</Button></div>
        {/if}
      </Section>
    {:else}
      {#if finding.all && !todo.found.length}<p class="note">{t("Nothing found for “{text}”.", { text: finding.asked || finding.text })}</p>{/if}
    {/each}
    {#if !todo.titled}{@render toDo()}{/if}
    {#if things && !doing}
      {@const src = { find: { q: finding.asked, kinds: finding.chip ? shown.map((g) => g.kind) : [] } }}
      {#key JSON.stringify(src)}<SaveCopy source={src} label={t("Save these results without names")} />{/key}
    {/if}
  {:else if !finding.text && !first.length}
    <Empty icon="find" title={t("Find anyone or anything")}>
      {t("Type a name, an email address or a few words from a title, such as an order, a page, a file or a ticket. Or what you want to do, such as “refund”.")}
    </Empty>
  {/if}

  {#if first.length}
    <Card title={t("incentru is still listing what is in {systems}", { systems: names(first) })}>
      <p>{waiting.length && !asking
        ? t("Until that is done, what is there can't be found here.")
        : t("This can take a few minutes. What it finds shows up here by itself.")}</p>
      {#each reading as w (w.id)}<p class="far">{[shortWords(w), farWords(w)].filter(Boolean).join(" · ")}</p>{/each}
      {#snippet buttons()}
        {#if waiting.length && !asking}<Button kind="primary" onclick={refresh}>{t("Look through them now")}</Button>{/if}
      {/snippet}
    </Card>
  {/if}
  {#each failed as system (system)}
    <p class="note">{t("{system} could not be looked through, so what is here may be old.", { system })} <a href={to("connections", system)}>{t("See what is wrong")}</a></p>
  {/each}
  {#each short as system (system)}
    <p class="note">{t("{system} gave only a part of its list, so not everything is found here.", { system })} <a href={to("connections", system)}>{t("See what to do")}</a></p>
  {/each}
  {#if unsupported.length}<p class="note">{t("incentru can't look inside {systems} yet.", { systems: names(unsupported) })}</p>{/if}
  {#if problem}<ErrorBox text={problem} />{/if}

  {#if refreshed}
    <div class="foot">
      <p>{t("incentru keeps a list of names and titles from your systems, encrypted on this computer, so search is instant.")}
        {t("Refreshed {when}.", { when: when(refreshed) })} <a href="#systems">{t("Choose what is kept")}</a></p>
      <Button disabled={busy} onclick={refresh}>{busy ? t("Refreshing…") : t("Refresh now")}</Button>
      <Wait on={busy && !first.length} what={t("Reading the lists of your systems again")} kinds={["list"]} />
    </div>
  {/if}
{/if}

<style>
  .search{display:flex;flex-direction:column;gap:10px}
  .chips{display:flex;flex-wrap:wrap;gap:6px}
  .note,.foot,.far{color:var(--t2)}
  .far{font-variant-numeric:tabular-nums}
  .note a,.foot a{color:var(--t1)}
  .browse{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px 12px}
  .foot{display:flex;flex-wrap:wrap;align-items:center;gap:6px 14px;font-size:var(--f-2)}
  .foot p{flex:0 1 80ch}
  @media (max-width:640px){
    .chips{flex-wrap:nowrap;margin:0 -12px;padding:2px 12px;overflow-x:auto;scrollbar-width:none}
  }
</style>
