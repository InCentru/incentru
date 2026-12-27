<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { TaskUndo, TaskUndoStep } from "../lib/types";

  /** What an undo will do, and the changes it leaves in place because nothing undoes them. */
  let { undo }: { undo: TaskUndo } = $props();
</script>

{#snippet line(s: TaskUndoStep)}
  {@const what = s.preview?.does || s.preview?.summary || s.title}
  <li>{s.for ? s.for.name + " · " : ""}{what.includes(s.system) ? "" : s.system + " · "}{what}{#if s.message} <span class="quiet">{s.message}</span>{/if}</li>
{/snippet}

<h3>{t("Undo will do this:")}</h3>
<ul>{#each undo.steps || [] as s (s.id)}{@render line(s)}{/each}</ul>
{#if undo.stays?.length}
  <h3>{t("What can't be undone from here:")}</h3>
  <ul>{#each undo.stays as s (s.id)}{@render line(s)}{/each}</ul>
{/if}

<style>
  h3{font-size:16px;font-weight:600}
  ul{display:flex;flex-direction:column;gap:6px;padding-left:4px}
</style>
