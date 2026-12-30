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
  .initials{flex:none;display:grid;place-items:center;width:24px;height:24px;border-radius:50%;background:var(--btn);color:var(--t2);font-size:10px;font-weight:600}
  .large{width:28px;height:28px;font-size:11px}
</style>
