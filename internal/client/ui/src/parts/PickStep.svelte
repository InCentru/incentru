<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { matching } from "../places/actions";
  import type { ActionSummary, TaskSummary } from "../lib/types";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Wait from "./Wait.svelte";

  /** Picks what a step runs: a ready-made task, or any one thing a system can do. */
  let { onpick, onclose, single = false }: {
    onpick: (id: string) => void;
    onclose?: () => void;
    /** Only the single things a system can do. */
    single?: boolean;
  } = $props();

  interface Choice { id: string; title: string; line: string; expert: boolean }
  const SOME = 40;
  let tasks = $state.raw<TaskSummary[]>([]);
  let actions = $state.raw<ActionSummary[]>([]);
  let text = $state("");
  let error = $state("");
  let loaded = $state(false);

  onMount(async () => {
    try {
      const [k, a] = await Promise.all([get<TaskSummary[] | null>("/api/tasks?steps=1"), get<ActionSummary[] | null>("/api/actions")]);
      // A word does all that the ready-made task of the same name does, also in a system connected later.
      const words = new Set((k || []).filter((x) => x.id.startsWith("word:")).map((x) => "recipe:" + x.id.slice(5)));
      tasks = (k || []).filter((x) => !x.own && !x.alone && !words.has(x.id)).map((x) =>
        x.id.startsWith("word:") ? { ...x, title: t("On every system that can: {action}", { action: x.title }) } : x,
      );
      actions = (a || []).filter((x) => !x.blocked);
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
  });

  const line = (description: string | undefined, changes: boolean) => [description, changes ? t("Makes a change") : t("Only looks")].filter(Boolean).join(" · ");
  const groups = $derived.by(() => {
    const out = new Map<string, Choice[]>();
    const add = (group: string, c: Choice) => out.set(group, [...(out.get(group) || []), c]);
    out.set(t("Several systems"), []);
    for (const k of single ? [] : tasks) {
      const c = { id: k.id, title: k.title, line: line(k.description, k.changes), expert: false };
      if (!k.id.startsWith("word:") && k.systems?.length === 1) add(k.systems[0], c);
      else add(t("Several systems"), c);
    }
    for (const a of actions) add(a.system, { id: a.id, title: a.title, line: line(a.description, a.changes), expert: !!a.expert });
    return [...out].filter(([, list]) => list.length).map(([title, list]) => ({ title, list: [...list.filter((c) => !c.expert), ...list.filter((c) => c.expert)] }));
  });
  /** What the search finds, best first, as one list; a single letter does not search yet. */
  const searching = $derived(text.trim().length > 1);
  const found = $derived.by(() => {
    if (!searching) return [];
    const all = new Map(groups.flatMap((g) => g.list.map((c) => [c.id, { ...c, line: `${g.title} · ${c.line}` }])));
    return matching(single ? [] : tasks, actions, text).found.flatMap((m) => all.get(m.id) || []);
  });
</script>

{#snippet choices(list: Choice[])}
  <ul class="lines one">
    {#each list.slice(0, SOME) as c (c.id)}
      <li><button type="button" class="whole" onclick={() => onpick(c.id)}><span>{c.title}</span><span class="line">{c.line}</span></button></li>
    {/each}
  </ul>
{/snippet}

<div class="picker">
  <label class="sr" for="pick-step">{t("Search what your systems can do")}</label>
  <!-- svelte-ignore a11y_autofocus -->
  <input class="in" id="pick-step" data-focus="" type="search" autocomplete="off" spellcheck="false" placeholder={t("Search what your systems can do")} bind:value={text} autofocus />
  {#if error}<ErrorBox text={error} />{/if}
  {#if searching}
    {#if found.length}{@render choices(found)}{:else if loaded && !error}<p class="quiet" role="status">{t("Nothing found. Try another word.")}</p>{/if}
  {:else}{#each groups as g (g.title)}
    <details class="fold" open={groups.length === 1}>
      <summary>{g.title} <span class="quiet">{tn(g.list.length, "{n} thing to do", "{n} things to do")}</span></summary>
      {@render choices(g.list)}
      {#if g.list.length > SOME}<p class="quiet more">{t("Search to see the rest.")}</p>{/if}
    </details>
  {:else}
    {#if loaded && !error}<p class="quiet">{t("Your systems offer no tasks yet.")}</p>{/if}
  {/each}{/if}
  <Wait on={!loaded && !error} what={t("Reading what your systems can do")} />
  {#if onclose}<div class="buttons"><Button onclick={onclose}>{t("Cancel")}</Button></div>{/if}
</div>

<style>
  .in{margin-bottom:4px}
  .picker{display:flex;flex-direction:column;gap:4px}
  summary .quiet{margin-left:2px;font-weight:400}
  ul{max-height:420px;overflow-y:auto}
  .line{color:var(--t3);font-size:var(--f-2)}
  .more{padding:6px 0}
</style>
