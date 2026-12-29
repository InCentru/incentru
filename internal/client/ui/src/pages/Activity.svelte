<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Waiting for you, one change to approve, and what happened.
  import { app } from "../lib/store.svelte";
  import { approvalsOnly } from "../lib/target.svelte";
  import Activity from "../places/Activity.svelte";
  import Approval from "../places/Approval.svelte";
  import Waiting from "../places/Waiting.svelte";
</script>

{#if app.route.name === "approvals" && app.route.arg}{#key app.route.arg}<Approval />{/key}
{:else if app.route.name === "approvals" && !approvalsOnly()}<Waiting />
{:else if ["activity", "approvals", "sessions"].includes(app.route.name)}{#key app.route.name}<Activity />{/key}{/if}
