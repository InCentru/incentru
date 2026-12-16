<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { t } from "../lib/i18n";
  import { answers, keep, refreshOverview, toast } from "../lib/store.svelte";
  import type { Connection, Connector } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import { toolName } from "./home";

  // The cache keeps no requests, so the connectors count only once they are asked for anew.
  let connectors = $state.raw<Connector[]>([]);
  let error = $state("");
  onMount(async () => {
    try {
      const o = await refreshOverview();
      if (!o.ai_used) return;
      const [connections, all] = await Promise.all([get<Connection[]>("/api/connections"), get<Connector[]>("/api/connectors")]);
      keep({ connections, connectors: all });
      connectors = all;
    } catch (e) {
      error = (e as Error).message;
    }
  });

  const tool = $derived(toolName(answers().overview?.ai_tool));
  const groups = $derived(
    (answers().connections || []).map((c) => {
      const info = connectors.find((x) => x.key === c.connector);
      return {
        name: c.name, connector: c.connector, logo: c.logo || info?.logo,
        requests: (info?.tasks || []).map((k) => ({ ...k, request: k.request.replaceAll("{system}", c.name) })),
      };
    }).filter((g) => g.requests.length),
  );

  async function copy(e: MouseEvent, text: string) {
    const row = (e.currentTarget as HTMLElement).closest("li")?.querySelector("p");
    try {
      await navigator.clipboard.writeText(text);
      toast(t("Copied. Paste it into {tool}.", { tool }));
    } catch {
      if (row) getSelection()?.selectAllChildren(row);
      toast(t("Copying was blocked. The text is selected: press Ctrl+C."), true);
    }
  }
</script>

<PageHeader title={t("Tasks")} line={t("Everyday jobs in your systems, each one a few clicks.")} />

<Empty icon="task" title={t("Tasks will appear here")}>
  {t("A task is a job incentru does for you, such as turning off an account or checking who can open shared files. It will show what changes before it does anything.")}
</Empty>

{#if error}<ErrorBox text={error} />{/if}

{#if groups.length}
  <section aria-labelledby="ask">
    <h2 id="ask">{t("Things you can ask your AI tool")}</h2>
    <p class="note">{t("Copy a request and paste it into {tool}. Change the names to your own.", { tool })}</p>
    {#each groups as group (group.name)}
      <div class="group">
        <h3><Mark url={group.logo} label={group.connector} />{group.name}</h3>
        <ul>
          {#each group.requests as request (request.key)}
            <li>
              <div class="what">
                <strong>{request.title}</strong>
                <p>{request.request}</p>
                {#if request.changes && answers().overview?.approve_changes}<span class="note">{t("Changes something: you approve it first.")}</span>{/if}
              </div>
              <Button onclick={(e) => copy(e, request.request)}>{t("Copy")}</Button>
            </li>
          {/each}
        </ul>
      </div>
    {/each}
  </section>
{/if}

<style>
  section{display:flex;flex-direction:column;gap:14px}
  h2{font-size:20px;font-weight:600}
  .note{color:var(--text-2);font-size:15px}
  .group{border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  h3{display:flex;align-items:center;gap:12px;padding:16px 20px;font-size:17px;font-weight:600}
  li{display:flex;flex-wrap:wrap;align-items:center;gap:12px 20px;padding:16px 20px;border-top:1px solid var(--border)}
  .what{flex:1 1 300px;min-width:0;display:flex;flex-direction:column;gap:4px;overflow-wrap:anywhere}
  .what strong{font-weight:500}
  .what p{color:var(--text-2);font-size:15px}
</style>
