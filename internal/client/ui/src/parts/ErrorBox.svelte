<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  let { text }: { text: string } = $props();
</script>

<p class="error" role="alert">{text}</p>

<style>
  .error{padding:14px 18px;border:1px solid var(--bad);border-radius:12px;color:var(--bad);font-size:15px;overflow-wrap:anywhere}
</style>
