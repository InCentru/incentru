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
  import Icon from "../parts/Icon.svelte";
  import ListRun from "../parts/ListRun.svelte";
  import PageHeader from "../parts/PageHeader.svelte";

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

<a class="back" href="#activity"><Icon name="back" size={18} />{t("Activity")}</a>
{#if list}
  <PageHeader title={list.title} line={[t("For every row of a spreadsheet"), when(list.finished || list.started)].filter(Boolean).join(" · ")} />
  <ListRun bind:list buttons={[{ label: t("Do it for another list"), href: to("task-list", list.task) }]} />
{:else if error}
  <PageHeader title={t("This list is not here")} line={t("Lists are kept for 30 days.")} />
  <ErrorBox text={error} />
{/if}

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
</style>
