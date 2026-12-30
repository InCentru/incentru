<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Routines, and the editor of a routine.
  import { app } from "../lib/store.svelte";
  import RoutineEditor from "../places/Routine.svelte";
</script>

{#key app.route.arg}<RoutineEditor />{/key}
