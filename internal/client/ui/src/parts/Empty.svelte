<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import IconBox from "./IconBox.svelte";
  import type { IconName } from "./icons";
  /** What a screen shows while it has nothing yet: what will be here, and the way to get it. */
  let { icon, title, children, buttons }: { icon: IconName; title: string; children?: Snippet; buttons?: Snippet } = $props();
</script>

<div class="empty">
  <IconBox name={icon} />
  <h2>{title}</h2>
  {#if children}<p>{@render children()}</p>{/if}
  {#if buttons}<div class="buttons">{@render buttons()}</div>{/if}
</div>

<style>
  .empty{display:flex;flex-direction:column;align-items:flex-start;gap:12px;padding:32px;border:1px dashed var(--border-strong);border-radius:16px}
  h2{font-size:20px;font-weight:600}
  p{max-width:60ch;color:var(--text-2)}
  .buttons{display:flex;flex-wrap:wrap;gap:10px;margin-top:8px}
</style>
