<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** A sentence whose values become, in place, what the AI tool has instead of them. */
  import type { Part } from "../lib/approvals";
  import { t } from "../lib/i18n";
  import { otherwise } from "../places/askSteps";
  import Value from "./Value.svelte";

  let { parts, ai = false, at = 0 }: { parts: Part[]; ai?: boolean; at?: number } = $props();
</script>

{#each parts as p, i (i)}{#if otherwise(p.text, p.seen, p.hidden)}<Value real={p.text} standin={p.hidden ? t("hidden") : p.seen || t("nothing")} {ai} {at} tight />{:else}{p.text}{/if}{/each}
