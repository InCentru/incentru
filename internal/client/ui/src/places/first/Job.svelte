<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // The second question: a first task among those that fit what was just connected.
  import { onMount } from "svelte";
  import { get } from "../../lib/api";
  import { t, tn } from "../../lib/i18n";
  import type { ReadyRoutine, TaskSummary } from "../../lib/types";
  import Button from "../../parts/Button.svelte";
  import Slab from "../../parts/Slab.svelte";
  import { jobs, type Job } from "../firstrun";
  import Row from "./Row.svelte";
  import { first, take } from "./state.svelte";
  import Wait from "../../parts/Wait.svelte";

  let { onnext, onback }: { onnext: () => void; onback: () => void } = $props();
  let ready = $state.raw<ReadyRoutine[]>([]);
  let tasks = $state.raw<TaskSummary[]>([]);
  let loading = $state(true);
  let picker = $state<HTMLInputElement>();
  let old = $state(false);
  onMount(async () => {
    [ready, tasks] = await Promise.all([
      get<ReadyRoutine[] | null>("/api/routines/ready").then((l) => l || [], () => []),
      get<TaskSummary[] | null>("/api/tasks").then((l) => l || [], () => []),
    ]);
    loading = false;
  });
  const script = $derived(first.script);
  const lines = $derived(script ? script.view.Text.trimEnd().split("\n").length : 0);
  const fits = $derived(first.saved.added.length ? jobs(ready, tasks, first.saved.added.map((a) => a.name)) : []);
  const all = $derived<Job[]>([
    ...(script ? [{ kind: "script" as const, id: "", title: t("What {name} does", { name: script.src.Name }), line: tn(lines, "its {n} line becomes steps you can read", "its {n} lines become steps you can read") }] : []),
    ...fits,
  ]);
  const nothing = $derived<Job>({ kind: "none", id: "", title: t("Nothing yet"), line: t("open the app and look around") });
  const chosen = $derived(old ? null : first.saved.job);
  const is = (j: Job) => chosen?.kind === j.kind && chosen.id === j.id;
  function choose(j: Job) {
    old = false;
    first.saved.job = j;
  }
  // The times stand under each other, so they all start alike.
  const capital = (s = "") => s.charAt(0).toUpperCase() + s.slice(1);
</script>

<div class="words">
  <h1 id="title" tabindex="-1">{t("What should it do first?")}</h1>
  <p>{fits.length ? t("These fit what you connected. Each one says what it would do before it does anything.") : t("You can choose a task any time in Tasks. Each one says what it would do before it does anything.")}</p>
</div>
<input hidden type="file" bind:this={picker} onchange={(e) => { void take(e.currentTarget.files?.[0]); e.currentTarget.value = ""; }} />
<div role="radiogroup" aria-label={t("What should it do first?")} aria-busy={loading}>
  {#each all as j (j.kind + j.id)}
    <Row title={j.title} line={j.line} end={capital(j.when)} on={is(j)} role="radio" onclick={() => choose(j)}>
      {#snippet picture()}<Slab />{/snippet}
    </Row>
  {/each}
  {#if !script}
    <Row title={t("What an old script of mine does")} line={t("choose it, and it becomes steps you can read")} on={old} role="radio" onclick={() => (old = true)}>
      {#snippet picture()}<Slab state="dim" />{/snippet}
    </Row>
  {/if}
  <Row title={nothing.title} line={nothing.line} on={is(nothing)} role="radio" onclick={() => choose(nothing)}>
    {#snippet picture()}<Slab state="dim" />{/snippet}
  </Row>
</div>
<Wait on={loading} what={t("Reading the tasks of your systems")} />
<div class="buttons">
  <Button kind="primary" disabled={!chosen && !old} onclick={() => (old ? picker?.click() : onnext())}>{old ? t("Choose the script") : chosen?.kind === "none" ? t("Go on") : t("Start with this")}</Button>
  <Button kind="quiet" onclick={onback}>{t("Back")}</Button>
</div>

<style>
  .buttons{display:flex;flex-wrap:wrap;align-items:center;gap:6px}
</style>
