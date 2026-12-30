<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Filling in a task, running it, what it did, and comparing it with the script it replaces.
  import { app } from "../lib/store.svelte";
  import Beside from "../places/Beside.svelte";
  import CopySafely from "../places/CopySafely.svelte";
  import List from "../places/List.svelte";
  import OpenTask from "../places/OpenTask.svelte";
  import Run from "../places/Run.svelte";
  import TaskFlow from "../places/TaskFlow.svelte";
  import TaskList from "../places/TaskList.svelte";
</script>

{#if app.route.name === "task"}{#key app.route.arg}<TaskFlow />{/key}
{:else if app.route.name === "beside"}{#key app.route.arg}<Beside />{/key}
{:else if app.route.name === "task-list"}{#key app.route.arg}<TaskList />{/key}
{:else if app.route.name === "list"}{#key app.route.arg}<List />{/key}
{:else if app.route.name === "run"}{#key app.route.arg}<Run />{/key}
{:else if app.route.name === "open-task"}<OpenTask />
{:else if app.route.name === "copy"}<CopySafely />{/if}
