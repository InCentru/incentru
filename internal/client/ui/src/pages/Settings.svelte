<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Settings and its pages.
  import { app } from "../lib/store.svelte";
  import AITools from "../places/AITools.svelte";
  import Cloud from "../places/Cloud.svelte";
  import Data from "../places/Data.svelte";
  import Help from "../places/Help.svelte";
  import Notifications from "../places/Notifications.svelte";
  import Privacy from "../places/Privacy.svelte";
  import Safety from "../places/Safety.svelte";
  import Server from "../places/Server.svelte";
  import Settings from "../places/Settings.svelte";
</script>

{#if app.route.name === "settings"}{#key app.route.arg}<Settings />{/key}
{:else if app.route.name === "safety"}<Safety />
{:else if app.route.name === "notifications"}<Notifications />
{:else if app.route.name === "privacy"}{#key app.route.arg}<Privacy />{/key}
{:else if app.route.name === "ai-tools"}<AITools />
{:else if app.route.name === "data"}{#key app.route.arg}<Data />{/key}
{:else if app.route.name === "server"}<Server />
{:else if app.route.name === "cloud"}<Cloud />
{:else if app.route.name === "health"}<Help />{/if}
