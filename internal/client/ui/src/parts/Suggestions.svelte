<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import Button from "./Button.svelte";

  interface Entry {
    connection: string; field: string; moment: string; action?: string; examples?: string[]; why?: string;
  }
  let { connection = "", field = "", disabled = false, changed }: {
    connection?: string; field?: string; disabled?: boolean; changed?: () => Promise<void>;
  } = $props();
  let entries = $state<Entry[]>([]);
  let busy = $state(false);
  onMount(async () => {
    if (onServer()) return;
    const all = await get<Entry[]>("/api/suggestions" + (connection ? "?connection=" + encodeURIComponent(connection) : "")).catch(() => []);
    entries = (all || []).filter((e) => !field || e.field === field).slice(0, 2);
  });

  async function answer(e: Entry, choice: "show" | "no") {
    busy = true;
    try {
      await post("/api/suggestions", { connection: e.connection, field: e.field, answer: choice });
      entries = entries.filter((other) => other !== e);
      if (choice === "show") {
        await changed?.();
        toast(t("Saved. Your AI gets this from its next call."));
      }
    } catch (error) {
      toast((error as Error).message, true);
    } finally {
      busy = false;
    }
  }

  function example(field: string) {
    const values: Record<string, string> = { status: "open", state: "active", type: "ticket", priority: "high", stage: "pending", kind: "request", category: "support", department: "Sales", created: "2026-03-01", registered: "2026-03-01", count: "12", total: "24" };
    return Object.hasOwn(values, field) ? values[field] : "";
  }

  function reason(e: Entry) {
    switch (e.moment) {
      case "count": return t("Your AI tried to count by {field}.", { field: e.field });
      case "pick": return t("Your AI tried to pick records by {field}.", { field: e.field });
      case "job": return t("Your AI wrote a job that uses {field}. Only you can start it while this field is hidden.", { field: e.field });
      case "not_found": return t("Your AI tried a value for {field} and found nothing.", { field: e.field });
      case "asked": return t("Your AI asked to see {field}.", { field: e.field });
      default: return t("Your AI works better if it sees {field}. It says nothing about a person.", { field: e.field });
    }
  }
</script>

{#each entries as e (e.connection + ":" + e.field)}
  <section class="suggestion">
    <div class="about">
      <strong>{e.connection} · <code>{e.field}</code></strong>
      <p>{reason(e)}</p>
      {#if e.why}<blockquote>“{e.why}”</blockquote>{/if}
      {#if e.examples?.length}
        <p>{t("You see {value}. Your AI sees [value 1] until you show it.", { value: e.examples[0] })}</p>
      {:else if e.moment !== "added" && example(e.field)}
        <p>{t("For example, your AI could see “{value}” instead of [value 1].", { value: example(e.field) })}</p>
      {/if}
    </div>
    <div class="buttons">
      <Button kind="primary" disabled={busy || disabled} onclick={() => answer(e, "show")}>{t("Show")}</Button>
      <Button kind="quiet" disabled={busy || disabled} onclick={() => answer(e, "no")}>{t("No thanks")}</Button>
    </div>
  </section>
{/each}

<style>
  .about{flex:1 1 300px;min-width:0}
  strong{font-weight:500}
  .suggestion{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 16px;padding:12px 14px;border-radius:var(--r);background:var(--btn);overflow-wrap:anywhere;animation:ic-in var(--in) var(--ease) both}
  p,blockquote{margin:2px 0 0;color:var(--t2)}
  blockquote{padding-left:8px;border-left:2px solid var(--ln2)}
</style>
