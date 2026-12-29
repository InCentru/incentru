<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import { answerField, reason, shown } from "../lib/suggest";
  import Button from "./Button.svelte";
  import type { Offer } from "./suggestions";

  let { entries = $bindable([]), disabled = false, changed }: {
    entries?: Offer[]; disabled?: boolean; changed?: () => Promise<void>;
  } = $props();
  let busy = $state(false);

  async function answer(e: Offer, choice: "show" | "no") {
    busy = true;
    try {
      await answerField(e, choice);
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
</script>

{#each entries as e (e.connection + ":" + e.field)}
  <section class="suggestion">
    <div class="about">
      <strong>{e.connection} · {#if e.label}{e.label + " "}{/if}<code>{e.field}</code></strong>
      <p>{reason(e)}</p>
      {#if e.why}<blockquote>“{e.why}”</blockquote>{/if}
      {#if shown(e)}
        <p>{shown(e)}</p>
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
