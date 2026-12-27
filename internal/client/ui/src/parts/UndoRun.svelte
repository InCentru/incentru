<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Undoing a task run: it first says what undo will do, and undoes only after a second OK.
  import { onMount } from "svelte";
  import { post } from "../lib/api";
  import { t } from "../lib/i18n";
  import type { TaskUndo } from "../lib/types";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import UndoLeft from "./UndoLeft.svelte";
  import UndoPlan from "./UndoPlan.svelte";

  let { run, onclose }: { run: string; onclose: () => void } = $props();
  const path = () => `/api/runs/${encodeURIComponent(run)}/undo`;
  let plan = $state.raw<TaskUndo>();
  let undone = $state.raw<TaskUndo>();
  let error = $state("");
  let busy = $state(false);

  onMount(async () => {
    try {
      plan = await post<TaskUndo>(path(), { steps: [], preview: true });
    } catch (e) {
      error = (e as Error).message;
    }
  });
  async function go() {
    busy = true;
    try {
      undone = await post<TaskUndo>(path(), { steps: [] });
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<div class="confirm" role="group" aria-label={t("Undo")}>
  {#if error}<ErrorBox text={error} />{/if}
  {#if undone}
    <ul>{#each (undone.steps || []).filter((s) => s.ok) as s (s.id)}<li><Dot state="ok" />{s.system} · {s.title}: {t("Undone")}</li>{/each}</ul>
    <UndoLeft {undone} />
    <div class="buttons"><Button onclick={onclose}>{t("Close")}</Button></div>
  {:else if plan}
    <UndoPlan undo={plan} />
    <div class="buttons">
      <Button onclick={onclose}>{t("Keep the changes")}</Button>
      <Button kind="primary" disabled={busy} onclick={go}>{t("Undo them")}</Button>
    </div>
  {:else if !error}
    <p class="quiet">{t("Checking what undo would do…")}</p>
  {/if}
</div>

<style>
  .confirm{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border-strong);border-radius:14px;background:var(--surface-2);flex-basis:100%}
  ul{display:flex;flex-direction:column;gap:6px;margin:0;padding:0;list-style:none}
  li{display:flex;align-items:center;gap:8px}
  .quiet{color:var(--text-2)}
  .buttons{display:flex;gap:12px;flex-wrap:wrap}
</style>
