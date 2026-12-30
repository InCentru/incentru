<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Start from a script, and the editor of a person's own task, which that leads to.
  import { app } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import OwnTask from "../places/OwnTask.svelte";
  import Script from "../places/Script.svelte";
</script>

{#if app.route.name === "own-task"}{#key app.route.arg}<OwnTask />{/key}
{:else if !onServer()}{#key app.route.arg}<Script />{/key}{/if}
