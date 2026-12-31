<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick, untrack } from "svelte";
  import { get } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { choose, type Hit, local, meant, MOST, type Named, several, step, together, who } from "../lib/palette";
  import { answers, app, ask, find, looking, openSide, setPaused, toast } from "../lib/store.svelte";
  import { flipTheme } from "../lib/theme.svelte";
  import { lookForUpdates, runIsShown, updateEverything } from "../lib/updateall.svelte";
  import type { FindGroup, FindResult, RoutineSummary } from "../lib/types";
  import { plain } from "../places/actions";
  import Button from "./Button.svelte";
  import Slab from "./Slab.svelte";

  /**
   * "Find or do": one box over any page, for the people and things of every system, tasks, actions,
   * pages and settings. The keyboard alone is enough: the arrows choose, Enter opens beside the
   * page, Ctrl+Enter opens the page of what is chosen, Escape closes. Several pasted names are
   * looked for one by one.
   */
  const WAIT = 150;
  const AT_ONCE = 4;
  let box = $state<HTMLDialogElement>();
  let field = $state<HTMLInputElement>();
  let list = $state<HTMLElement>();
  let text = $state("");
  const q = $derived(text.trim());
  let found = $state.raw<{ q: string; groups: FindGroup[] }>({ q: "", groups: [] });
  let failed = $state("");
  let looks = $state(false);
  let routines = $state.raw<RoutineSummary[]>([]);
  let chosen = $state("");
  let names = $state.raw<Named[]>([]);

  onMount(() => {
    box?.showModal();
    field?.focus();
    for (const part of ["connections", "tasks", "actions", "index", "connectors"] as const) ask(part, `/api/${part}`).catch(() => {});
    void lookForUpdates();
    get<RoutineSummary[] | null>("/api/routines").then((r) => (routines = r || []), () => {});
    return () => {
      clearTimeout(timer);
      asked++;
    };
  });

  const here = $derived(local({ ...answers(), routines }, q));
  // What was found for the letters before stays until the next answer, so the list does not jump.
  const groups = $derived(together(here, q ? found.groups : [], q));
  const hits = $derived(groups.flatMap((g) => g.hits));
  // The chosen row stays the one it was when others come: only typing starts again at the first.
  $effect(() => {
    const all = hits;
    if (!names.length) untrack(() => (chosen = choose(all, chosen)));
  });

  let timer: ReturnType<typeof setTimeout>;
  let asked = 0;
  let picked = false; // the chosen row is one the person went to
  let entered: "" | "beside" | "page" = ""; // Enter came before the results: where to open the first of them
  function typed() {
    clearTimeout(timer);
    picked = false;
    entered = "";
    names = [];
    chosen = "";
    failed = "";
    const mine = ++asked;
    const want = q;
    looks = !!want;
    if (!want) {
      found = { q: "", groups: [] };
      return;
    }
    timer = setTimeout(async () => {
      try {
        const got = await get<FindResult>(`/api/find?limit=5&q=${encodeURIComponent(want)}`);
        if (mine === asked) found = { q: want, groups: got.groups || [] };
      } catch (e) {
        if (mine !== asked) return;
        found = { q: want, groups: [] };
        failed = (e as Error).message;
      }
      if (mine !== asked) return;
      looks = false;
      const how = entered;
      entered = "";
      if (how && !failed) void take(choose(hits, ""), how === "page");
    }, WAIT);
  }

  // Several names: each is looked for by itself, a few at a time.
  let left = $state(0); // names past the most there can be
  async function paste(e: ClipboardEvent) {
    const all = several(e.clipboardData?.getData("text/plain") || "");
    if (!all.length) return;
    e.preventDefault();
    clearTimeout(timer);
    const mine = ++asked;
    entered = "";
    text = "";
    failed = "";
    looks = false;
    left = Math.max(0, all.length - MOST);
    names = all.slice(0, MOST).map((x) => ({ text: x, state: "looking", people: [] }));
    chosen = "go";
    let next = 0;
    await Promise.all(Array.from({ length: AT_ONCE }, async () => {
      while (next < names.length && mine === asked) {
        const at = next++;
        const name = names[at].text;
        let got: Named;
        try {
          const r = await get<FindResult>(`/api/find?kinds=person&limit=10&q=${encodeURIComponent(name)}`);
          got = who(name, (r.groups || []).filter((g) => g.kind === "person").flatMap((g) => g.items));
        } catch {
          got = { text: name, state: "failed", people: [] };
        }
        if (mine === asked) names = names.map((n, i) => (i === at ? got : n));
      }
    }));
  }
  const people = $derived(meant(names));
  const looked = $derived(names.every((n) => n.state !== "looking"));
  /** Who can be chosen among several that fit, and the last row, which goes on with everybody. */
  const nameHits = $derived<Hit[]>([
    ...names.flatMap((n, at) => (n.state === "many" ? n.people.map((p) => ({ id: `${at}/${p.id}`, title: p.title, slab: "dim" as const })) : [])),
    { id: "go", title: "", slab: "run", off: !people.length || !looked },
  ]);
  function pickName(id: string) {
    const [at, ...rest] = id.split("/");
    const person = rest.join("/");
    names = names.map((n, i) => (i === Number(at) ? { ...n, chosen: n.chosen === person ? undefined : person } : n));
  }
  const says = (n: Named) =>
    n.state === "one" ? "" : n.state === "looking" ? t("Looking…") : n.state === "none" ? t("Not found") : n.state === "failed" ? t("Could not be looked for")
      : tn(n.people.length, "{n} fits: choose", "{n} fit: choose who is meant");

  /** about tells who was found for a name: by their own name too, when it is not the one pasted. */
  function about(n: Named): string {
    const p = n.state === "one" && n.people.find((x) => x.id === n.chosen);
    return p ? [plain(p.title) !== plain(n.text) && p.title, p.detail, p.systems?.join(", ")].filter(Boolean).join(" · ") : "";
  }

  function close() {
    box?.close();
  }
  async function take(id: string, page = false) {
    if (names.length) {
      if (id !== "go") return pickName(id);
      if (!people.length || !looked) return;
      const all = people;
      close();
      looking.clear();
      looking.ticked = all;
      location.hash = "#people";
      return;
    }
    const hit = hits.find((h) => h.id === id);
    if (!hit || hit.off) return;
    const words = q;
    close();
    // The dialog gives the focus back first, so that the pane knows where to return it.
    await tick();
    if (hit.act === "all") find(words);
    else if (hit.act === "theme") flipTheme();
    else if (hit.act === "update") {
      void updateEverything();
      if (!runIsShown()) location.hash = "#settings/update"; // where it says how far it is
    }
    else if (hit.act) setPaused(hit.act === "pause").catch((e: Error) => toast(e.message, true));
    else if (hit.side && !page) openSide(hit.side);
    else if (hit.href) location.hash = hit.href;
  }
  function keys(e: KeyboardEvent) {
    if (e.isComposing) return;
    if (e.key === "Enter") {
      e.preventDefault();
      const page = e.ctrlKey || e.metaKey;
      // A row found for the letters before is not the answer to what is typed now.
      const early = looks && !picked && !here.some((g) => g.hits.some((h) => h.id === chosen));
      if (early) entered = page ? "page" : "beside";
      else if (chosen) void take(chosen, page);
    } else if (["ArrowDown", "ArrowUp", "Home", "End"].includes(e.key) && !e.shiftKey && !e.altKey) {
      e.preventDefault();
      chosen = step(names.length ? nameHits : hits, chosen, e.key);
      picked = !!chosen;
      entered = "";
      tick().then(() => list?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest" }));
    }
  }
  const rowId = (id: string) => "hit-" + id.replace(/[^\w-]/g, (c) => "_" + c.codePointAt(0)!.toString(16));
  const count = $derived(hits.length);
</script>

{#snippet option(id: string, off: boolean | undefined, inside: import("svelte").Snippet)}
  <!-- The field keeps the focus and takes the keys. -->
  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <div class={["hit", off && "off"]} role="option" tabindex="-1" id={rowId(id)} aria-selected={chosen === id} aria-disabled={off || undefined}
    onmousemove={() => { if (!off) { chosen = id; picked = true; } }} onmousedown={(e) => e.preventDefault()} onclick={(e) => take(id, e.ctrlKey || e.metaKey)}>{@render inside()}</div>
{/snippet}

<dialog bind:this={box} aria-label={t("Find or do")} onclose={() => (app.box = false)} onclick={(e) => e.target === box && close()}>
  <div class="inside">
    <div class="top">
      <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M7 12A5 5 0 1 0 7 2a5 5 0 0 0 0 10zM10.8 10.8 14 14" /></svg>
      <input bind:this={field} bind:value={text} oninput={typed} onpaste={paste} onkeydown={keys} type="text" role="combobox" aria-label={t("Find or do")}
        aria-expanded="true" aria-controls="hits" aria-autocomplete="list" aria-activedescendant={chosen ? rowId(chosen) : undefined}
        placeholder={t("A person, a task, a system, or what you want to do")} autocomplete="off" spellcheck="false" />
      <Button kind="quiet" size="small" onclick={close}>{t("Close")}</Button>
    </div>
    <div class="list" id="hits" role="listbox" aria-label={names.length ? t("The names you pasted") : t("What was found")} bind:this={list}>
      {#if names.length}
        {#each names as n, at (n.text)}
          <div role="group" aria-label={n.text}>
            <div class="name" role="presentation">
              <span class="tiny"><Slab state={n.chosen ? "done" : n.state === "looking" ? "run" : n.state === "many" ? "wait" : "dim"} /></span>
              <span class="title">{n.text}</span>
              <span class="detail">{about(n)}</span>
              <span class="state">{says(n)}</span>
            </div>
            {#if n.state === "many"}
              {#each n.people as p (p.id)}
                {#snippet inside()}
                  <input type="radio" tabindex="-1" checked={n.chosen === p.id} aria-hidden="true" />
                  <span class="title">{p.title}</span><span class="detail">{[p.detail, p.systems?.join(", ")].filter(Boolean).join(" · ")}</span>
                {/snippet}
                {@render option(`${at}/${p.id}`, false, inside)}
              {/each}
            {/if}
          </div>
        {/each}
        {#snippet go()}
          <span class="tiny"><Slab state={people.length ? "run" : "dim"} /></span>
          <span class="title">{people.length ? tn(people.length, "Choose what to do for this person", "Choose what to do for these {n} people") : looked ? t("None of them was found") : t("Looking in your systems")}</span>
        {/snippet}
        <div class="last">{@render option("go", !people.length || !looked, go)}</div>
      {:else}
        {#each groups as g (g.key)}
          <div role="group" aria-label={g.title || undefined}>
            {#if g.title}<p class="group" aria-hidden="true">{g.title}</p>{/if}
            {#each g.hits as h (h.id)}
              {#snippet inside()}
                <span class="tiny"><Slab state={h.slab} /></span>
                <span class="title">{h.title}</span>{#if h.detail}<span class="detail">{h.detail}</span>{/if}{#if h.state}<span class="state">{h.state}</span>{/if}
              {/snippet}
              {@render option(h.id, h.off, inside)}
            {/each}
          </div>
        {/each}
      {/if}
    </div>
    {#if failed}<p class="note" role="alert">{failed}</p>
    {:else if left}<p class="note">{t("Only the first {n} names are looked for.", { n: MOST })}</p>
    {:else if q && !hits.length && !looks}<p class="note">{t("Nothing found for “{text}”.", { text: q })}</p>{/if}
    <p class="sr" role="status">{names.length ? (looked ? tn(people.length, "{n} person found", "{n} people found") : "") : q && !looks ? tn(count, "{n} found", "{n} found") : ""}</p>
  </div>
</dialog>

<style>
  dialog{width:600px;max-width:calc(100vw - 32px);max-height:calc(100vh - 128px);margin:96px auto auto;padding:0;overflow:hidden;border:0;border-radius:10px;background:var(--up);color:var(--t1);box-shadow:var(--sh);animation:drop .18s cubic-bezier(.2,.8,.2,1) both}
  dialog::backdrop{background:var(--veil);animation:ic-fade var(--fast) ease both}
  @keyframes drop{from{opacity:0;transform:translateY(-8px) scale(.985)}to{opacity:1;transform:none}}
  .inside{display:flex;flex-direction:column;max-height:calc(100vh - 128px)}
  .top{flex:none;display:flex;align-items:center;gap:11px;min-height:46px;padding:0 14px;border-bottom:1px solid var(--ln)}
  .top:focus-within{box-shadow:inset 0 -1px var(--ac)}
  .top svg{flex:none;width:16px;height:16px;fill:none;stroke:var(--t3);stroke-width:1.35;stroke-linecap:round;stroke-linejoin:round}
  .top input{flex:1;min-width:0;height:46px;padding:0;border:0;background:none;color:var(--t1);font-size:15px;outline:none}
  .top input::placeholder{color:var(--t3);opacity:1}
  @media (pointer:coarse){.top input{font-size:16px}}
  .list{min-height:220px;padding:6px 0 8px;overflow-y:auto;scrollbar-width:thin;scrollbar-color:var(--ln2) transparent}
  .group{padding:8px 14px 4px;color:var(--t3);font-size:var(--f-2)}
  .hit,.name{display:flex;align-items:center;gap:11px;min-height:38px;padding:4px 14px}
  .hit{cursor:pointer}
  .hit[aria-selected="true"]{background:var(--sel)}
  .off{cursor:default;color:var(--t3)}
  .tiny{flex:none;transform:scale(.8)}
  .title{flex:0 1 auto;min-width:0;overflow-wrap:anywhere;font-weight:500}
  .detail{flex:1 1 60px;min-width:0;overflow:hidden;color:var(--t3);text-overflow:ellipsis;white-space:nowrap}
  .state{flex:none;margin-left:auto;color:var(--t3)}
  .name ~ .hit{padding-left:36px}
  .hit input{pointer-events:none}
  .last{margin-top:6px;padding-top:6px;border-top:1px solid var(--ln)}
  .note{flex:none;padding:0 14px 14px;color:var(--t2)}
  @media (max-width:640px){
    dialog{margin-top:16px;max-height:calc(100vh - 32px)}
    .inside{max-height:calc(100vh - 32px)}
    .detail{overflow-wrap:anywhere;white-space:normal}
  }
</style>
