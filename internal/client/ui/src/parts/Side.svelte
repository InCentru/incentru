<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { setContext, tick } from "svelte";
  import { t } from "../lib/i18n";
  import { need, pageOf } from "../lib/parts.svelte";
  import { app, openSide } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import Opening from "./Opening.svelte";

  /**
   * What was found, beside the page the person is on. Links to people and things stay in it; any
   * other one opens its page and closes it. Escape closes it and goes back to where the focus was.
   */
  setContext("side", true);
  let box = $state<HTMLElement>();
  let before: HTMLElement | null = null;
  const shown = $derived(app.side && `${app.side.kind}/${app.side.id}`);

  const Content = $derived(pageOf("side"));
  $effect(() => {
    if (shown) void need("side", () => !!app.side);
  });

  // Whoever uses a keyboard or a screen reader starts at its title.
  let was: string | null = null;
  $effect(() => {
    const now = shown;
    if (now && now !== was) {
      if (!was) before = document.activeElement as HTMLElement | null;
      tick().then(() => (document.getElementById("side-title") || box)?.focus({ preventScroll: true }));
      box?.scrollTo?.(0, 0);
    }
    if (!now) before = null;
    was = now;
  });

  // The first time, the title arrives after the frame around it.
  $effect(() => {
    if (Content && box && document.activeElement === box) document.getElementById("side-title")?.focus({ preventScroll: true });
  });

  function close() {
    const back = before;
    app.side = null;
    tick().then(() => (back?.isConnected && back !== document.body ? back : document.getElementById("title"))?.focus({ preventScroll: true }));
  }
  function keys(e: KeyboardEvent) {
    if (e.key !== "Escape" || e.defaultPrevented) return;
    e.preventDefault();
    close();
  }
  function follow(e: MouseEvent) {
    const link = (e.target as Element).closest("a");
    const href = link?.getAttribute("href") || "";
    if (!href.startsWith("#") || e.ctrlKey || e.metaKey || e.shiftKey || e.defaultPrevented) return;
    const m = /^#(person|thing)\/(.+)$/.exec(href);
    const same = app.side && m && app.side.kind === m[1] && app.side.id === decodeURIComponent(m[2]);
    if (m && !same) {
      e.preventDefault();
      openSide({ kind: m[1] as "person" | "thing", id: decodeURIComponent(m[2]), title: link!.textContent?.trim() || "" });
    } else if (href === location.hash) app.side = null; // that page is behind it already
  }
</script>

{#if app.side}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions, a11y_click_events_have_key_events -->
  <aside class="side pane" aria-label={t("Beside the page")} tabindex="-1" bind:this={box} onkeydown={keys} onclick={follow}>
    <div class="close"><Button kind="quiet" size="small" onclick={close}>{t("Close")}</Button></div>
    {#if Content}<Content side={app.side} />{:else}<Opening part="side" title={app.side.title} bare />{/if}
  </aside>
{/if}

<style>
  .side{--gap:16px;--gut:18px;position:fixed;inset:0 0 0 auto;z-index:15;gap:16px;width:var(--pane-w);height:100vh;margin:0;padding:14px 18px 24px;border:0;border-left:1px solid var(--ln);box-shadow:var(--sh);animation-name:ic-side}
  .side:focus{outline:none}
  .side > :global(*){flex:none}
  .close{position:absolute;right:12px;top:14px;z-index:1}
  @media (max-width:640px){.side{width:auto;left:0;z-index:25;border:0}}
</style>
