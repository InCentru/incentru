<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import Button from "./Button.svelte";
  import Icon from "./Icon.svelte";
  let { value = $bindable(""), count, onsearch, oninput }: {
    value?: string;
    /** How many were found, in words. */
    count?: string;
    onsearch: (text: string) => void;
    oninput?: (text: string) => void;
  } = $props();
  const keys = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘K" : "Ctrl K";
</script>

<form class="search" role="search" onsubmit={(e) => { e.preventDefault(); onsearch(value.trim()); }}>
  <label class="field">
    <span class="sr">{t("Find")}</span>
    <Icon name="find" size={22} />
    <input id="find-field" type="search" bind:value oninput={() => oninput?.(value.trim())}
      placeholder={t("Find a person, order, page, file or ticket")} autocomplete="off" spellcheck="false" aria-keyshortcuts="Control+K Meta+K">
    {#if count !== undefined}<span class="count" role="status">{count}</span>{/if}
    <kbd aria-hidden="true">{keys}</kbd>
  </label>
  <Button kind="primary" size="large" type="submit">{t("Find")}</Button>
</form>

<style>
  .search{display:flex;flex-wrap:wrap;gap:12px}
  .field{flex:1 1 320px;min-width:0;display:flex;align-items:center;gap:14px;height:64px;padding:0 20px;border:1px solid var(--border);border-radius:14px;background:var(--surface);color:var(--text-2);cursor:text}
  .field:focus-within{border-color:var(--focus);outline:1px solid var(--focus)}
  input{flex:1;min-width:0;height:100%;padding:0;border:0;background:transparent;color:var(--text);font-size:18px;text-overflow:ellipsis;outline:none}
  input::placeholder{color:var(--text-2);opacity:1}
  .count{font-size:14px;white-space:nowrap}
  kbd{padding:3px 8px;border:1px solid var(--border);border-radius:6px;font-family:var(--mono);font-size:13px;white-space:nowrap}
  @media (max-width:640px){
    kbd{display:none}
    .field{flex-basis:200px;height:56px;padding:0 16px}
    .search :global(.button){min-height:56px;padding:0 20px}
  }
</style>
