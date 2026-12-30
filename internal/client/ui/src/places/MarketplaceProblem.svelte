<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import Button from "../parts/Button.svelte";
  import type { Marketplace } from "./marketplace.svelte";

  let { market }: { market: Marketplace } = $props();
</script>

<span role="status">{t("The marketplace couldn't be read just now, so only what comes with incentru is listed.")}</span>
<Button size="small" disabled={market.loading} onclick={() => market.load()}>{t("Try again")}</Button>
