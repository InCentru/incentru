<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** Never the only sign of a state: words always stand next to it. */
  let { state, size = 8 }: { state: "ok" | "warn" | "bad" | "none"; size?: 8 | 12 } = $props();
</script>

<span class={["dot", state, size === 12 && "large"]} aria-hidden="true"></span>

<style>
  .dot{flex:none;display:inline-block;width:8px;height:8px;border-radius:50%;background:var(--border-strong)}
  .large{width:12px;height:12px}
  .ok{background:var(--ok)}
  .warn{background:var(--warn)}
  .bad{background:var(--bad)}
</style>
