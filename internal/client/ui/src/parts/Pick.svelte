<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { get } from "../lib/api";
  import { t } from "../lib/i18n";
  import type { FindItem, FindResult } from "../lib/types";
  import Button from "./Button.svelte";
  import Initials from "./Initials.svelte";

  /** Picks one person or thing of a kind from what incentru found in the systems. */
  let { id, kind, value = $bindable(), label }: { id: string; kind: string; value?: FindItem | null; label: string } = $props();

  let text = $state("");
  let found = $state.raw<FindItem[]>([]);
  let looked = $state(false);
  let error = $state("");
  let timer: ReturnType<typeof setTimeout> | undefined;

  function typed() {
    clearTimeout(timer);
    timer = setTimeout(look, 250);
  }
  async function look() {
    const q = text.trim();
    if (!q) {
      found = [];
      looked = false;
      return;
    }
    try {
      const got = await get<FindResult>(`/api/find?limit=8&kinds=${encodeURIComponent(kind)}&q=${encodeURIComponent(q)}`);
      if (q !== text.trim()) return;
      found = (got.groups || []).flatMap((g) => g.items);
      looked = true;
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  function choose(item: FindItem) {
    value = item;
    text = "";
    found = [];
    looked = false;
  }
  const where = (i: FindItem) => [i.detail, (i.systems || (i.system ? [i.system] : [])).join(", ")].filter(Boolean).join(" · ");

  let list = $state<HTMLUListElement>();

  /** keys lets the arrow keys move between the field and what was found, and Enter in the field
   * choose the first one found. */
  function keys(e: KeyboardEvent) {
    const buttons = [...(list?.querySelectorAll("button") || [])];
    if (!buttons.length) return;
    const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const next = at + (e.key === "ArrowDown" ? 1 : -1);
      if (next < 0) (at >= 0 ? list?.previousElementSibling as HTMLElement | null : null)?.focus();
      else buttons[Math.min(next, buttons.length - 1)].focus();
    } else if (e.key === "Enter" && at < 0) {
      e.preventDefault();
      choose(found[0]);
    }
  }
</script>

{#if value}
  <div class="chosen">
    <Initials name={value.title} />
    <div class="who"><strong>{value.title}</strong>{#if where(value)}<span>{where(value)}</span>{/if}</div>
    <Button kind="quiet" onclick={() => (value = null)}>{t("Change")}</Button>
  </div>
{:else}
  <input class="in" {id} type="search" autocomplete="off" spellcheck="false" bind:value={text} oninput={typed}
    placeholder={t("Type a name to search")} aria-label={label} onkeydown={keys} />
  {#if found.length}
    <ul class="found" aria-label={t("Found")} bind:this={list}>
      {#each found as item (item.kind + item.id)}
        <li><button type="button" onclick={() => choose(item)} onkeydown={keys}>
          <Initials name={item.title} />
          <span class="who"><strong>{item.title}</strong>{#if where(item)}<span>{where(item)}</span>{/if}</span>
        </button></li>
      {/each}
    </ul>
  {:else if looked}
    <p class="quiet">{t("Nothing found. Try another name.")}</p>
  {/if}
  {#if error}<p class="bad">{error}</p>{/if}
{/if}

<style>
  .chosen{display:flex;align-items:center;gap:14px;width:100%;padding:14px 16px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2)}
  .who{flex:1 1 auto;min-width:0;display:flex;flex-direction:column;gap:2px;overflow-wrap:anywhere}
  .who span{color:var(--text-2);font-size:14px}
  .who strong{font-weight:500}
  .found{width:100%;border:1px solid var(--border);border-radius:12px;background:var(--surface);overflow:hidden}
  .found li + li{border-top:1px solid var(--border)}
  .found button{display:flex;align-items:center;gap:14px;width:100%;min-height:56px;padding:10px 16px;border:0;background:none;text-align:left;cursor:pointer}
  .found button:hover{background:var(--tile-over)}
  .bad{color:var(--bad);font-size:14px}
</style>
