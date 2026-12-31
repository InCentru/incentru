<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post } from "../lib/api";
  import { locale, t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { toast } from "../lib/store.svelte";
  import type { ReviewSummary } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import { filterName } from "./access";
  import Wait from "../parts/Wait.svelte";

  let list = $state.raw<ReviewSummary[] | null>(null);
  let error = $state("");
  let busy = $state(false);
  /** The review whose deletion waits for a yes. */
  let sure = $state("");

  const load = () => get<ReviewSummary[]>("/api/access/reviews").then((l) => (list = l || []), (e) => (error = (e as Error).message));
  onMount(() => void load());

  async function start() {
    busy = true;
    try {
      location.hash = to("review", (await post<ReviewSummary>("/api/access/reviews", {})).id);
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = false;
  }
  async function remove(id: string) {
    busy = true;
    try {
      await api("DELETE", `/api/access/reviews/${encodeURIComponent(id)}`);
      sure = "";
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    }
    busy = false;
  }
  const day = (iso: string) => new Date(iso).toLocaleDateString(locale(), { dateStyle: "long" });
</script>

<PageHeader title={t("Access reviews")} line={t("Go through who has access, and say of every account whether it stays. The list is kept as it was on the day.")}>
  {#if list?.length}<Button kind="primary" disabled={busy} onclick={start}>{t("Start an access review")}</Button>{/if}
</PageHeader>
{#if error}<ErrorBox text={error} />{/if}

{#if list && !list.length}
  <Empty icon="find" title={t("No access reviews yet")}>
    {t("Start one now, or turn on the routine that makes one every quarter.")}
    {#snippet buttons()}
      <Button kind="primary" disabled={busy} onclick={start}>{t("Start an access review")}</Button>
      <Button href="#routines">{t("Tasks")}</Button>
    {/snippet}
  </Empty>
{:else if list}
  <ul class="lines">
    {#each list as r (r.id)}
      <li>
        <div class="what">
          <a href={to("review", r.id)}>{day(r.made)}</a>
          <span class="quiet">{[filterName(r.filter || "", r.main), ...r.systems].join(" · ")} · {tn(r.accounts, "{n} account", "{n} accounts")}</span>
          <span class="state">
            {#if r.finished}<Dot state="ok" />{t("Finished {when}", { when: day(r.finished) })} · {tn(r.remove, "{n} to remove", "{n} to remove")}
            {:else}<Dot state="warn" />{t("{done} of {n} have an answer", { done: r.keep + r.remove, n: r.accounts })}{/if}
          </span>
        </div>
        <div class="buttons">
          {#if sure === r.id}
            <Button kind="quiet" onclick={() => (sure = "")}>{t("Keep it")}</Button>
            <Button disabled={busy} onclick={() => remove(r.id)}>{t("Delete it for good")}</Button>
          {:else}
            <Button kind="quiet" label={t("Delete the review of {day}", { day: day(r.made) })} onclick={() => (sure = r.id)}>{t("Delete")}</Button>
          {/if}
        </div>
      </li>
    {/each}
  </ul>
{/if}

<Wait on={!list && !error} what={t("Reading your access reviews")} />

<style>
  a:hover{text-decoration:underline}
  .what{flex:1 1 260px;display:flex;flex-direction:column;min-width:0}
  a{font-weight:500;text-decoration:none}
  .quiet{color:var(--t2);font-size:var(--f-2)}
  .state{display:flex;align-items:center;gap:6px}
</style>
