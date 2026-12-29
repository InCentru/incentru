<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // One session of an AI tool.
  import { app } from "../lib/store.svelte";
  import Session from "../places/Session.svelte";
</script>

{#key app.route.arg}<Session />{/key}
