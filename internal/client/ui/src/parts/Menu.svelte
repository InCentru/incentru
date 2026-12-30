<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { tick } from "svelte";
  import Button from "./Button.svelte";
  import Icon from "./Icon.svelte";

  /** A button that opens a short list of things to do. Up, Down, Home and End move in it; Escape, Tab and a press elsewhere close it. */
  let { label, name = label, kind = "quiet", items }: {
    label: string;
    /** What a screen reader calls it, when the label alone could be any of several. */
    name?: string;
    kind?: "quiet" | "secondary";
    items: { label: string; run: () => void; disabled?: boolean; note?: string }[];
  } = $props();

  let open = $state(false);
  let box = $state<HTMLElement>();
  const rows = () => [...(box?.querySelectorAll<HTMLElement>("[role=menuitem]") ?? [])];

  async function show() {
    open = !open;
    if (!open) return;
    await tick();
    rows()[0]?.focus();
  }

  function close() {
    open = false;
    box?.querySelector<HTMLElement>("button")?.focus();
  }

  function keys(e: KeyboardEvent) {
    if (!open) return;
    const all = rows();
    const at = all.indexOf(document.activeElement as HTMLElement);
    const go: Record<string, number> = { ArrowDown: (at + 1) % all.length, ArrowUp: (at - 1 + all.length) % all.length, Home: 0, End: all.length - 1 };
    if (e.key === "Tab") open = false;
    else if (e.key === "Escape") close();
    else if (e.key in go) all[go[e.key]!]?.focus();
    else return;
    if (e.key !== "Tab") {
      e.preventDefault();
      e.stopPropagation();
    }
  }
</script>

<svelte:window onpointerdown={(e) => { if (open && !box?.contains(e.target as Node)) open = false; }} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<span class="menu" bind:this={box} onkeydown={keys}>
  <Button {kind} label={name} haspopup expanded={open} onclick={show}>{label}<Icon name="chevron" /></Button>
  {#if open}
    <div class="list" role="menu" aria-label={name}>
      {#each items as it (it.label)}
        <button type="button" role="menuitem" tabindex="-1" aria-disabled={it.disabled || undefined} onclick={() => { if (it.disabled) return; close(); it.run(); }}>
          <span>{it.label}</span>{#if it.note}<span class="note">{it.note}</span>{/if}
        </button>
      {/each}
    </div>
  {/if}
</span>

<style>
  .menu{position:relative;display:inline-flex}
  .menu :global(svg){width:12px;height:12px;rotate:90deg}
  .list{position:absolute;z-index:20;top:calc(100% + 4px);right:0;width:max-content;max-width:min(300px,80vw);padding:4px;border-radius:var(--r);background:var(--up);box-shadow:var(--sh);animation:ic-in var(--fast) var(--ease) both}
  .list button{display:flex;flex-direction:column;justify-content:center;width:100%;min-height:var(--ctl);padding:4px 9px;border:0;border-radius:var(--r-s);background:none;color:var(--t1);text-align:left;cursor:pointer}
  .list button:hover,.list button:focus-visible{background:var(--sel);outline-offset:-2px}
  .list button[aria-disabled="true"]{color:var(--t3);cursor:default}
  .note{color:var(--t3);font-size:var(--f-2)}
</style>
