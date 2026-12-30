<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import Icon from "./Icon.svelte";
  import type { IconName } from "./icons";
  let { name }: { name: IconName } = $props();
</script>

<span class="box"><Icon {name} /></span>

<style>
  .box{flex:none;display:grid;place-items:center;width:20px;height:20px;color:var(--t2)}
</style>
