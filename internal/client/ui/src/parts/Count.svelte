<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** A number that rolls when it changes while someone looks at it. */
  let { n }: { n: number } = $props();
</script>

<span class="roll">{#key n}<span class="n">{n}</span>{/key}</span>

<style>
  .roll{display:inline-block;overflow:hidden;vertical-align:bottom}
  .n{display:inline-block;animation:ic-in .26s var(--ease) both}
</style>
