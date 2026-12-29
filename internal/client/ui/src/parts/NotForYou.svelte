<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Shown instead of a screen the rules about who may do what keep from this person.
  import { t } from "../lib/i18n";
  import { mayUse, onServer, rights, viewing } from "../lib/target.svelte";
  import PageHeader from "./PageHeader.svelte";

  let { title }: { title: string } = $props();
  const unknown = $derived(!mayUse());
</script>

{#if unknown}
  <PageHeader title={t("You don't have access here yet")}
    line={rights.now.person ? undefined : t("The people who look after incentru decide who may do what here, and they have not added you yet. Ask them for access.")} />
  {#if onServer()}<p>{t("This is about {name}. Your other systems are not affected.", { name: viewing.server?.name || "" })}</p>{/if}
{:else}
  <PageHeader {title} line={t("Only the people who look after incentru can do this.")} />
{/if}
