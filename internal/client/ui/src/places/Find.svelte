<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import { api, ApiError, get, post } from "../lib/api";
  import { doing as now, farWords, hour, shortWords } from "../lib/doing.svelte";
  import { locale, t, tn } from "../lib/i18n";
  import { belongs, type Hit, idOf, local, marked, offWords, pageOfItem, rowOf, several, step } from "../lib/palette";
  import { setGroup, setPicked } from "../lib/picked";
  import { to } from "../lib/router";
  import { answers, app, ask, finding, keep, leaveFind, looking, openSide, setPaused, toast } from "../lib/store.svelte";
  import { keeps, manages, mayOpen } from "../lib/target.svelte";
  import { flipTheme } from "../lib/theme.svelte";
  import { number } from "../lib/things";
  import type { FindAsk, FindItem, FindResult, FindStart as Start, IndexView, RoutineSummary } from "../lib/types";
  import { lookForUpdates, runIsShown, updateEverything } from "../lib/updateall.svelte";
  import { names, when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import Card from "../parts/Card.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import FindNames from "../parts/FindNames.svelte";
  import FindNone from "../parts/FindNone.svelte";
  import FindPane from "../parts/FindPane.svelte";
  import FindStart from "../parts/FindStart.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Slab from "../parts/Slab.svelte";
  import Wait from "../parts/Wait.svelte";
  import { plain } from "./actions";
  import { MAX_PEOPLE } from "./access";

  /**
   * Find, over the page the person was on. The field keeps the focus: the arrows choose a row, Enter
   * opens it, Ctrl+Enter ticks a person and Escape goes back. What is chosen stands beside the list.
   */
  const STEP = 40; // rows asked for at once
  const PAUSE = 60; // between two letters of somebody typing
  const SOON = 1500; // before asking again while a list is being taken in
  const STILL = 900; // before other systems are asked for what was typed
  const FEW = 4; // of the things over a list of people
  const FEWER = 3; // of what can be done, and of the pages

  let field = $state<HTMLInputElement>();
  let list = $state<HTMLElement>();
  let error = $state("");
  let routines = $state.raw<RoutineSummary[]>([]);
  let pasted = $state.raw<string[]>([]);
  const q = $derived(finding.text.trim());
  const res = $derived(q ? finding.all : null);

  // What was found, a part for each kind.
  const groups = $derived(res?.groups || []);
  const people = $derived(groups.find((g) => g.kind === "person"));
  const things = $derived(groups.filter((g) => g.kind !== "person"));
  const rows = $derived(res ? finding.rows : []);
  const total = $derived(res?.total ?? groups.reduce((n, g) => n + g.items.length + (g.more || 0), 0));
  const inAll = $derived(people ? people.items.length + (people.more || 0) : total);
  const above = $derived<FindItem[]>(people && !res?.closest ? things.flatMap((g) => g.items.slice(0, FEW)).slice(0, FEW) : []);
  const shown = $derived([...above, ...rows]);
  // The task the search asks for, and for whom.
  const asked = $derived(res?.tasks?.[0]);
  const forWhom = $derived(asked?.input && asked.for?.some((i) => i.kind === "person") ? { id: asked.id, title: asked.title } : undefined);
  // A word that names a task and nobody is not somebody's name.
  const pieces = $derived(!res || res.closest ? [] : (res.conditions || []).filter((c) => c.what !== "name" || total > 0 || !asked));
  let allDoes = $state(false);
  // Words understood as a department or a state ask for people, not for the tasks that have them
  // in their titles; a title that has all of the search still counts.
  const facts = $derived(!!res?.conditions?.some((c) => c.what !== "name" && c.what !== "task"));
  const here = $derived.by(() => {
    const all = local({ ...answers(), routines }, q);
    const whole = (h: Hit) => !facts || plain(h.title).includes(plain(q));
    return { does: all.does.filter(whole), goes: all.goes.filter(whole) };
  });
  const does = $derived<Hit[]>([
    ...(res?.tasks || []).map((k): Hit => ({ id: "task:" + k.id, title: k.title, slab: "run", href: to("task", k.id), side: { kind: "task", id: k.id, title: k.title } })),
    ...here.does.filter((h) => !res?.tasks?.some((k) => "task:" + k.id === h.id)),
  ]);
  const doesShown = $derived(allDoes ? does : does.slice(0, FEWER));
  const goes = $derived(here.goes.slice(0, FEWER));
  const nothing = $derived(!!res && !total && !does.length && !goes.length);
  const noItems = $derived(!!res && !total);

  // The rows in the order they stand, for the keys.
  const ids = $derived([...above.map(idOf), ...doesShown.filter((h) => !h.off).map((h) => h.id), ...goes.map((h) => h.id), ...rows.map(idOf)]);
  const chosen = $derived(ids.includes(finding.chosen) ? finding.chosen : best());
  function best(): string {
    const first = res?.rows?.[0] || shown[0];
    const id = first && !res?.closest ? idOf(first) : "";
    return ids.includes(id) ? id : ids[0] || "";
  }
  const item = $derived(shown.find((i) => idOf(i) === chosen));
  const hit = $derived(item ? undefined : [...does, ...goes].find((h) => h.id === chosen));

  let timer: ReturnType<typeof setTimeout>;
  let later: ReturnType<typeof setTimeout>;
  let going: AbortController | undefined;
  async function look(want: string) {
    clearTimeout(later);
    going?.abort();
    const mine = (going = new AbortController());
    finding.asked = want;
    try {
      const got = await api<FindResult>("GET", `/api/find?limit=${STEP}&q=${encodeURIComponent(want)}`, undefined, false, mine.signal);
      if (mine.signal.aborted) return;
      error = "";
      const all = got.groups || [];
      if (got.behind) later = setTimeout(anew, SOON);
      finding.all = got;
      finding.rows = all.find((g) => g.kind === "person")?.items || got.rows || all.flatMap((g) => g.items);
      const early = entered;
      entered = "";
      if (early) void tick().then(() => open(chosen));
      else soonAsk(want);
    } catch (e) {
      if (mine.signal.aborted) return;
      finding.all = null;
      error = (e as Error).message;
    }
  }
  /** anew looks again for the same, unless the person has gone further down the list. */
  function anew() {
    if (alive && finding.asked && rows.length <= STEP) void look(finding.asked);
  }
  // The text changes by typing, by a piece taken out, and from outside, with a link.
  $effect(() => {
    const want = q;
    if (want === finding.asked) return;
    untrack(() => {
      clearTimeout(timer);
      stopAsking();
      allDoes = false;
      entered = "";
      if (!want) {
        going?.abort();
        finding.asked = "";
        finding.all = null;
        finding.rows = [];
        error = "";
      } else timer = setTimeout(() => look(want), PAUSE);
    });
  });
  /** write puts a search in the field, as if it was typed. */
  function write(text: string) {
    finding.text = text;
    finding.chosen = "";
    pasted = [];
    field?.focus({ preventScroll: true });
    window.scrollTo(0, 0);
  }
  function typed() {
    finding.chosen = "";
    pasted = [];
  }

  // The rows after the first ones come as the end of the list comes into sight.
  let end = $state<HTMLElement>();
  let more = false;
  async function goOn() {
    if (more || !res || res.closest || rows.length >= inAll) return;
    more = true;
    const want = finding.asked;
    try {
      const got = await get<FindResult>(`/api/find?limit=${STEP}&from=${rows.length}&q=${encodeURIComponent(want)}`);
      if (finding.asked === want && finding.all === res) {
        const next = (people ? got.groups?.find((g) => g.kind === "person")?.items : got.rows) || [];
        const there = new Set(finding.rows.map(idOf));
        const fresh = next.filter((i) => !there.has(idOf(i)));
        if (fresh.length) finding.rows = [...finding.rows, ...fresh];
      }
    } catch {
      /* the next time the end comes into sight */
    }
    more = false;
  }
  $effect(() => {
    if (!end || !("IntersectionObserver" in window)) return;
    void rows.length;
    const seen = new IntersectionObserver((e) => e.some((x) => x.isIntersecting) && void goOn(), { rootMargin: "400px" });
    seen.observe(end);
    return () => seen.disconnect();
  });

  // When nothing on this computer fits a name, the systems themselves are asked for it.
  let asks = $state.raw<FindAsk | null>(null);
  let askSoon = $state(false);
  let askProblem = $state("");
  let askTimer: ReturnType<typeof setTimeout>;
  let askOf = "";
  // A search for a department or a state is about what the lists say, which no system answers by name.
  const nameOf = (r: FindResult, want: string): string => {
    const c = (r.conditions || []).filter((x) => x.what !== "task" && x.what !== "kind");
    if (c.some((x) => x.what !== "name")) return "";
    return (c.length === 1 && c[0].from) || (r.conditions || []).find((x) => x.what === "task")?.without || want;
  };
  const canAsk = $derived(res && noItems && res.lists && [...nameOf(res, finding.asked)].length > 1 ? nameOf(res, finding.asked) : "");
  function soonAsk(want: string) {
    if (!canAsk || !nothing || askOf === want) return;
    askSoon = true;
    clearTimeout(askTimer);
    askTimer = setTimeout(() => askThem(want, canAsk), STILL);
  }
  function stopAsking() {
    clearTimeout(askTimer);
    if (asks && !asks.done) void post(`/api/find/ask/${asks.id}/stop`).catch(() => {});
    asks = null;
    askSoon = false;
    askProblem = askOf = "";
  }
  async function askThem(want: string, name: string) {
    askOf = want;
    askSoon = true;
    askProblem = "";
    const mine = () => alive && askOf === want && finding.asked === want;
    try {
      let got = await post<FindAsk>("/api/find/ask", { q: name });
      while (mine()) {
        const before = asks?.new || 0;
        asks = got;
        askSoon = false;
        if (got.new > before) void look(want); // it is in the lists from now on
        if (got.done) return;
        got = await get<FindAsk>(`/api/find/ask/${got.id}?after=${encodeURIComponent(got.revision)}`);
      }
      if (!got.done) void post(`/api/find/ask/${got.id}/stop`).catch(() => {});
    } catch (e) {
      if (!mine()) return;
      askSoon = false;
      // An older incentru on a server can't ask.
      if ((e as ApiError).status !== 404) askProblem = (e as Error).message;
    }
  }

  // Where each system's list stands.
  const systems = $derived((answers().index?.systems || []).filter((s) => s.state !== "off"));
  const first = $derived(systems.filter((s) => s.state === "waiting" || (s.state === "refreshing" && !s.last)).map((s) => s.system));
  const short = $derived(systems.filter((s) => s.short).map((s) => s.system));
  const unread = $derived(systems.filter((s) => s.state === "waiting"));
  const reading = $derived((now.view?.now || []).filter((w) => w.kind === "list"));
  const oldest = $derived(systems.filter((s) => s.last).map((s) => s.last!).sort()[0]);
  const held = $derived(systems.reduce((n, s) => n + s.people + (s.groups || 0) + s.things, 0));
  let pressed = $state(false); // asked to read the lists again, and none has moved yet
  const busy = $derived(pressed || first.length > 0 || systems.some((s) => s.state === "refreshing"));
  let patience: ReturnType<typeof setTimeout>;
  $effect(() => {
    if (systems.some((s) => s.state === "refreshing")) pressed = false;
  });
  $effect(() => {
    if (!busy) return;
    const every = setInterval(() => ask("index", "/api/index").catch(() => {}), 3000);
    return () => {
      clearInterval(every);
      if (alive) untrack(() => {
        void begin();
        anew();
      });
    };
  });
  async function refresh() {
    pressed = true;
    clearTimeout(patience);
    patience = setTimeout(() => (pressed = false), 15000);
    try {
      keep({ index: await post<IndexView>("/api/index/refresh") });
    } catch (e) {
      pressed = false;
      toast((e as Error).message, true);
    }
  }

  // An older incentru on a server has no start: what the lists hold then says what is there.
  let startGone = $state(false);
  let startLater: ReturnType<typeof setTimeout>;
  const begin = () => get<Start>("/api/find/start").then((s) => {
    finding.start = { ...s, systems: s.systems || [], looks: s.looks || [], opened: s.opened || [], requests: s.requests || [] };
    clearTimeout(startLater);
    if (s.behind && alive) startLater = setTimeout(begin, SOON);
  }, () => (startGone = true));

  let alive = true;
  onMount(() => {
    field?.focus({ preventScroll: true });
    if (finding.chosen) void tick().then(inSight);
    void begin();
    for (const part of ["connections", "index", "tasks", "actions", "connectors"] as const) ask(part, `/api/${part}`).catch(() => {});
    void lookForUpdates();
    get<RoutineSummary[] | null>("/api/routines").then((r) => (routines = r || []), () => {});
    return () => {
      alive = false;
      going?.abort();
      if (!finding.all) finding.asked = "";
      stopAsking();
      clearTimeout(timer);
      clearTimeout(patience);
      clearTimeout(later);
      clearTimeout(startLater);
    };
  });

  // The people ticked, for one task or a copy.
  const ticked = $derived(new Set(finding.ticked.map((i) => i.id)));
  function flip(i: FindItem) {
    finding.ticked = ticked.has(i.id) ? finding.ticked.filter((x) => x.id !== i.id) : [...finding.ticked, i];
  }
  const many = $derived(!!forWhom && finding.ticked.length <= MAX_PEOPLE && (finding.ticked.length === 1 || !!answers().tasks?.find((k) => k.id === forWhom.id)?.many));
  function goWith(chosenPeople: FindItem[]) {
    looking.clear();
    looking.ticked = chosenPeople.map(rowOf);
    finding.ticked = [];
    location.hash = "#people";
  }
  function doIt() {
    const all = finding.ticked;
    if (!forWhom || !many) return goWith(all);
    if (all.length === 1) setPicked(forWhom.id, all[0]);
    else setGroup(forWhom.id, all.map((i) => ({ item: i })));
    finding.ticked = [];
    location.hash = to("task", forWhom.id);
  }

  let entered: "" | "open" = ""; // Enter came before what was found
  /** open goes to a row's page, or starts what the search asks for with the person chosen. */
  function open(id: string) {
    const i = shown.find((x) => idOf(x) === id);
    if (i) {
      finding.chosen = id;
      if (forWhom && i.kind === "person") {
        setPicked(forWhom.id, i);
        location.hash = to("task", forWhom.id);
      } else location.hash = pageOfItem(i);
      return;
    }
    const h = [...does, ...goes].find((x) => x.id === id);
    if (h && !h.off) take(h);
  }
  function take(h: Hit) {
    if (h.act === "theme") flipTheme();
    else if (h.act === "update") {
      void updateEverything();
      if (!runIsShown()) location.hash = "#settings/update"; // where it says how far it is
    } else if (h.act) setPaused(h.act === "pause").catch((e: Error) => toast(e.message, true));
    else if (h.href) location.hash = h.href;
  }
  const NARROW = "(max-width:640px)";
  /** choose shows a row beside the list; on a phone it opens over it. */
  function choose(i: FindItem) {
    finding.chosen = idOf(i);
    field?.focus({ preventScroll: true });
    if (window.matchMedia?.(NARROW).matches) openSide({ kind: i.kind === "person" ? "person" : "thing", id: i.kind === "person" ? i.id : i.ref || "", title: i.title });
  }
  const inSight = () => list?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest" });
  function keys(e: KeyboardEvent) {
    if (e.isComposing || pasted.length) return;
    if (e.key === "Enter") {
      e.preventDefault();
      if (finding.asked !== q || (q && !res && !error)) entered = "open"; // a row found for the letters before is no answer
      else if ((e.ctrlKey || e.metaKey) && item?.kind === "person") flip(item);
      else if (chosen) open(chosen);
    } else if ((e.key === "ArrowDown" || e.key === "ArrowUp" || ((e.key === "Home" || e.key === "End") && e.ctrlKey)) && !e.shiftKey && !e.altKey && ids.length) {
      e.preventDefault();
      finding.chosen = step(ids, chosen, e.key);
      if (e.key === "ArrowDown" && ids.indexOf(finding.chosen) > ids.length - 5) void goOn();
      void tick().then(inSight);
    }
  }
  function escape(e: KeyboardEvent) {
    if (e.key !== "Escape" || e.defaultPrevented || e.isComposing || document.querySelector("dialog[open]")) return;
    e.preventDefault();
    leaveFind();
  }
  function paste(e: ClipboardEvent) {
    const all = several(e.clipboardData?.getData("text/plain") || "");
    if (!all.length) return;
    e.preventDefault();
    finding.text = "";
    pasted = all;
  }

  const n = (x: number) => x.toLocaleString(locale());
  const rowId = (id: string) => "row-" + id.replace(/[^\w-]/g, (c) => "_" + c.codePointAt(0)!.toString(16));
  const called = $derived((res?.conditions || []).filter((c) => c.what === "name").map((c) => c.value).join(" "));
  const countWords = $derived(
    !res || !total ? "" : people && !things.length ? tn(total, "{count} person", "{count} people", { count: n(total) }) : things.length === 1 && !people ? `${n(total)} ${things[0].label.toLocaleLowerCase(locale())}` : t("{n} found", { n: n(total) }),
  );
  const oneName = $derived(!!called && !!people && inAll > 1 && !res?.closest && rows.length >= inAll && new Set(rows.map((r) => plain(r.title))).size === 1);
  const peopleHead = $derived(
    forWhom ? t("For whom? Choose one, or tick several.") : oneName ? tn(inAll, "{count} person has this name", "{count} people have this name", { count: n(inAll) }) : above.length || does.length || goes.length ? t("People") : "",
  );
  const thingsHead = $derived(things.length === 1 ? things[0].label : t("Groups and things"));

  // A screen reader hears how many were found once the person stops typing, and not at each letter.
  let heard = $state("");
  const says = $derived(!res || finding.asked !== q ? "" : asks || askSoon ? "" : countWords ? countWords : does.length + goes.length ? tn(does.length + goes.length, "{n} found", "{n} found") : t("Nothing found for “{text}”.", { text: q }));
  $effect(() => {
    const now = says;
    const later = setTimeout(() => (heard = now), 600);
    return () => clearTimeout(later);
  });
  const askWords = $derived(asks?.systems.every((s) => s.state === "found" || s.state === "none") ? t("Nothing by that name in any system.") : t("Nothing by that name in the systems that answered."));
  const askSays = $derived(asks?.done ? (asks.new ? tn(asks.new, "{n} found", "{n} found") : askWords) : askSoon || asks ? t("Not in the list. incentru asks the systems themselves.") : "");
  const none = $derived(answers().connections?.length === 0);
</script>

<svelte:window onkeydown={escape} />

{#snippet thingRow(i: FindItem)}
  {@const id = idOf(i)}
  <!-- The field takes the keys. -->
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_interactive_supports_focus -->
  <div class={["row", "thing", id === chosen && "on"]} role="row" id={rowId(id)} aria-selected={id === chosen} onclick={() => choose(i)} ondblclick={() => open(id)}>
    <span class="cell" role="gridcell">
      <span class="title">{#each marked(i.title, called || q) as p, x (x)}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}</span>
      <span class="soft">{[i.label, i.system, number(i)].filter(Boolean).join(" · ")}</span>
      {#if i.new?.length}<span class="new">{t("New")}</span>{/if}
      <span class="end">{#if i.state}<Dot state={i.open === undefined ? "none" : i.open ? "warn" : "ok"} />{i.state}{:else}{when(i.updated)}{/if}</span>
    </span>
  </div>
{/snippet}

{#snippet hitRow(h: Hit)}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_interactive_supports_focus -->
  <div class={["row", "thing", h.id === chosen && "on", h.off && "off"]} role="row" id={rowId(h.id)} aria-selected={h.id === chosen} aria-disabled={h.off || undefined} onclick={() => { if (!h.off) { finding.chosen = h.id; take(h); } }}>
    <span class="cell" role="gridcell">
      <span class="tiny"><Slab state={h.slab} /></span><span class="title">{h.title}</span>{#if h.detail}<span class="soft">{h.detail}</span>{/if}{#if h.state}<span class="end">{h.state}</span>{/if}
    </span>
  </div>
{/snippet}

{#snippet headRow(id: string, text: string)}
  <div role="row"><span role="columnheader" class="head" {id}>{text}</span></div>
{/snippet}

<h1 class="sr" id="title" tabindex="-1">{t("Find")}</h1>
<div class="bar">
  <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M7 12A5 5 0 1 0 7 2a5 5 0 0 0 0 10zM10.8 10.8 14 14" /></svg>
  <input id="find" bind:this={field} bind:value={finding.text} oninput={typed} onkeydown={keys} onpaste={paste} type="text" role="combobox" aria-label={t("Find or do")}
    aria-expanded={ids.length > 0} aria-controls="found" aria-haspopup="grid" aria-autocomplete="list" aria-activedescendant={chosen ? rowId(chosen) : undefined}
    placeholder={t("A name, a group, a ticket, or what you want to do")} autocomplete="off" autocapitalize="off" spellcheck="false" enterkeyhint="search" />
  {#if finding.text || pasted.length}<Button kind="quiet" size="small" onclick={() => write("")}>{t("Clear")}</Button>{/if}
  <button type="button" class="esc" onclick={leaveFind}><span class="wide"><kbd>{t("Esc")}</kbd> {t("goes back")}</span><span class="thin">{t("Back")}</span></button>
</div>
<p class="sr" role="status">{heard}</p>
<p class="sr" role="status">{askSays}</p>

{#if res && (pieces.length || countWords)}
  <div class="strip">
    {#if pieces.length}
      <span class="soft" id="understood">{t("incentru understood")}</span>
      <ul aria-labelledby="understood">
        {#each pieces as c, i (i + c.what + c.value)}
          <li><button type="button" class="piece" aria-label={t("Take out {what}", { what: c.value })} title={t("Take out {what}", { what: c.value })} onclick={() => write(c.without)}>
            {#if c.what === "name"}<span class="soft">{t("Called")}</span>{:else if c.label}<span class="soft">{c.label}</span>{/if}{c.value}
            <svg viewBox="0 0 10 10" aria-hidden="true"><path d="M1.5 1.5l7 7M8.5 1.5l-7 7" /></svg></button></li>
        {/each}
      </ul>
    {/if}
    <span class="count">{countWords}</span>
  </div>
{/if}
{#if res?.narrow?.length}
  <div class="strip narrow">
    <span class="soft" id="narrow">{t("Narrow to")}</span>
    <ul aria-labelledby="narrow">
      {#each res.narrow as x (x.query)}
        <li><button type="button" class="to" title={x.label || undefined} onclick={() => write(x.query)}>{x.value} <span>{n(x.count)}</span></button></li>
      {/each}
    </ul>
  </div>
{/if}

<div class="split">
  <div class="main">
    <div class="body">
      {#if error}<div class="pad"><ErrorBox text={error} /></div>{/if}
      {#if first.length && !none}
        <div class="pad">
          <Card title={t("incentru is still listing what is in {systems}", { systems: names(first) })}>
            <p>{unread.length && !pressed ? t("Until that is done, what is there can't be found here.") : t("This can take a few minutes. What it finds shows up here by itself.")}</p>
            {#each reading as w (w.id)}<p class="far">{[shortWords(w), farWords(w)].filter(Boolean).join(" · ")}</p>{/each}
            {#snippet buttons()}{#if unread.length && !pressed && manages()}<Button kind="primary" onclick={refresh}>{t("Look through them now")}</Button>{/if}{/snippet}
          </Card>
        </div>
      {/if}

      {#if pasted.length}
        {#key pasted}<FindNames {pasted} ongo={goWith} onclose={() => write("")} />{/key}
      {:else if !q}
        {#if none}
          <div class="pad"><Empty icon="plug" title={t("No system to look in yet")}>
            {t("Add a system first. incentru then keeps a list of the people and things in it, so you can find them here.")}
            {#snippet buttons()}{#if manages()}<Button kind="primary" href="#connect">{t("Add a system")}</Button>{/if}{/snippet}
          </Empty></div>
        {:else}
          <div class="pad wait"><Wait on={!finding.start && !startGone} what={t("Opening the list on this computer")} kinds={["list"]} /></div>
          <FindStart start={finding.start} lists={systems} onsearch={write} />{/if}
      {:else}
        <div class="pad wait"><Wait on={!res && !error} what={t("Looking for “{text}” in your systems", { text: q })} kinds={["search"]} /></div>
        {#if asks || askSoon || askProblem || nothing}
          <FindNone ask={asks} count={held} read={res?.lists?.map((l) => l.read || "").filter(Boolean).sort()[0] || oldest} soon={askSoon} problem={askProblem} />
        {/if}
        <div id="found" role="grid" aria-label={t("What was found")} aria-rowcount={res && !res.closest ? above.length + doesShown.length + goes.length + inAll : -1} bind:this={list}>
          {#if above.length}
            <div role="rowgroup" aria-labelledby="g-things">
              {@render headRow("g-things", thingsHead)}
              {#each above as i (idOf(i))}{@render thingRow(i)}{/each}
            </div>
          {/if}
          {#if doesShown.length}
            <div role="rowgroup" aria-labelledby="g-do">
              {@render headRow("g-do", t("Do"))}
              {#each doesShown as h (h.id)}{@render hitRow(h)}{/each}
            </div>
          {/if}
          {#if goes.length}
            <div role="rowgroup" aria-labelledby="g-go">
              {@render headRow("g-go", t("Open"))}
              {#each goes as h (h.id)}{@render hitRow(h)}{/each}
            </div>
          {/if}
          {#if rows.length && (people || res?.closest)}
            <div role="rowgroup" class="people" aria-labelledby={res?.closest || peopleHead ? "g-people" : undefined}>
              {#if res?.closest}{@render headRow("g-people", t("Close to it"))}{:else if peopleHead}{@render headRow("g-people", peopleHead)}{/if}
              <div role="row" class="cols"><span role="columnheader"><span class="sr">{t("Ticked")}</span></span><span role="columnheader">{t("Who")}</span><span role="columnheader">{t("Where")}</span><span role="columnheader">{t("Last signed in")}</span></div>
              {#each rows as i (idOf(i))}
                {#if i.kind !== "person"}{@render thingRow(i)}
                {:else}
                  {@const id = idOf(i)}
                  {@const at = belongs(i)}
                  {@const off = offWords(i)}
                  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_interactive_supports_focus -->
                  <div class={["row", "person", id === chosen && "on"]} role="row" id={rowId(id)} aria-selected={id === chosen} onclick={() => choose(i)} ondblclick={() => open(id)}>
                    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
                    <span role="gridcell" class="tick"><label onclick={(e) => e.stopPropagation()}><input type="checkbox" checked={ticked.has(i.id)} onchange={() => flip(i)} aria-label={t("Choose {name}", { name: i.title })} /></label></span>
                    <span role="gridcell" class="who"><span class="title">{#each marked(i.title, called) as p, x (x)}{#if p.hit}<mark>{p.text}</mark>{:else}{p.text}{/if}{/each}</span>
                      {#if i.detail && i.detail !== i.title}<span class="under">{i.detail}</span>{/if}</span>
                    <span role="gridcell" class="at"><span>{at[0]}</span>{#if at[1]}<span class="under">{at[1]}</span>{/if}</span>
                    <span role="gridcell" class="seen">{#if i.new?.length}<span class="new">{i.new[0].made ? t("New: made {when}", { when: hour(i.new[0].made) }) : t("New")}</span>
                      {:else if off}<Dot state="none" /><span>{off}</span>
                      {:else if i.seen}<Dot state="ok" /><span class="soft">{when(i.seen)}</span>
                      {:else}<span class="soft">{t("not known")}</span>{/if}</span>
                  </div>
                {/if}
              {/each}
            </div>
          {:else if rows.length}
            <div role="rowgroup" aria-labelledby="g-things">
              {#if above.length + does.length + goes.length || things.length === 1}{@render headRow("g-things", thingsHead)}{/if}
              {#each rows as i (idOf(i))}{@render thingRow(i)}{/each}
            </div>
          {/if}
        </div>

        {#if res}
          <div class="after">
            {#if !allDoes && does.length > FEWER}<Button kind="quiet" size="small" onclick={() => (allDoes = true)}>{t("Show all {n} you can do", { n: does.length })}</Button>{/if}
            {#if things.length > 1 || above.length}
              {#each things as g (g.key)}
                {#if g.query && g.query !== q && g.items.length + (g.more || 0) > (people ? 1 : 0)}<Button kind="quiet" size="small" onclick={() => write(g.query!)}>{g.label} · {n(g.items.length + (g.more || 0))}</Button>{/if}
              {/each}
            {/if}
          </div>
          {#if asked && !total}<p class="note">{t("For whom? Go on writing: a name, or something like “{example}”.", { example: finding.start?.requests[0] || t("contractors in finance") })}</p>
          {:else if noItems && !nothing && canAsk && !asks && !askSoon}
            <p class="note">{t("Nobody and nothing in the list is called that.")} <Button size="small" onclick={() => askThem(finding.asked, canAsk)}>{t("Ask the systems themselves")}</Button></p>
          {/if}
          {#each short as name (name)}<p class="note">{t("{system} gave only a part of its list, so not everything is found here.", { system: name })} {#if mayOpen("connections")}<a href={to("connections", name)}>{t("See what to do")}</a>{/if}</p>{/each}
          {#if rows.length && !res.closest && rows.length < inAll}<p class="note" bind:this={end}>{t("The first {n} of {all}. Another word narrows them, or go on down for the rest.", { n: n(rows.length), all: n(inAll) })}</p>{/if}
          {#if total && !finding.ticked.length && keeps()}
            {@const src = { find: { q: finding.asked } }}
            <div class="pad">{#key finding.asked}<SaveCopy source={src} label={t("Save these results without names")} />{/key}</div>
          {/if}
        {/if}
      {/if}
    </div>

    <div class={["foot", finding.ticked.length > 0 && "holds"]}>
      {#if finding.ticked.length}
        <strong role="status">{tn(finding.ticked.length, "{n} person chosen", "{n} people chosen")}</strong>
        <span class="space"></span>
        <Button kind="quiet" onclick={() => (finding.ticked = [])}>{t("Let go")}</Button>
        {#if keeps()}{#key finding.ticked}<SaveCopy source={{ find: { q: "", people: finding.ticked.map((i) => i.id) } }} label={t("Copy without names")} />{/key}{/if}
        {#if many || mayOpen("people")}<Button kind="primary" onclick={doIt}>{many && forWhom ? forWhom.title : t("Do something for them")}</Button>{/if}
      {:else if !none}
        <span class="says">{busy ? t("What is read stays on this computer, encrypted.") : oldest ? t("The list on this computer is from {when}.", { when: hour(oldest) }) : ""}</span>
        <span class="space"></span>
        {#if manages() && oldest}<Button kind="quiet" size="small" disabled={busy} onclick={refresh}>{busy ? t("Reading…") : t("Read it again")}</Button>{/if}
      {/if}
    </div>
  </div>

  {#if !q && !pasted.length}
    {#if finding.start && (finding.start.opened.length || finding.start.requests.length)}
      <aside class="help" aria-label={t("Where to start")}>
        {#if finding.start.opened.length}
          <section><h2>{t("You opened lately")}</h2>
            {#each finding.start.opened as i (idOf(i))}<a href={pageOfItem(i)}><span class="title">{i.title}</span><span class="soft">{i.kind === "person" ? t("person") : (i.label || "").toLocaleLowerCase(locale())}</span></a>{/each}
          </section>
        {/if}
        {#if finding.start.requests.length}
          <section><h2>{t("Write it as you would say it")}</h2>
            {#each finding.start.requests as text (text)}<button type="button" onclick={() => write(text)}>{text}</button>{/each}
          </section>
        {/if}
      </aside>
    {/if}
  {:else if (item || hit) && !pasted.length && !app.side}<FindPane {item} {hit} asked={forWhom} onsearch={write} />{/if}
</div>

<style>
  .bar{position:sticky;top:0;z-index:10;display:flex;align-items:center;gap:11px;min-height:var(--head);margin:0 calc(-1 * var(--gut));padding:0 14px 0 var(--gut);border-bottom:1px solid var(--ln);background:var(--bg)}
  .bar:focus-within{box-shadow:inset 0 -1.5px var(--ac)}
  .bar > svg{flex:none;width:16px;height:16px;fill:none;stroke:var(--t3);stroke-width:1.35;stroke-linecap:round;stroke-linejoin:round}
  .bar input{flex:1;min-width:60px;height:50px;padding:0;border:0;outline:none;background:none;color:var(--t1);font-size:16px;text-overflow:ellipsis}
  .bar input::placeholder{color:var(--t3);opacity:1}
  .esc{flex:none;min-height:var(--ctl-s);padding:0 4px;border:0;background:none;color:var(--t3);font-size:var(--f-2);cursor:pointer}
  .esc:hover{color:var(--t1)}
  kbd{font-family:var(--mono);font-size:11px}
  .thin{display:none}
  .strip{display:flex;flex-wrap:wrap;align-items:center;gap:6px;min-height:42px;margin:0 calc(-1 * var(--gut));margin-top:calc(-1 * var(--gap));padding:6px var(--gut);border-bottom:1px solid var(--ln)}
  .strip ul{display:contents}
  .soft{color:var(--t3)}
  .piece,.to{display:inline-flex;align-items:center;gap:6px;min-height:var(--ctl-s);max-width:100%;padding:2px 8px;border:0;border-radius:var(--r-s);cursor:pointer;text-align:left;overflow-wrap:anywhere;transition:background var(--fast),color var(--fast)}
  .piece{background:var(--sel);font-weight:500;animation:ic-in var(--in) var(--ease) both}
  .piece:hover{background:var(--btnh)}
  .piece .soft{color:var(--t2);font-weight:400}
  .piece svg{flex:none;width:9px;height:9px;fill:none;stroke:var(--t2);stroke-width:1.6;stroke-linecap:round}
  .to{background:none;color:var(--t2)}
  .to:hover{background:var(--btn);color:var(--t1)}
  .to span{color:var(--t3)}
  .count{margin-left:auto;font-weight:600}
  .narrow{gap:2px}
  .narrow > .soft{margin-right:6px}
  .split{display:flex;flex:1;align-items:stretch;gap:0;margin:calc(-1 * var(--gap)) calc(-1 * var(--gut)) -40px}
  .main{flex:1;min-width:0;display:flex;flex-direction:column;margin:0;padding:0}
  .body{flex:1}
  .pad{padding:16px var(--gut)}
  .wait{padding-block:0}
  .wait > :global(p){margin-top:10px}
  .far{font-variant-numeric:tabular-nums}
  .head,h2{display:block;padding:14px var(--gut) 5px;color:var(--t3);font-size:var(--f-2);font-weight:400}
  .row{border-bottom:1px solid var(--ln);cursor:pointer;scroll-margin:calc(var(--head) + 40px) 0 60px;transition:background var(--fast)}
  .row:hover{background:var(--hov)}
  .row.on{background:var(--sel)}
  .row.off{color:var(--t3);cursor:default}
  .cell{display:flex;align-items:center;gap:2px 12px;min-height:max(40px,var(--ctl));padding:4px var(--gut)}
  .title{min-width:0;font-weight:500;overflow-wrap:anywhere}
  .cell .soft{flex:1 1 60px;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
  .end{display:flex;align-items:center;gap:7px;flex:none;margin-left:auto;color:var(--t3)}
  .tiny{flex:none;transform:scale(.8)}
  mark{background:none;color:var(--acl)}
  .new{color:var(--acl)}
  .cols,.person{display:grid;grid-template-columns:42px minmax(0,43fr) minmax(0,34fr) 148px;align-items:center}
  .cols{height:30px;border-bottom:1px solid var(--ln);color:var(--t3);font-size:var(--f-2)}
  .cols > *,.person > *{min-width:0;padding-right:10px}
  .person{min-height:var(--row);content-visibility:auto;contain-intrinsic-size:auto 46px}
  .tick label{display:grid;place-items:center;width:30px;height:36px;margin-left:12px;cursor:pointer}
  .who,.at{display:flex;flex-direction:column}
  .who > *,.at > *{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
  .under{color:var(--t3);font-size:var(--f-2)}
  .at > span:first-child{color:var(--t2)}
  .seen{display:flex;align-items:center;gap:7px;color:var(--t2);overflow-wrap:anywhere}
  .after{display:flex;flex-wrap:wrap;gap:4px;padding:8px calc(var(--gut) - 9px)}
  .after:empty{display:none}
  .note{padding:12px var(--gut) 18px;color:var(--t3)}
  .note a{color:var(--acl);font-weight:500}
  .foot{position:sticky;bottom:0;z-index:5;display:flex;flex-wrap:wrap;align-items:center;gap:6px 10px;min-height:42px;max-height:70vh;overflow:auto;padding:5px 12px 5px var(--gut);border-top:1px solid var(--ln);background:var(--bg);color:var(--t2)}
  .foot:empty{display:none}
  .foot strong{color:var(--t1);font-weight:500}
  .space{flex:1}
  .help{position:sticky;top:var(--head);flex:none;align-self:flex-start;display:flex;flex-direction:column;gap:22px;width:var(--pane-w);height:calc(100vh - var(--head));padding:18px 18px 22px;border-left:1px solid var(--ln);background:var(--pane);overflow:auto}
  .help h2{padding:0 0 4px}
  .help a,.help button{display:flex;align-items:center;gap:10px;width:calc(100% + 16px);min-height:max(34px,var(--ctl));margin:0 -8px;padding:4px 8px;border:0;border-radius:var(--r);background:none;text-align:left;text-decoration:none;cursor:pointer;overflow-wrap:anywhere;transition:background var(--fast)}
  .help a:hover,.help button:hover{background:var(--hov)}
  @media (max-width:900px){
    .cols,.person{grid-template-columns:42px minmax(0,1fr) 128px}
    .cols > :nth-child(3),.person .at{display:none}
  }
  @media (max-width:640px){
    .bar{padding-right:8px}
    .wide{display:none}.thin{display:inline}
    .split{flex-direction:column;margin-bottom:-28px}
    .main{width:100%}
    .foot{position:static}
    .foot.holds{position:sticky;bottom:var(--under)}
    .help{position:static;width:100%;height:auto;border:0;border-top:1px solid var(--ln)}
    .cols{display:none}
    .person{grid-template-columns:44px minmax(0,1fr) auto;padding-block:5px}
    .seen{max-width:42vw;padding-right:var(--gut);text-align:right}
    .cell{flex-wrap:wrap}
    .narrow{flex-wrap:nowrap;overflow-x:auto;scrollbar-width:none}
    .narrow li,.narrow > *{flex:none}
  }
</style>
