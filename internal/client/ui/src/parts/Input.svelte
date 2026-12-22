<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { FindItem, TaskInput } from "../lib/types";
  import Pick from "./Pick.svelte";
  import Switch from "./Switch.svelte";

  /** One thing a task asks for, drawn for its type. A picked person or thing is kept as Find gave it. */
  let { input, value = $bindable(), id }: { input: TaskInput; value?: unknown; id: string } = $props();

  const str = (v: unknown) => (v === undefined || v === null ? "" : String(v));
</script>

<div class="field">
  {#if input.type !== "yes_no"}
    <label for={id}>{input.label}{#if !input.required}<span class="tag">{"\u00a0· "}{t("optional")}</span>{/if}</label>
  {/if}
  {#if input.pick}
    <Pick {id} kind={input.pick} label={input.label} bind:value={value as FindItem | null} />
  {:else if input.type === "yes_no"}
    <div class="switch"><Switch label={input.label} on={value === true} onchange={(on) => (value = on)} /><span>{input.label}</span></div>
  {:else if input.type === "choice" || input.type === "period"}
    <select class="in" {id} value={str(value)} onchange={(e) => (value = e.currentTarget.value)}>
      {#if !input.required || !value}<option value="">{t("Choose…")}</option>{/if}
      {#each input.options || [] as o (o.value)}<option value={o.value}>{o.label || o.value}</option>{/each}
    </select>
  {:else if input.type === "long_text" || input.type === "list"}
    <textarea class="in" {id} value={str(value)} oninput={(e) => (value = e.currentTarget.value)}></textarea>
    {#if input.type === "list"}<span class="help">{t("One on each line.")}</span>{/if}
  {:else}
    <input class="in" {id} autocomplete="off" value={str(value)} oninput={(e) => (value = e.currentTarget.value)}
      type={input.type === "number" ? "number" : input.type === "date" ? "date" : input.type === "datetime" ? "datetime-local" : input.type === "password" ? "password" : "text"} />
  {/if}
  {#if input.help}<span class="help">{input.help}</span>{/if}
</div>

<style>
  .field{display:flex;flex-direction:column;gap:8px;align-items:flex-start;max-width:640px}
  label{font-size:16px;font-weight:500}
  .tag{color:var(--text-2);font-weight:400}
  .help{font-size:14px;color:var(--text-2)}
  .switch{display:flex;align-items:center;gap:14px}
</style>
