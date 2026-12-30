<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import PageHeader from "./PageHeader.svelte";
  import SideHead from "./SideHead.svelte";
  /** A page whose person or thing can't be shown, and the way to look for it again. */
  let { title, error, pane = false }: { title: string; error: string; pane?: boolean } = $props();
  async function refresh() {
    try {
      await post("/api/index/refresh");
      toast(t("incentru is looking through your systems now. Search again in a moment."));
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
</script>

{#if pane}<SideHead {title} />{:else}<PageHeader {title} />{/if}
<ErrorBox text={error} />
<div><Button onclick={refresh}>{t("Refresh now")}</Button></div>
