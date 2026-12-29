<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Check-ups, and one of them.
  import { app } from "../lib/store.svelte";
  import CheckUp from "../places/CheckUp.svelte";
  import CheckUps from "../places/CheckUps.svelte";
</script>

{#if app.route.name === "checkups"}<CheckUps />
{:else if app.route.name === "checkup"}{#key app.route.arg}<CheckUp />{/key}{/if}
