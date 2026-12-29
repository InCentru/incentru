<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { TaskUndo } from "../lib/types";
  import Dot from "./Dot.svelte";

  /** What an undo left as it was: the steps it could not undo, and the changes nothing undoes. */
  let { undone }: { undone?: TaskUndo } = $props();
  const failed = $derived((undone?.steps || []).filter((s) => !s.ok));
  const stays = $derived(undone?.stays || []);
</script>

{#if failed.length || stays.length}
  <ul>
    {#each failed as s (s.id)}<li><Dot state="bad" />{s.for ? s.for.name + " · " : ""}{s.system} · {s.preview?.does || s.title}: {s.message || t("Couldn't undo it")}</li>{/each}
    {#each stays as s (s.id)}<li><Dot state="warn" />{s.for ? s.for.name + " · " : ""}{s.system} · {s.preview?.does || s.title}: {t("Can't be undone")}</li>{/each}
  </ul>
{/if}

<style>
  ul{display:flex;flex-direction:column;gap:6px}
  li{display:flex;align-items:baseline;gap:7px}
</style>
