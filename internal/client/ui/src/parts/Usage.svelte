<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { Words } from "../places/usage";
  import Button from "./Button.svelte";

  /** A quiet line about AI usage, with how it was counted behind it, and copy to paste elsewhere. */
  let { words, copy }: { words: Words; copy?: string } = $props();

  async function put() {
    toast((await copyText(copy!)) ? t("Copied") : t("Couldn't copy"), false);
  }
</script>

<details class="fold usage">
  <summary>{words.line}</summary>
  <div class="more">
    {#each words.more as p (p)}<p>{p}</p>{/each}
    {#if copy}<div><Button onclick={put}>{t("Copy")}</Button></div>{/if}
  </div>
</details>

<style>
  .usage{font-size:var(--f-2);color:var(--t2)}
  .more{display:flex;flex-direction:column;gap:6px;max-width:68ch;padding:0 0 6px}
  p{margin:0;line-height:1.5}
</style>
