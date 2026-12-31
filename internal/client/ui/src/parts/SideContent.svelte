<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Side } from "../lib/store.svelte";
  import Person from "../places/Person.svelte";
  import Thing from "../places/Thing.svelte";
  import Brief from "./Brief.svelte";
  import DoingPane from "./DoingPane.svelte";

  /** What stands beside the page. It is a part of its own, because no page needs it to open. */
  let { side }: { side: Side } = $props();
</script>

{#if side.kind === "person"}<Person id={side.id} pane />
{:else if side.kind === "thing"}<Thing id={side.id} pane />
{:else if side.kind === "doing"}<DoingPane />
{:else}{#key side.kind + "/" + side.id}<Brief {side} />{/key}{/if}
