<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { RoutineRun } from "../lib/types";
  import { when } from "../lib/when";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import ReportPage from "./ReportPage.svelte";
  import SaveCopy from "./SaveCopy.svelte";
  import Wait from "./Wait.svelte";

  /** The reports a run made, a line for each client: to see, to save and to send again. */
  let { run = $bindable() }: { run: RoutineRun } = $props();
  let sending = $state("");
  let failed = $state<Record<string, string>>({});

  const sentence = (s: string) => s.charAt(0).toLocaleUpperCase() + s.slice(1);
  async function send(client: string) {
    sending = client;
    delete failed[client];
    try {
      run = await post<RoutineRun>(`/api/routine-runs/${encodeURIComponent(run.id)}/reports/${encodeURIComponent(client)}/send`);
      toast(t("Sent."));
    } catch (e) {
      failed[client] = sentence((e as Error).message);
    }
    sending = "";
  }
</script>

<ul>
  {#each run.reports || [] as r (r.client)}
    <li>
      <details class="fold">
        <summary>
          <span class="name">{r.name}</span>
          <span class="quiet"><Dot state={r.problem ? "bad" : "ok"} />{r.problem ? sentence(r.problem) : (r.sent ? t("Sent to {to} {when}", { to: r.to.join(", "), when: when(r.sent) }) : "")}</span>
        </summary>
        {#if r.page}<ReportPage page={r.page} />{/if}
        {#if failed[r.client]}<ErrorBox text={failed[r.client]} />{/if}
        <div class="buttons">
          {#if r.page}<Button disabled={!!sending || run.state === "running"} label={t("Send {name} its report again", { name: r.name })} onclick={() => send(r.client)}>{sending === r.client ? t("Working…") : t("Send again")}</Button>{/if}
          {#if r.copy}<SaveCopy source={{ list: r.copy }} label={t("Save the report without names")} />{/if}
        </div>
        <Wait on={sending === r.client} what={t("Sending {name} its report", { name: r.name })} />
      </details>
    </li>
  {/each}
</ul>

<style>
  li + li{border-top:1px solid var(--ln)}
  .name{font-weight:500;overflow-wrap:anywhere}
  summary .quiet{display:flex;align-items:baseline;gap:7px;font-weight:400;overflow-wrap:anywhere}
  details[open]{padding-bottom:10px}
  .buttons{padding-top:10px}
</style>
