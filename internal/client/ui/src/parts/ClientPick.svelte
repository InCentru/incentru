<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { EVERY, NONE } from "../lib/clients";
  import { t } from "../lib/i18n";
  import { answers, ask, client, showClient } from "../lib/store.svelte";

  /** Which client's systems the screen shows. Nothing is drawn until there is a client. */
  onMount(() => {
    ask("clients", "/api/clients").catch(() => {});
    if (!answers().connections) ask("connections", "/api/connections").catch(() => {});
  });
  const clients = $derived(answers().clients || []);
</script>

{#if clients.length}
  <label class="which">
    <span>{t("Client")}</span>
    <select class="in" value={client()} onchange={(e) => showClient(e.currentTarget.value)}>
      <option value={EVERY}>{t("All clients")}</option>
      {#each clients as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
      <option value={NONE}>{t("No client")}</option>
    </select>
  </label>
{/if}

<style>
  .which{display:flex;align-items:center;gap:8px;color:var(--t2);min-width:0}
  select{width:auto;min-width:0;max-width:240px}
  @media (max-width:640px){.which{width:100%}select{flex:1;max-width:none}}
</style>
