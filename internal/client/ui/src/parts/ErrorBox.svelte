<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  let { text }: { text: string } = $props();
</script>

<p class="error" role="alert">{text}</p>

<style>
  .error{padding:9px 12px;border-radius:var(--r);background:var(--ba-w);color:var(--ba);overflow-wrap:anywhere;animation:ic-in var(--in) var(--ease) both}
</style>
