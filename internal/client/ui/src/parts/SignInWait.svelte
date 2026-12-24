<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { makesPassword, whatToDo } from "../lib/signin";
  import Button from "./Button.svelte";

  /** What the person does on the page a sign-in opened, and the way out when that page is of no use: a site that shows an error sends nothing back. */
  let { system, byHand = "", onstop }: {
    system: { sign_in_type?: string };
    /** The words of the button that stops waiting, where the person can type the sign-in details instead. */
    byHand?: string;
    onstop: () => void;
  } = $props();
</script>

<div class="wait" role="status">
  <p>{whatToDo(system)}</p>
  {#if makesPassword(system)}
    <Button onclick={onstop}>{byHand || t("Stop waiting")}</Button>
  {/if}
</div>

<style>
  .wait{display:grid;gap:10px;justify-items:start}
  p{margin:0;font-size:14px;line-height:1.45;color:var(--text-2)}
</style>
