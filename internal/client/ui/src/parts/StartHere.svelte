<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { redraw, tryCompany } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import IconBox from "./IconBox.svelte";
  import Tile from "./Tile.svelte";
  import Wait from "./Wait.svelte";
  /** The ways to start while incentru looks after no system. */
  let busy = $state(false);
  let failed = $state("");
  async function company() {
    busy = true;
    failed = "";
    try {
      await tryCompany();
      redraw();
    } catch (e) {
      failed = (e as Error).message;
    }
    busy = false;
  }
</script>

<section aria-labelledby="start">
  <h2 id="start">{t("Look after all your systems from one place.")}</h2>
  {#if onServer()}
    <p>{t("Find people, fix accounts and get told when something needs you. Your sign-ins and data stay on this server. It works with or without an AI tool.")}</p>
  {:else}
    <p>{t("Find people, fix accounts and get told when something needs you. Your sign-ins and data stay on this computer. It works with or without an AI tool.")}</p>
  {/if}
  <div class="choices">
    <Tile href="#start/quick" title={t("Quick start")}>
      {#snippet picture()}<IconBox name="start" />{/snippet}
      {#snippet line()}{t("3 questions, about 2 minutes. You can change everything later.")}{/snippet}
    </Tile>
    <Wait on={busy} what={t("Starting the systems of Example Org")} />
    <Tile onclick={company} disabled={busy} title={busy ? t("Working…") : t("Try it on a made-up company first")}>
      {#snippet picture()}<IconBox name="company" />{/snippet}
      {#snippet line()}{t("Invented people, tickets, laptops, a chat, files, a website and a shop. Nothing real is touched.")}{/snippet}
    </Tile>
    <Tile href="#data/import" title={t("Bring my setup from another computer")}>
      {#snippet picture()}<IconBox name="box" />{/snippet}
      {#snippet line()}{t("Open the file you saved, with its passphrase.")}{/snippet}
    </Tile>
  </div>
  {#if failed}<ErrorBox text={failed} />{/if}
</section>

<style>
  section{display:flex;flex-direction:column;gap:6px;max-width:620px}
  p{color:var(--t2)}
  .choices{display:grid;gap:0 20px;margin-top:6px}
</style>
