<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tx } from "../lib/i18n";
  import { appLink, elsewhere, phone, wasPhone } from "../lib/session";
  import { app } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Logo from "./Logo.svelte";
  import Rich from "./Rich.svelte";

  // A link from a message names a page: the app opens it without a new link.
  const inApp = phone() || wasPhone() || elsewhere() ? "" : appLink(location.hash);
</script>

{#snippet command()}<span class="mono">{"incentru"}</span>{/snippet}

<main class="gate">
  <Logo size={56} />
  <p>
    {#if phone() || wasPhone()}
      {t("This phone is signed out. On your computer, open Settings and show a new code for your phone.")}
    {:else if elsewhere()}
      {t("To open the Client on this device, make a new link or code in Settings on the computer that runs incentru. Each one works once.")}
    {:else}
      <Rich parts={tx("Open InCentru from your computer's menu, or run {command}, to open the Client. Each link works once.", { command })} />
    {/if}
  </p>
  {#if inApp}<div><Button kind="primary" href={inApp}>{t("Open in the incentru app")}</Button></div>{/if}
  {#if app.gateError}<ErrorBox text={app.gateError} />{/if}
</main>

<style>
  .gate{display:flex;flex-direction:column;gap:20px;max-width:560px;margin:18vh auto 0;padding:0 24px;font-size:18px;line-height:1.6}
</style>
