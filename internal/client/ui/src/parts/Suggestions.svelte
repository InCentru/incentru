<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import type { Offer } from "./suggestions";

  let { entries = $bindable([]), disabled = false, changed }: {
    entries?: Offer[]; disabled?: boolean; changed?: () => Promise<void>;
  } = $props();
  let busy = $state(false);

  async function answer(e: Offer, choice: "show" | "no") {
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

  function reason(e: Offer) {
    const field = e.label || e.field;
    switch (e.moment) {
      case "count": return t("Your AI tried to count by {field}.", { field });
      case "pick": return t("Your AI tried to pick records by {field}.", { field });
      case "job": return t("Your AI wrote a job that uses {field}. Only you can start it while this field is hidden.", { field });
      case "not_found": return t("Your AI tried a value for {field} and found nothing.", { field });
      case "asked": return t("Your AI asked to see {field}.", { field });
      default: return e.check
        ? t("Your AI works better if it sees {field}. Check that its values say nothing about a person.", { field })
        : t("Your AI works better if it sees {field}. It says nothing about a person.", { field });
    }
  }
</script>

{#each entries as e (e.connection + ":" + e.field)}
  <section class="suggestion">
    <div class="about">
      <strong>{e.connection} · {#if e.label}{e.label + " "}{/if}<code>{e.field}</code></strong>
      <p>{reason(e)}</p>
      {#if e.why}<blockquote>“{e.why}”</blockquote>{/if}
      {#if e.values?.length}
        <p>{t("It would get: {values} ({total} in all)", { values: e.values.join(", "), total: String(e.total) })}</p>
      {:else if e.examples?.length}
        <p>{t("You see {value}. Your AI sees [value 1] until you show it.", { value: e.examples[0] })}</p>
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
  .suggestion{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px 16px;padding:12px 14px;border-radius:var(--r);background:var(--btn);overflow-wrap:anywhere}
  p,blockquote{margin:2px 0 0;color:var(--t2)}
  blockquote{padding-left:8px;border-left:2px solid var(--ln2)}
</style>
