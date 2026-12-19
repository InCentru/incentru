<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { view } from "../lib/store.svelte";
  import { serverApprovesOnly, viewing } from "../lib/target.svelte";
  /** Says that the screen shows a server, not this computer, with the way back. */
</script>

{#if viewing.server}
  <div class="bar" role="note">
    <p><strong>{t("You're looking at {server}.", { server: viewing.server.name })}</strong> {serverApprovesOnly() ? t("Here you can only see and decide the changes that wait for approval.") : t("What you do here runs on the server.")}</p>
    <button type="button" class="back" onclick={() => view(null)}>{t("Back to this computer")}</button>
  </div>
{/if}

<style>
  .bar{display:flex;flex-wrap:wrap;align-items:center;gap:8px 20px;padding:12px 20px;border:1px solid var(--border-strong);border-radius:14px;background:var(--surface-2)}
  p{flex:1 1 260px;overflow-wrap:anywhere}
  strong{font-weight:600}
  .back{min-height:44px;padding:0;border:0;background:none;color:var(--text);font:inherit;font-weight:500;text-decoration:underline;text-underline-offset:3px;cursor:pointer}
</style>
