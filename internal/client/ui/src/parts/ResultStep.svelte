<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { recipients, setRecipients } from "../lib/routine";
  import type { Do, Routine } from "../lib/types";

  /** A routine's "Save or email the result": the table of what the task before it did, as a file or by email. */
  let { result = $bindable(), n, inputs, none = false }: {
    inputs?: Routine["inputs"];
    result: NonNullable<Do["result"]>;
    n: number;
    /** The task before it goes through no list, so it has no table. */
    none?: boolean;
  } = $props();
</script>

<div class="result">
  {#if none}<p class="quiet">{t("The task before it goes through no list, so there will be no result.")}</p>{/if}
  <div class="field">
    <label for={"save-" + n}>{t("Save it by this name")}</label>
    <input class="in" id={"save-" + n} value={result.save || ""} oninput={(e) => (result.save = e.currentTarget.value.trim() || undefined)} placeholder={t("Such as {name}", { name: "leavers" })} autocomplete="off" spellcheck="false" aria-describedby={"save-note-" + n} />
    <span class="quiet" id={"save-note-" + n}>{t("Lower-case letters, digits, - and _. Leave it empty to only email it.")}</span>
  </div>
  <label class="choice"><input type="checkbox" checked={!!result.email} onchange={(e) => { result.email = e.currentTarget.checked || undefined; if (!result.email) result.to = undefined; }} />{t("By email")}</label>
  {#if result.email}
    <input class="in" aria-label={t("Email addresses")} placeholder={t("Addresses, separated by commas. Empty: the addresses in Settings.")}
      value={recipients(result.to, inputs)} onchange={(e) => setRecipients(result, e.currentTarget.value, inputs)} />
  {/if}
  <div class="field">
    <label for={"format-" + n}>{t("Format")}</label>
    <select class="in" id={"format-" + n} value={result.format || "csv"} onchange={(e) => (result.format = e.currentTarget.value === "xlsx" ? "xlsx" : undefined)}>
      <option value="csv">{t("CSV")}</option>
      <option value="xlsx">{t("Excel")}</option>
    </select>
  </div>
  <label class="choice"><input type="checkbox" checked={!!result.as_they_are} onchange={(e) => (result.as_they_are = e.currentTarget.checked || undefined)} />{t("With the values as they are")}</label>
  <p class="quiet">{result.as_they_are ? t("Names, addresses and other details stand in the file as your systems have them.") : t("People's details are replaced by stand-ins in the file.")}</p>
</div>

<style>
  .result{display:flex;flex-direction:column;gap:9px}
  .field{display:flex;flex-direction:column;gap:4px;max-width:420px}
  .field label{font-weight:500}
  .choice{display:flex;align-items:center;gap:8px;cursor:pointer}
</style>
