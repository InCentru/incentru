<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Start from a script.
  import { app } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import Script from "../places/Script.svelte";
</script>

{#if !onServer()}{#key app.route.arg}<Script />{/key}{/if}
