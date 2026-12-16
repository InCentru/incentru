<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { logo } from "../lib/logos";
  /** The logo of a system, with its first letters until the logo is there or when it has none. */
  let { url, label, size = 36 }: { url?: string; label: string; size?: 36 | 48 } = $props();

  const letters = $derived.by(() => {
    const words = label.split(/[_\-\s]+/).filter(Boolean);
    return (words.length > 1 ? words.map((w) => w[0]).join("") : (words[0] || "?")).slice(0, 2).toUpperCase();
  });
  let src = $state<string | null>(null);
  $effect(() => {
    let here = true;
    src = null;
    if (url) logo(url).then((got) => here && (src = got));
    return () => (here = false);
  });
</script>

<span class={["mark", size === 48 && "large"]} aria-hidden="true">
  {#if src}<span class="logo" style:--logo={`url("${src}")`}></span>{:else}{letters}{/if}
</span>

<style>
  .mark{flex:none;display:grid;place-items:center;width:36px;height:36px;border-radius:10px;background:var(--tile);font-size:14px;font-weight:600}
  .large{width:48px;height:48px;border-radius:12px;font-size:16px}
  .logo{width:60%;height:60%;background:var(--text);-webkit-mask:var(--logo) center/contain no-repeat;mask:var(--logo) center/contain no-repeat}
</style>
