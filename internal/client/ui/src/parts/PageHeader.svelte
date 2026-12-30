<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import { t } from "../lib/i18n";
  import { PARTS, SCREENS, UP } from "../lib/router";
  import { app, finding, overview } from "../lib/store.svelte";
  import { approvalsOnly, manages, mayUse, onServer, serverApprovesOnly } from "../lib/target.svelte";
  import Chip from "./Chip.svelte";
  import PausedBar from "./PausedBar.svelte";
  import ServerBar from "./ServerBar.svelte";
  /**
   * The bar at the top of every screen: the way back, the title, the parts of the place and the
   * screen's own buttons. Under it, what is so right now, and one plain line that says what the
   * screen is for. With key, the title is the sentence the screen is about, and stands under
   * the bar.
   */
  let { title, status, line, above, picture, back, key = false, counts, children }: {
    title: string;
    /** How the thing the screen is about stands now, in a few words beside the title. */
    status?: string;
    line?: string;
    above?: string;
    picture?: Snippet;
    /** Where the way back leads, when it is not the screen above this one; null for none. */
    back?: { href: string; label: string } | null;
    key?: boolean;
    /** How many things each part of the place has, by its name. */
    counts?: Record<string, number>;
    children?: Snippet;
  } = $props();

  const name = $derived(app.route.name);
  const up = $derived.by(() => {
    if (back !== undefined) return back ?? undefined;
    const over = approvalsOnly() ? undefined : (name === "connect" && app.route.arg ? "connect" : UP[name]);
    if (!over) return undefined;
    return { href: "#" + over, label: over === "find" && finding.text ? t("Back to results") : t(SCREENS[over].title) };
  });
  const parts = $derived(approvalsOnly() || !mayUse() ? [] : (PARTS[SCREENS[name].place] || []));
  const tabs = $derived(parts.some((p) => p.name === name) ? parts : []);

  // On a narrow screen the tabs scroll sideways: the one for this screen must be in sight.
  let row = $state<HTMLElement>();
  $effect(() => {
    void name;
    row?.querySelector("[aria-current]")?.scrollIntoView?.({ block: "nearest", inline: "center" });
  });
</script>

{#snippet heading()}<h1 id="title" tabindex="-1">{title}</h1>{/snippet}

<header class="bar">
  {#if up}<a class="up" href={up.href}>{up.label}</a>{#if !key}<span class="slash" aria-hidden="true">/</span>{/if}{/if}
  {#if !key}{@render picture?.()}{@render heading()}
  {:else if !up}<span class="place" aria-hidden="true">{t(SCREENS[name].title)}</span>{/if}
  {#if status !== undefined}<span class="status" role="status">{status}</span>{/if}
  {#if tabs.length}
    <nav class="tabs" bind:this={row} aria-label={t(SCREENS[SCREENS[name].place].title)}>
      {#each tabs as part (part.name)}<Chip label={t(part.label)} n={counts?.[part.name]} href={`#${part.name}`} on={part.name === name} />{/each}
    </nav>
  {/if}
  {#if children}<div class="actions">{@render children()}</div>{/if}
</header>
<!-- While only the approvals of a server are shown, the app draws the bar above every screen. -->
{#if onServer() && !serverApprovesOnly()}<ServerBar />{/if}
{#if overview()?.paused && !approvalsOnly() && manages()}<PausedBar />{/if}
{#if key || above || line}
  <div class="lead">
    {#if above}<p class="above">{above}</p>{/if}
    {#if key}{@render heading()}{/if}
    {#if line}<p class="line">{line}</p>{/if}
  </div>
{/if}

<style>
  .bar{position:sticky;top:0;z-index:10;display:flex;flex-wrap:wrap;align-items:center;gap:0 8px;min-height:var(--head);margin:0 calc(-1 * var(--gut));padding:0 14px 0 var(--gut);border-bottom:1px solid var(--ln);background:var(--bg)}
  .bar h1,.place{font-size:var(--f-t);font-weight:600;line-height:1.3}
  .bar h1{min-width:0;padding:4px 0}
  .up{display:inline-flex;align-items:center;min-height:var(--ctl);color:var(--t2);font-weight:500;text-decoration:none}
  .up:hover{color:var(--t1)}
  .slash{margin:0 3px;color:var(--t3)}
  .status{margin-left:4px;color:var(--t3)}
  .tabs{display:flex;gap:4px;margin-left:10px;min-width:0}
  .actions{display:flex;flex-wrap:wrap;align-items:center;justify-content:flex-end;gap:6px 8px;min-width:0;margin-left:auto;padding:5px 0}
  .lead{display:flex;flex-direction:column;gap:5px;max-width:760px;animation:ic-in var(--in) var(--ease) both}
  .lead h1{font-size:var(--f-k);font-weight:500;line-height:1.35;letter-spacing:-.005em;text-wrap:balance}
  .above,.line{color:var(--t2)}
  @media (max-width:640px){
    .bar{padding-right:var(--gut)}
    .tabs{order:3;flex:1 0 100%;margin:0 calc(-1 * var(--gut));padding:0 calc(var(--gut) - 6px);overflow-x:auto;scrollbar-width:none}
    .tabs :global(.chip){height:var(--ctl)}
  }
</style>
