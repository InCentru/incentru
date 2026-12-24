<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { setFilled } from "../lib/picked";
  import { toast } from "../lib/store.svelte";
  import type { TaskWelcome } from "../lib/types";
  import Button from "./Button.svelte";

  /** A text for the new person, to change, copy or send. It holds no password. */
  let { welcome, id }: { welcome: TaskWelcome; id: string } = $props();

  let text = $state(untrack(() => welcome.text));

  async function copy() {
    const copied = await copyText(text);
    toast(copied ? t("Copied") : t("Select the text and copy it yourself."), !copied);
  }
  function send() {
    if (!welcome.send) return;
    setFilled(welcome.send, { subject: welcome.subject, body: text });
    location.hash = "#task/" + encodeURIComponent(welcome.send);
  }
</script>

<section class="welcome" aria-label={t("Welcome message")}>
  <h3><label for={"welcome-" + id}>{t("Welcome message")}</label></h3>
  <p class="quiet">{t("Change it as you like. The passwords are not in it.")}</p>
  <textarea class="in" id={"welcome-" + id} rows="10" bind:value={text}></textarea>
  <div class="buttons">
    <Button onclick={copy}>{t("Copy")}</Button>
    {#if welcome.send}<Button onclick={send}>{t("Send by email")}</Button>{/if}
  </div>
</section>

<style>
  .welcome{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border);border-radius:14px}
  h3{font-size:17px;font-weight:600}
  textarea{width:100%;min-height:220px}
</style>
