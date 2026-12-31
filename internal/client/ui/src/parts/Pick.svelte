<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, tick } from "svelte";
  import { get } from "../lib/api";
  import { t } from "../lib/i18n";
  import { filled, inList, kindsOf, sent } from "../lib/picked";
  import type { FindItem, FindResult, TaskInput } from "../lib/types";
  import Button from "./Button.svelte";
  import Initials from "./Initials.svelte";

  /**
   * Picks a person or a thing from what incentru found in the systems, or several of them. With
   * system, only that system's are offered, the first of them before anything is typed. What is
   * not in the list can be typed instead: value is then the text. With task and place, what is
   * filled in for the input that holds the others, only the things inside it are offered.
   */
  let { id, input, value = $bindable(), system = "", task = "", place, onchange }: {
    id: string;
    input: TaskInput;
    value?: unknown;
    system?: string;
    task?: string;
    place?: unknown;
    /** Called for what the person does, once value has it. */
    onchange?: () => void;
  } = $props();

  function set(v: unknown) {
    value = v;
    onchange?.();
  }

  const FIRST = 8;
  let text = $state("");
  let found = $state.raw<FindItem[]>([]);
  let looked = $state(false);
  let filling = $state(false); // a system is listed for the first time, so more may turn up
  let error = $state("");
  let missingAccount = $state("");
  let open = $state(false);
  let typing = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let search = 0;
  onDestroy(() => {
    search++;
    clearTimeout(timer);
  });

  const byHand = $derived(typing || (typeof value === "string" && value !== ""));
  const chosen = $derived((Array.isArray(value) ? value : value && typeof value === "object" ? [value] : []) as FindItem[]);
  const same = (a: FindItem, b: FindItem) => a.kind === b.kind && a.id === b.id && a.system === b.system;
  const offered = $derived(found.filter((f) => !chosen.some((c) => same(c, f))));

  function typed() {
    clearTimeout(timer);
    looked = false;
    timer = setTimeout(look, 250);
  }
  const inside = $derived(task && input.within && filled(place) ? `&task=${encodeURIComponent(task)}&input=${encodeURIComponent(input.key)}&within=${encodeURIComponent(JSON.stringify(sent({ ...input, pick: "other" }, place)))}` : "");
  $effect(() => {
    void inside; // what was found is for another place
    void system;
    found = [];
    looked = false;
    missingAccount = "";
  });
  async function look() {
    const q = text.trim();
    const scope = system;
    const seq = ++search;
    const at = inside;
    const current = () => seq === search && q === text.trim() && scope === system && at === inside;
    missingAccount = "";
    if (!q && !system) {
      found = [];
      looked = false;
      return;
    }
    const where = scope ? `&system=${encodeURIComponent(scope)}` : "";
    const query = `&kinds=${encodeURIComponent(kindsOf(input).join(","))}&q=${encodeURIComponent(q)}`;
    try {
      const got = await get<FindResult>(`/api/find?limit=${FIRST}${where}${query}${at}`);
      if (!current()) return;
      found = (got.groups || []).filter((g) => inList(g.kind, g.label, input.list)).flatMap((g) => g.items);
      looked = !!q;
      filling = got.filling;
      error = "";
      if (filling && looked && open && !offered.length) {
        clearTimeout(timer);
        timer = setTimeout(look, 2000);
      } else if (scope && q && !at && input.pick === "person" && !found.length && !filling) {
        looked = false;
        const elsewhere = await get<FindResult>(`/api/find?limit=${FIRST}${query}`).catch(() => undefined);
        if (!current()) return;
        looked = true;
        if (!elsewhere || elsewhere.filling) return;
        const name = q.toLowerCase();
        const people = (elsewhere.groups || []).flatMap((g) => g.items).filter((i) => i.kind === "person" && i.systems?.length && !i.systems.includes(scope));
        const exact = people.filter((i) => i.title.toLowerCase() === name || i.detail?.toLowerCase() === name);
        const meant = exact.length ? exact : people;
        if (meant.length === 1) missingAccount = t("{name} has no account in {system}.", { name: meant[0].title, system: scope });
      }
    } catch (e) {
      if (current()) error = (e as Error).message;
    }
  }
  function enter() {
    open = true;
    if ((system && !text && !found.length) || (filling && text.trim() && !found.length)) look();
  }
  /** leave closes the list once the keyboard moves on from the field and what it found. */
  function leave(e: FocusEvent) {
    const to = e.relatedTarget as Node | null;
    if (to && !(e.currentTarget as HTMLElement).contains(to)) open = false;
  }
  let box = $state<HTMLElement>();
  /** settle puts the keyboard on the field, or on the button of what was chosen, once either is there. */
  async function settle() {
    await tick();
    (document.getElementById(id) || box?.querySelector("button"))?.focus();
    open = false;
  }
  function choose(item: FindItem) {
    set(input.many ? [...chosen, item] : item);
    text = "";
    found = [];
    looked = false;
    settle();
  }
  function drop(item: FindItem) {
    set(input.many ? chosen.filter((c) => !same(c, item)) : null);
    settle();
  }
  function byText(on: boolean) {
    typing = on;
    set(on ? "" : null);
    settle();
  }
  const where = (i: FindItem) => [i.detail, system ? "" : (i.systems || (i.system ? [i.system] : [])).join(", ")].filter(Boolean).join(" · ");

  let list = $state<HTMLUListElement>();

  /** keys lets the arrow keys move between the field and what was found, Enter in the field
   * choose the first one found, and Escape close the list. */
  function keys(e: KeyboardEvent) {
    if (e.key === "Escape" && open) {
      open = false;
      return;
    }
    const buttons = [...(list?.querySelectorAll("button") || [])];
    if (!buttons.length) {
      // Enter must not send the form while a name is still being looked for.
      if (e.key === "Enter" && text.trim()) e.preventDefault();
      return;
    }
    const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const next = at + (e.key === "ArrowDown" ? 1 : -1);
      if (next < 0) (at >= 0 ? document.getElementById(id) : null)?.focus();
      else buttons[Math.min(next, buttons.length - 1)].focus();
    } else if (e.key === "Enter" && at < 0 && text.trim()) {
      e.preventDefault();
      choose(offered[0]);
    }
  }
