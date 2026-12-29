<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Find, who has access, and the reviews of it.
  import { app } from "../lib/store.svelte";
  import Access from "../places/Access.svelte";
  import Find from "../places/Find.svelte";
  import Review from "../places/Review.svelte";
  import Reviews from "../places/Reviews.svelte";
</script>

{#if app.route.name === "find"}<Find />
{:else if app.route.name === "people"}<Access />
{:else if app.route.name === "reviews"}<Reviews />
{:else if app.route.name === "review"}{#key app.route.arg}<Review />{/key}{/if}
