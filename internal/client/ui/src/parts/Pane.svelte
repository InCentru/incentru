<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import { t } from "../lib/i18n";
  import Button from "./Button.svelte";

  /** What stands beside a page: it stays in sight while the page is worked on. Escape closes it and goes back to the button that opens it, the one that says it controls this pane. */
  let { id, title, open = $bindable(true), back, children }: {
    id: string;
    title: string;
    open?: boolean;
    /** What the pane was opened from, when several buttons open it: a CSS selector. */
    back?: () => string;
    children: Snippet;
  } = $props();

  async function close() {
    open = false;
    await tick();
    const from = back?.();
    ((from && document.querySelector<HTMLElement>(from)) || document.querySelector<HTMLElement>(`[aria-controls="${id}"]`))?.focus();
  }
</script>

{#if open}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
  <aside {id} class="pane" aria-labelledby={id + "-title"} onkeydown={(e) => { if (e.key === "Escape" && !e.defaultPrevented) { e.preventDefault(); void close(); } }}>
    <div class="top"><h2 id={id + "-title"} tabindex="-1">{title}</h2><Button kind="quiet" size="small" onclick={close}>{t("Close")}</Button></div>
    {@render children()}
  </aside>
{/if}

<style>
  h2{font-size:var(--f-t);line-height:1.3}
  h2:focus{outline:none}
  .top{display:flex;align-items:center;justify-content:space-between;gap:8px}
</style>
