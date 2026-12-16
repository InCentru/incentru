<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** A person's initials, where a picture would be. */
  let { name, large = false }: { name: string; large?: boolean } = $props();
  const letters = $derived.by(() => {
    const words = name.split("@")[0].split(/[\s._-]+/).filter(Boolean);
    const used = words.length > 1 ? [words[0], words[words.length - 1]] : words;
    return used.map((w) => [...w][0]).join("").toUpperCase() || "?";
  });
</script>

<span class={["initials", large && "large"]} aria-hidden="true">{letters}</span>

<style>
  .initials{flex:none;display:grid;place-items:center;width:44px;height:44px;border-radius:50%;background:var(--tile);color:var(--text);font-size:16px;font-weight:600}
  .large{width:72px;height:72px;font-size:24px}
</style>
