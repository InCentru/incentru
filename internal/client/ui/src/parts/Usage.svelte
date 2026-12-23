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

<details class="usage">
  <summary>{words.line}</summary>
  <div class="more">
    {#each words.more as p (p)}<p>{p}</p>{/each}
    {#if copy}<div><Button onclick={put}>{t("Copy")}</Button></div>{/if}
  </div>
</details>

<style>
  .usage{font-size:14px;color:var(--text-2)}
  summary{min-height:44px;padding:11px 0;line-height:22px;cursor:pointer}
  .more{display:flex;flex-direction:column;gap:8px;max-width:68ch;padding:0 0 8px}
  p{margin:0;line-height:1.5}
  .more :global(.button){min-height:44px;padding:4px 16px;font-size:15px}
</style>
