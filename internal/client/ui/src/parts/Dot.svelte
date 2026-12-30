<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** Never the only sign of a state: words always stand next to it. */
  let { state }: { state: "ok" | "warn" | "bad" | "none" } = $props();
</script>

<span class={["dot", state]} aria-hidden="true"></span>

<style>
  .dot{flex:none;display:inline-block;width:7px;height:7px;border-radius:50%;background:var(--t3)}
  .ok{background:var(--ok)}
  .warn{background:var(--wa)}
  .bad{background:var(--ba)}
</style>
