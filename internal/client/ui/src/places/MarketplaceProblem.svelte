<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import Button from "../parts/Button.svelte";
  import type { Marketplace } from "./marketplace.svelte";
  import Wait from "../parts/Wait.svelte";

  let { market }: { market: Marketplace } = $props();
</script>

<div>
  <span role="status">{t("The marketplace couldn't be read just now, so only what comes with incentru is listed.")}</span>
  <Button size="small" disabled={market.loading} onclick={() => market.load()}>{market.loading ? t("Working…") : t("Try again")}</Button>
  <Wait on={market.loading} what={t("Looking in the marketplace")} />
</div>

<style>
  div{display:flex;flex-wrap:wrap;align-items:center;gap:6px 12px;color:var(--t2)}
</style>