</script>

{#if byHand}
  {#if input.many}
    <textarea class="in area" {id} value={String(value || "")} oninput={(e) => set(e.currentTarget.value)}></textarea>
    <span class="quiet">{t("One on each line.")}</span>
  {:else}
    <input class="in" {id} autocomplete="off" spellcheck="false" value={String(value || "")} oninput={(e) => set(e.currentTarget.value)} />
  {/if}
  <button type="button" class="other" onclick={() => byText(false)}>{t("Pick from the list instead")}</button>
{:else}
  <div class="many" bind:this={box} onfocusout={leave}>
    {#each chosen as c (c.kind + c.id + c.system)}
      <div class="chosen">
        {#if c.kind === "person"}<Initials name={c.title} />{/if}
        <div class="who"><strong>{c.title}</strong>{#if where(c)}<span>{where(c)}</span>{/if}</div>
        <Button kind="quiet" onclick={() => drop(c)}>{input.many ? t("Remove") : t("Change")}</Button>
      </div>
    {/each}
    {#if input.many || !chosen.length}
      <input class="in" {id} type="search" autocomplete="off" spellcheck="false" bind:value={text} oninput={() => ((open = true), typed())}
        placeholder={input.many && chosen.length ? t("Add another") : t("Type a name to search")} aria-label={input.label} onfocus={enter} onclick={enter} onkeydown={keys} />
      {#if open && offered.length}
        <ul class="found" aria-label={t("Found")} bind:this={list}>
          {#each offered as item (item.kind + item.id + item.system)}
            <li><button type="button" onclick={() => choose(item)} onkeydown={keys}>
              {#if item.kind === "person"}<Initials name={item.title} />{/if}
              <span class="who"><strong>{item.title}</strong>{#if where(item)}<span>{where(item)}</span>{/if}</span>
            </button></li>
          {/each}
        </ul>
      {:else if looked}
        <p class="quiet">{filling ? t("incentru is still listing what is in your systems. What it finds shows up here by itself.") : missingAccount || t("Nothing found. Try another name.")}</p>
      {/if}
      {#if error}<p class="bad">{error}</p>{/if}
    {/if}
  </div>
  {#if !chosen.length}<button type="button" class="other" onclick={() => byText(true)}>{t("Type it instead")}</button>{/if}
{/if}

<style>
  .chosen{display:flex;align-items:center;gap:9px;width:100%;min-height:var(--row);padding:4px 4px 4px 9px;border-radius:var(--r);background:var(--btn)}
  .who{flex:1 1 auto;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  .who span{color:var(--t3);font-size:var(--f-2)}
  .who strong{font-weight:500}
  .found{width:100%;padding:4px;border-radius:var(--r);background:var(--up);box-shadow:var(--sh);animation:ic-in var(--in) var(--ease) both}
  .found button{display:flex;align-items:center;gap:9px;width:100%;min-height:var(--row-1);padding:4px 8px;border:0;border-radius:var(--r-s);background:none;text-align:left;cursor:pointer}
  .found button:hover{background:var(--sel)}
  .bad{color:var(--ba);font-size:var(--f-2)}
  .many{width:100%;display:flex;flex-direction:column;gap:5px}
  .other{min-height:var(--ctl-s);padding:2px 0;border:0;background:none;color:var(--acl);font-size:var(--f-2);cursor:pointer}
  .other:hover{text-decoration:underline}
  .area{min-height:76px}
</style>
