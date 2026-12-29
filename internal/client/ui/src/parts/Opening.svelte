<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Stands in for a page while its part of the app loads: the page's bar, and nothing under it. When
  // the part can't be loaded, it says why.
  import { onMount } from "svelte";
  import { t } from "../lib/i18n";
  import { loadAgain, parts, type Part } from "../lib/parts.svelte";
  import Button from "./Button.svelte";
  import PageHeader from "./PageHeader.svelte";

  /** With bare, the page has no bar. */
  let { part, title, bare = false }: { part: Part; title: string; bare?: boolean } = $props();
  const trouble = $derived(parts.trouble[part]);

  // Most parts are there at once, so only a slow one says that it is on its way.
  let slow = $state(false);
  onMount(() => {
    const timer = setTimeout(() => (slow = true), 1000);
    return () => clearTimeout(timer);
  });
</script>

{#if !bare}<PageHeader {title} />{/if}
{#if trouble}
  <div class="trouble" role="alert">
    <p>
      {#if trouble === "away"}{t("Can't reach incentru. Is it still running?")}
      {:else if trouble === "unsaved"}{t("incentru was updated while this window was open, so this page needs the window to load again. What you started and did not save is then lost.")}
      {:else}{t("This page can't be loaded.")}{/if}
    </p>
    <Button kind="primary" onclick={() => loadAgain(part)}>{t("Load again")}</Button>
  </div>
{:else if slow}
  <p class="slow" role="status">{t("Loading…")}</p>
{/if}

<style>
  .trouble{display:flex;flex-direction:column;align-items:flex-start;gap:10px}
  p{max-width:62ch}
  .slow{color:var(--t2)}
</style>
