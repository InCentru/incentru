<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** A hidden field the AI tool needed while it worked: show it to the AI, or keep it hidden. */
  import { t } from "../lib/i18n";
  import { answerField, reason, shown, type Suggestion } from "../lib/suggest";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  let { field }: { field: Suggestion } = $props();
  let busy = $state(false);
  let error = $state("");
  let said = $state("");

  async function answer(choice: "show" | "no") {
    busy = true;
    error = "";
    try {
      await answerField(field, choice);
      said = choice === "show" ? t("Saved. Your AI gets this from its next call.") : t("It stays hidden.");
    } catch (e) {
      error = (e as Error).message;
    }
    busy = false;
  }
</script>

<section class="field" aria-label={t("A field your AI needed")}>
  <div class="about">
    <p><strong>{field.connection} · {#if field.label}{field.label + " "}{/if}<code>{field.field}</code></strong></p>
    <p class="quiet" aria-live="polite">{said || [reason(field), shown(field)].filter(Boolean).join(" ")}</p>
    {#if field.why && !said}<p class="quiet">“{field.why}”</p>{/if}
    {#if error}<ErrorBox text={error} />{/if}
  </div>
  {#if !said}
    <div class="buttons">
      <Button disabled={busy} onclick={() => answer("no")}>{t("Keep it hidden")}</Button>
      <Button kind="primary" disabled={busy} onclick={() => answer("show")}>{t("Show it to your AI")}</Button>
    </div>
  {/if}
</section>

<style>
  .field{display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px;padding:12px 14px;border-radius:8px;background:var(--btn);overflow-wrap:anywhere}
  .about{flex:1 1 300px;min-width:0;display:flex;flex-direction:column;gap:2px}
  strong{font-weight:500}
</style>
