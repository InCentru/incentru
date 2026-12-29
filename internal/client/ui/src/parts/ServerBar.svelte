<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { view } from "../lib/store.svelte";
  import { serverApprovesOnly, viewing } from "../lib/target.svelte";
  import Button from "./Button.svelte";
  import Strip from "./Strip.svelte";
  /** Says that the screen shows a server, not this computer, with the way back. */
</script>

{#if viewing.server}
  <Strip state="none" role="note">
    <strong>{t("You're looking at {server}.", { server: viewing.server.name })}</strong> {serverApprovesOnly() ? t("Here you can only see and decide the changes that wait for approval.") : t("What you do here runs on the server.")}
    {#snippet buttons()}<Button size="small" onclick={() => view(null)}>{t("Back to this computer")}</Button>{/snippet}
  </Strip>
{/if}
