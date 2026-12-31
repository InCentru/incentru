<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { app } from "../lib/store.svelte";
  import type { ListView } from "../lib/types";
  import { when } from "../lib/when";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import ListRun from "../parts/ListRun.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Wait from "../parts/Wait.svelte";

  let list = $state.raw<ListView>();
  let error = $state("");
  onMount(async () => {
    try {
      list = await get<ListView>(`/api/lists/${encodeURIComponent(app.route.arg || "")}`);
      app.title = list.title;
    } catch (e) {
      error = (e as Error).message;
    }
  });
</script>

{#if list}
  <PageHeader title={list.title} line={[t("For every row of a spreadsheet"), when(list.finished || list.started)].filter(Boolean).join(" · ")} />
  <ListRun bind:list buttons={[{ label: t("Do it for another list"), href: to("task-list", list.task) }]} />
{:else if error}
  <PageHeader title={t("This list is not here")} line={t("Lists are kept for 30 days.")} />
  <ErrorBox text={error} />
{/if}

<Wait on={!list && !error} what={t("Opening this list")} />
