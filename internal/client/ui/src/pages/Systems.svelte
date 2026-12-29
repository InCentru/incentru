<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The systems, one of them, the forms that add one, and the clients they belong to.
  import { app } from "../lib/store.svelte";
  import AddSites from "../places/AddSites.svelte";
  import AddSystem from "../places/AddSystem.svelte";
  import Clients from "../places/Clients.svelte";
  import OneClient from "../places/OneClient.svelte";
  import SetUp from "../places/SetUp.svelte";
  import System from "../places/System.svelte";
  import Systems from "../places/Systems.svelte";
</script>

{#if app.route.name === "systems"}<Systems />
{:else if app.route.name === "add-sites"}<AddSites />
{:else if app.route.name === "client" && app.route.arg}{#key app.route.arg}<OneClient />{/key}
{:else if app.route.name === "clients" || app.route.name === "client"}<Clients />
{:else if app.route.name === "connections"}<System />
{:else if app.route.name === "connect" && app.route.arg}<SetUp />
{:else if app.route.name === "connect"}<AddSystem />{/if}
