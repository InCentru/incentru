<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Shown instead of a screen that sets up this computer itself (its AI tools, its data, its place
  // in InCentru Cloud) while a paired server is shown.
  import { t } from "../lib/i18n";
  import { ON_SERVER } from "../lib/target.svelte";
</script>

<p>{t(ON_SERVER)}</p>

<style>
  p{max-width:75ch}
</style>
