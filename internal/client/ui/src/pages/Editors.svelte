<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Routines, and the editors of a routine and of a task.
  import { app } from "../lib/store.svelte";
  import OwnTask from "../places/OwnTask.svelte";
  import RoutineEditor from "../places/Routine.svelte";
  import Routines from "../places/Routines.svelte";
</script>

{#if app.route.name === "routines"}<Routines />
{:else if app.route.name === "routine"}{#key app.route.arg}<RoutineEditor />{/key}
{:else if app.route.name === "own-task"}{#key app.route.arg}<OwnTask />{/key}{/if}
