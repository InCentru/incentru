<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { logo } from "../lib/logos";
  /** The logo of a system, with its first letters until the logo is there or when it has none. */
  let { url, label }: { url?: string; label: string } = $props();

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

<span class={["mark", src && "drawn"]} aria-hidden="true">
  {#if src}<span class="logo" style:--logo={`url("${src}")`}></span>{:else}{letters}{/if}
</span>

<style>
  .mark{flex:none;display:grid;place-items:center;width:20px;height:20px;border:1.4px solid currentColor;border-radius:4.5px;font-size:10px;font-weight:600;line-height:1}
  .drawn{border:0;border-radius:0}
  .logo{width:18px;height:18px;background:var(--t1);-webkit-mask:var(--logo) center/contain no-repeat;mask:var(--logo) center/contain no-repeat}
</style>
