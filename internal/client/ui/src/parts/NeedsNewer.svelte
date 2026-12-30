<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // What an integration that needs a newer incentru waits for, with the button that gets it. A
  // short one, in a list, leads to the page that says how to update by hand.
  import { onMount } from "svelte";
  import { t } from "../lib/i18n";
  import { ask, install, look, needsNewer, update } from "../lib/update.svelte";
  import Button from "./Button.svelte";

  let { more }: { more?: string } = $props();

  const needed = $derived(needsNewer(update.now));
  onMount(() => void look());
</script>

<div class="needs">
  <p class:bad={needed.bad} aria-live={more ? undefined : "polite"}>{needed.line}</p>
  {#if needed.how && !more}<p>{needed.how}</p>{/if}
  {#if needed.command && !more}<code>{needed.command}</code>{/if}
  {#if needed.button === "update"}
    <div><Button kind={more ? "secondary" : "primary"} onclick={install}>{t("Update incentru")}</Button></div>
  {:else if needed.button}
    <div><Button onclick={ask}>{needed.button === "retry" ? t("Try again") : t("Check for a newer version")}</Button></div>
  {:else if needed.how && more}
    <div><Button href={more}>{t("How to update")}</Button></div>
  {/if}
</div>

<style>
  .needs{display:flex;flex-direction:column;gap:6px;align-items:flex-start}
  .bad{color:var(--ba)}
  code{padding:7px 9px;border-radius:var(--r);background:var(--btn);overflow-wrap:anywhere}
</style>
