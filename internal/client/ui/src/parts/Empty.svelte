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
  <h2><IconBox name={icon} />{title}</h2>
  {#if children}<p>{@render children()}</p>{/if}
  {#if buttons}<div class="buttons">{@render buttons()}</div>{/if}
</div>

<style>
  .empty{display:flex;flex-direction:column;align-items:flex-start;gap:6px;padding:4px 0}
  h2{display:flex;align-items:center;gap:9px}
  p{max-width:62ch;color:var(--t2)}
  .buttons{display:flex;flex-wrap:wrap;gap:6px;margin-top:6px}
</style>
