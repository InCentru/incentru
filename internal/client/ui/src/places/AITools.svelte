<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import HereOnly from "../parts/HereOnly.svelte";
  import PageHeader from "../parts/PageHeader.svelte";

  interface Tool {
    id: string;
    name: string;
    snippet: string;
    can_write: boolean;
    installed: boolean;
    configured: boolean;
    restart?: string;
  }
  interface Config {
    tools: Tool[] | null;
    instructions: string;
  }

  let config = $state<Config | null>(null);
  let error = $state("");
  let busy = $state("");
  let said = $state<Record<string, string[]>>({});
  let failed = $state<Record<string, string>>({});
  let other = $state("");

  const tools = $derived(config?.tools ?? []);
  const found = $derived(tools.filter((x) => x.installed || x.configured));
  const shown = $derived(tools.find((x) => x.id === other) ?? tools[0]);

  async function load() {
    try {
      config = await get<Config>("/api/mcp");
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(load);

  /** Asks incentru to add itself to the tool, and shows what it did. */
  async function add(tool: Tool) {
    busy = tool.id;
    failed[tool.id] = "";
    try {
      const r = await post<{ messages: string[] | null }>("/api/mcp/setup", { id: tool.id, project: "", rules: true });
      said[tool.id] = r.messages || [];
      toast(said[tool.id][0] || t("Done"));
      await load();
    } catch (e) {
      failed[tool.id] = (e as Error).message;
    } finally {
      busy = "";
    }
  }

  async function copy(text: string) {
    const copied = await copyText(text);
    toast(copied ? t("Copied") : t("Select the text and copy it yourself."), !copied);
  }
</script>

<PageHeader title={t("AI tools")} line={t("incentru works without one. Add it to an AI tool to let the tool use your systems while it sees only stand-ins.")} />

{#if onServer()}
  <HereOnly />
{:else}

  {#if error}
    <ErrorBox text={error} />
  {:else if !config}
    <p class="quiet">{t("Loading…")}</p>
  {:else}
    {#if found.length}
      <section class="panel" aria-labelledby="found">
        <h2 id="found">{t("Found on this computer")}</h2>
        {#each found as tool (tool.id)}
          <div class="row">
            <div class="grow">
              <strong>{tool.name}</strong>
              <span class="state"><Dot state={tool.configured ? "ok" : "warn"} />{tool.configured ? t("incentru is added") : t("incentru is not added yet")}</span>
              {#each said[tool.id] ?? [] as m}<p class="quiet">{m}</p>{/each}
              {#if tool.configured && tool.restart}<p class="quiet">{tool.restart}</p>{/if}
              {#if failed[tool.id]}<ErrorBox text={failed[tool.id]} />{/if}
            </div>
            {#if !tool.configured}
              <Button kind="primary" disabled={!!busy || !tool.can_write} onclick={() => add(tool)}>{t("Add incentru to it")}</Button>
            {:else}
              <Button disabled={!!busy || !tool.can_write} onclick={() => add(tool)}>{t("Add incentru to it")}</Button>
            {/if}
          </div>
        {/each}
      </section>
    {:else}
      <p class="quiet">{t("No AI tool found on this computer.")}</p>
    {/if}

    {#if shown}
      <section class="panel" aria-labelledby="other">
        <h2 id="other">{t("Any other tool that speaks MCP")}</h2>
        <p class="quiet">{t("Pick your tool, copy this setup and paste it where the tool keeps its settings.")}</p>
        <select class="in" aria-label={t("AI tool")} value={shown.id} onchange={(e) => (other = e.currentTarget.value)}>
          {#each tools as tool (tool.id)}<option value={tool.id}>{tool.name}</option>{/each}
        </select>
        <pre>{shown.snippet}</pre>
        <div class="buttons"><Button onclick={() => copy(shown.snippet)}>{t("Copy the setup")}</Button></div>
        <p class="quiet">{t("Then ask it: “What can you reach through incentru?”")}</p>
      </section>
    {/if}

    <p><a href="#sessions">{t("See what AI tools did")}</a></p>
  {/if}
{/if}

<style>
  strong{font-weight:500}
  .panel{max-width:760px}
  .row{display:flex;align-items:center;gap:12px;flex-wrap:wrap;padding:8px 0;border-top:1px solid var(--ln)}
  .grow{flex:1;min-width:200px;display:flex;flex-direction:column;gap:1px}
  .state{display:inline-flex;align-items:center;gap:7px;color:var(--t2)}
  .in{max-width:320px}
  pre{padding:9px 11px;border-radius:var(--r);background:var(--btn);font-size:var(--f-2);overflow:auto;white-space:pre-wrap;overflow-wrap:anywhere}
</style>
