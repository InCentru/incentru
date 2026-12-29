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
    <Icon name="find" />
    <input id="find-field" type="search" bind:value oninput={() => oninput?.(value.trim())}
      placeholder={t("Find a person, a thing or something to do")} autocomplete="off" spellcheck="false" aria-keyshortcuts="Control+K Meta+K">
    {#if count !== undefined}<span class="count" role="status">{count}</span>{/if}
    <kbd aria-hidden="true">{keys}</kbd>
  </label>
  <Button kind="primary" type="submit">{t("Find")}</Button>
</form>

<style>
  .search{display:flex;flex-wrap:wrap;gap:6px;max-width:720px}
  .field{flex:1 1 280px;min-width:0;display:flex;align-items:center;gap:8px;height:var(--ctl);padding:0 9px;border:1px solid var(--ln2);border-radius:var(--r);color:var(--t3);cursor:text;transition:border-color var(--fast)}
  .field:focus-within{border-color:var(--ac);outline:1px solid var(--ac)}
  input{flex:1;min-width:0;height:100%;padding:0;border:0;background:transparent;color:var(--t1);font-size:var(--f-in);text-overflow:ellipsis;outline:none}
  input::placeholder{color:var(--t3);opacity:1}
  .count{font-size:var(--f-2);white-space:nowrap}
  kbd{color:var(--t3);font-family:var(--mono);font-size:11px;white-space:nowrap}
  @media (max-width:640px){
    kbd{display:none}
    .field{flex-basis:200px}
  }
</style>
