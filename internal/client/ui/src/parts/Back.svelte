<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { finding } from "../lib/store.svelte";
  import Icon from "./Icon.svelte";
</script>

<a href="#find"><Icon name="back" size={18} />{finding.text ? t("Back to results") : t("Find")}</a>

<style>
  a{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;min-height:44px;margin:-8px 0 -16px;color:var(--text-2);font-size:15px;text-decoration:none}
  a:hover{color:var(--text)}
</style>
