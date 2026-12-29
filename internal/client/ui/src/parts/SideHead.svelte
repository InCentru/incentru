<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  import { t } from "../lib/i18n";
  /** The top of what stands beside a page: what it is, and the way to its own page. */
  let { title, line, above, href, picture }: { title: string; line?: string; above?: string; href?: string; picture?: Snippet } = $props();
</script>

<header>
  {@render picture?.()}
  <div class="words">
    {#if above}<p>{above}</p>{/if}
    <h2 id="side-title" tabindex="-1">{title}</h2>
    {#if line}<p>{line}</p>{/if}
  </div>
</header>
{#if href}<p class="page"><a {href}>{t("Open its page")}</a></p>{/if}

<style>
  /* Close stands in the corner, over the end of this line. */
  header{display:flex;align-items:center;gap:10px;min-height:var(--ctl-s);padding-right:64px}
  .words{min-width:0;display:flex;flex-direction:column;gap:2px}
  h2{font-size:var(--f-t);line-height:1.35}
  h2:focus{outline:none}
  p{color:var(--t2)}
  .page a{color:var(--acl);font-weight:500;text-decoration:none}
  .page a:hover{text-decoration:underline}
</style>
