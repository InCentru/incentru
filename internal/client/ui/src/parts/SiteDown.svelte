<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The switch of the routine that tells when a website is down.
  import { t } from "../lib/i18n";
  import ReadySwitch from "./ReadySwitch.svelte";

  let { several = false }: { /** There is more than one website system. */ several?: boolean } = $props();
</script>

<ReadySwitch ready="site_down" what={t("Tell me when the website is down")}
  note={several ? t("For all your websites. Checked every 15 minutes: you are told once when one stops working and once when it is back.")
    : t("Checked every 15 minutes: you are told once when it stops working and once when it is back.")} />
