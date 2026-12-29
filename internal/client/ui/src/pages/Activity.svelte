<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Waiting for you, and what happened.
  import { app } from "../lib/store.svelte";
  import Activity from "../places/Activity.svelte";
  import Waiting from "../places/Waiting.svelte";
</script>

{#if app.route.name === "approvals"}<Waiting />
{:else if ["activity", "sessions"].includes(app.route.name)}{#key app.route.name}<Activity />{/key}{/if}
