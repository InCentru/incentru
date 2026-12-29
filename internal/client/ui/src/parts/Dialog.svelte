<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { tick } from "svelte";
  import { t } from "../lib/i18n";
  import { answer, asking } from "../lib/sure.svelte";
  import Button from "./Button.svelte";
  /** The one question the app asks before something is deleted or taken away. Escape says no. */
  let box = $state<HTMLDialogElement>();
  $effect(() => {
    if (asking.now) tick().then(() => box && !box.open && box.showModal());
  });
</script>

{#if asking.now}
  <dialog bind:this={box} aria-labelledby="sure" onclose={() => answer(false)} onclick={(e) => e.target === box && answer(false)}>
    <div class="inside">
      <p id="sure">{asking.now.text}</p>
      <div class="buttons">
        <Button onclick={() => answer(false)}>{t("Cancel")}</Button>
        <Button kind="primary" onclick={() => answer(true)}>{asking.now.yes}</Button>
      </div>
    </div>
  </dialog>
{/if}

<style>
  dialog{width:440px;max-width:calc(100vw - 32px);margin:96px auto auto;padding:0;border:0;border-radius:10px;background:var(--up);color:var(--t1);box-shadow:var(--sh);animation:ic-in .18s var(--ease) both}
  dialog::backdrop{background:var(--veil);animation:ic-fade var(--fast) ease both}
  .inside{display:flex;flex-direction:column;gap:16px;padding:18px}
  .buttons{justify-content:flex-end}
</style>
