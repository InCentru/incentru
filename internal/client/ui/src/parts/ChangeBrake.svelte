<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { brakeProblem } from "../lib/brake";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { Do, RoutineDetail, RoutineSummary, TaskBrake, TaskForm } from "../lib/types";
  import Brake from "./Brake.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  /** Changes when the task of a routine stops, without leaving the page. */
  let { routine, task, onclose }: { routine: string; task: string; onclose: (saved: boolean) => void } = $props();

  let detail = $state.raw<RoutineDetail>();
  let facts = $state.raw<{ form: TaskForm; brake: TaskBrake }>();
  let mine = $state<NonNullable<Do["task"]>>();
  let busy = $state(false);
  let error = $state("");
  const scheduled = $derived(!!detail?.routine.when.schedule);
  const problem = $derived(facts && mine ? brakeProblem(facts.brake, mine.stop_if, !!facts.form.through, scheduled) : "");

  onMount(async () => {
    const at = `/api/tasks/${encodeURIComponent(task)}`;
    try {
      const [d, form, brake] = await Promise.all([get<RoutineDetail>(`/api/routines/${encodeURIComponent(routine)}`), get<TaskForm>(at), get<TaskBrake>(at + "/brake")]);
      const step = d.routine.do.find((x) => x.task?.id === task)?.task;
      if (!step) throw new Error(t("The routine does not run this task any more."));
      detail = d;
      facts = { form, brake };
      mine = structuredClone(step);
    } catch (e) {
      error = (e as Error).message;
    }
  });
  async function save() {
    if (!detail || !mine) return;
    busy = true;
    error = "";
    const changed = $state.snapshot(mine) as NonNullable<Do["task"]>;
    let done = false;
    // Only the step that stopped changes; the routine may run the same task twice.
    const steps = detail.routine.do.map((x) => (x.task?.id === task && !done ? ((done = true), { ...x, task: changed }) : x));
    try {
      await post<RoutineSummary>("/api/routines", { routine: { ...detail.routine, id: detail.id, do: steps } });
      toast(t("Saved."));
      onclose(true);
    } catch (e) {
      error = (e as Error).message;
    }
    busy = false;
  }
</script>

<div class="confirm" role="group" aria-label={t("Change the brake")}>
  {#if detail?.file}<p>{t("This routine is written in a file, {file}: change the numbers there.", { file: detail.file })}</p>
  {:else if mine && facts}<Brake bind:task={mine} brake={facts.brake} through={!!facts.form.through} {scheduled} fresh={false} n={0} />{/if}
  {#if problem}<p class="quiet">{problem}</p>{/if}
  {#if error}<ErrorBox text={error} />{/if}
  <div class="buttons">
    {#if mine && !detail?.file}<Button kind="primary" disabled={busy || !!problem} onclick={save}>{t("Save")}</Button>{/if}
    <Button onclick={() => onclose(false)}>{t("Cancel")}</Button>
  </div>
</div>
