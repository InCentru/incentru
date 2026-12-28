<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { toast } from "../lib/store.svelte";
  import type { OwnTask, OwnTaskLook, OwnTaskSample } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import TaskLook from "../parts/TaskLook.svelte";

  // A task's file holds at most 64 KB: a larger one is not read at all.
  const MOST = 64 * 1024;
  let file = "";
  let look = $state.raw<OwnTaskLook>();
  let chosen = $state<Record<string, string>>({});
  let error = $state("");
  let busy = $state(false);
  let sample = $state.raw<OwnTaskSample>();
  /** Why the task cannot be tried, or "". */
  let cannot = $state("");
  /** A task that works things out is tried before it is added: one look at what it makes says more than the formula. */
  const totry = $derived(look?.task.version === 2 && !look.problem && !sample && !cannot);

  async function open(e: Event & { currentTarget: HTMLInputElement }) {
    const f = e.currentTarget.files?.[0];
    look = undefined;
    chosen = {};
    error = "";
    if (!f) return;
    if (f.size > MOST) {
      error = t("This file is too large to be a task.");
      return;
    }
    file = new TextDecoder().decode(await f.arrayBuffer());
    await read();
  }
  async function read() {
    busy = true;
    error = "";
    sample = undefined;
    cannot = "";
    try {
      look = await post<OwnTaskLook>("/api/own-tasks/open", { file, systems: chosen });
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  function choose(key: string, name: string) {
    chosen[key] = name;
    read();
  }
  async function tryIt() {
    if (!look) return;
    if (look.questions.some((q) => q.required && !q.preset)) {
      cannot = t("It asks you something first, so it can only be tried once you run it. You see everything it does before anything changes.");
      return;
    }
    busy = true;
    error = "";
    try {
      sample = await post<OwnTaskSample>("/api/own-tasks/sample", { task: look.task });
    } catch (e) {
      cannot = t("It could not be tried: {why}", { why: (e as Error).message });
    } finally {
      busy = false;
    }
  }
  async function add() {
    if (!look) return;
    busy = true;
    error = "";
    try {
      const saved = await post<OwnTask>("/api/own-tasks", { task: look.task });
      toast(t("{name} is in your tasks.", { name: saved.task.name }));
      location.hash = to("task", "own:" + saved.id);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
</script>

<a class="back" href="#tasks"><Icon name="back" size={18} />{t("All tasks")}</a>
<PageHeader title={t("Open a task from a file")} line={t("You see everything it does before you add it. Opening a file runs nothing.")} />

<div class="panel">
  <label class="name" for="file">{t("The task's file")}</label>
  <input id="file" type="file" accept=".json,application/json" onchange={open} disabled={busy} />
</div>
{#if error}<ErrorBox text={error} />{/if}

{#if look}
  {#if look.systems.length}
    <section class="panel" aria-labelledby="where">
      <h2 id="where">{t("Where it runs")}</h2>
      {#each look.systems as s (s.key)}
        <div class="where">
          <label for={"sys-" + s.key}>{s.name}</label>
          {#if s.choices.length}
            <select class="in" id={"sys-" + s.key} value={s.chosen} disabled={busy} onchange={(e) => choose(s.key, e.currentTarget.value)}>
              {#if !s.chosen}<option value="">{t("Choose…")}</option>{/if}
              {#each s.choices as c (c)}<option value={c}>{c}</option>{/each}
            </select>
          {:else}
            <span class="none"><Dot state="warn" />{t("You have no {name} yet.", { name: s.name })} <a href="#connect">{t("Add a system")}</a></span>
          {/if}
        </div>
      {/each}
    </section>
  {/if}
  <section class="panel" aria-labelledby="what">
    <h2 id="what">{t("What it does")}</h2>
    <TaskLook {look} {sample} />
    {#if cannot}<p role="status">{cannot}</p>{/if}
    <p class="quiet">{t("Each time you run it, you see what will change first, and nothing changes until you say yes.")}</p>
  </section>
  <div class="buttons">
    <Button href="#tasks">{t("Cancel")}</Button>
    {#if totry}
      <Button kind="primary" size="large" disabled={busy} onclick={tryIt}>{t("Try it on the first one")}</Button>
      <span class="quiet">{t("It only reads, and shows what each text and formula makes.")}</span>
    {:else}
      <Button kind="primary" size="large" disabled={busy || !!look.problem} onclick={add}>{t("Add this task")}</Button>
    {/if}
    {#if look.problem}<span class="quiet">{look.problem}</span>{/if}
  </div>
{/if}

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  h2{font-size:20px;font-weight:600}
  .name{font-weight:500}
  .where{display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px}
  .where label{min-width:160px;font-weight:500}
  .where select{max-width:320px}
  .none{display:inline-flex;flex-wrap:wrap;align-items:center;gap:8px}
</style>
