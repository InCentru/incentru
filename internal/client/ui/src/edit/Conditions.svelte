<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { lines, MOST_CONDITIONS, setValue, valueOf, type Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { CONDITIONS, WORDS } from "../lib/editwords";
  import { t } from "../lib/i18n";
  import type { OwnTaskProblem } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import Sources from "./Sources.svelte";

  /** Conditions that all have to be met, each about one value. */
  interface Condition { path: string; is: string; value?: unknown }
  let { e, list, all, problems, set }: {
    e: Editing;
    list: Condition[];
    all: Source[];
    problems: (n: number) => OwnTaskProblem[];
    set: (list: Condition[], what?: string) => void;
  } = $props();

  const field = (c: Condition) => all.find((s) => s.path === c.path)?.field;
  const kinds = (c: Condition) => {
    const f = field(c);
    if (f?.whole) return CONDITIONS.filter(([is]) => is === "empty" || is === "not_empty");
    if (!f?.yes_no && !f?.number) return CONDITIONS;
    const only = f.yes_no ? ["is", "is_not", "empty", "not_empty"] : ["is", "is_not", "more_than", "less_than", "empty", "not_empty"];
    return CONDITIONS.filter(([is]) => only.includes(is) || is === c.is);
  };
  const replace = (n: number, c: Condition, what?: string) => set(list.map((x, i) => (i === n ? c : x)), what && `${what} ${n}`);
  function write(n: number, c: Condition, text: string) {
    const next = { field: "", is: c.is } as { field: string; is: string; value?: unknown };
    setValue(next, text);
    replace(n, { path: c.path, is: c.is, ...(next.value !== undefined ? { value: next.value } : {}) }, "value");
  }
  function kind(n: number, c: Condition, is: string) {
    const stays = valueOf(is) === valueOf(c.is) && !WORDS[is] && !WORDS[c.is];
    replace(n, { path: c.path, is, ...(stays && c.value !== undefined ? { value: c.value } : {}) });
  }
  const answer = (c: Condition) => ({ yes: "yes", true: "yes", no: "no", false: "no" })[String(c.value ?? "").toLowerCase()] || "";
  // What is being written keeps its empty lines until the person leaves the box.
  let writing = $state<{ n: number; text: string }>();
</script>

{#each list as c, n (n)}
  <div class="condition" role="group" aria-label={t("Condition {n}", { n: n + 1 })}>
    <Sources {e} {all} whole label={t("Which value")} value={c.path} onpick={(path) => replace(n, all.find((s) => s.path === path)?.field.whole ? { path, is: c.is === "empty" ? "empty" : "not_empty" } : { ...c, path })} />
    <select class="in" aria-label={t("How it is compared")} value={c.is} onchange={(ev) => kind(n, c, ev.currentTarget.value)}>
      {#each kinds(c) as [is, words] (is)}<option value={is}>{t(words)}</option>{/each}
    </select>
    {#if WORDS[c.is]}
      <select class="in" aria-label={t("Compared with")} value={c.value ?? ""} onchange={(ev) => write(n, c, ev.currentTarget.value)}>
        {#if !c.value}<option value="">{t("Choose…")}</option>{/if}
        {#each WORDS[c.is] as [w, words] (w)}<option value={w}>{t(words)}</option>{/each}
      </select>
    {:else if valueOf(c.is) === "texts" && field(c)?.yes_no}
      <select class="in" aria-label={t("Compared with")} value={answer(c)} onchange={(ev) => write(n, c, ev.currentTarget.value)}>
        {#if !answer(c)}<option value="">{t("Choose…")}</option>{/if}
        <option value="yes">{t("Yes")}</option>
        <option value="no">{t("No")}</option>
      </select>
    {:else if valueOf(c.is) === "texts"}
      <textarea class="in" rows={Math.max(1, lines(c.value).split("\n").length)} aria-label={t("Compared with")} placeholder={t("One on each line")} value={writing?.n === n ? writing.text : lines(c.value)}
        onblur={() => (writing = undefined)} oninput={(ev) => { writing = { n, text: ev.currentTarget.value }; write(n, c, ev.currentTarget.value); }}></textarea>
    {:else if valueOf(c.is) !== "none"}
      <input class="in" type="number" min={valueOf(c.is) === "days" ? 0 : undefined} aria-label={t("Compared with")} value={c.value ?? ""} oninput={(ev) => write(n, c, ev.currentTarget.value)} />
    {/if}
    {#each problems(n) as p, i (i)}<p class="problem"><Dot state="warn" />{p.says}</p>{/each}
    <div><Button kind="quiet" size="small" label={t("Remove condition {n}", { n: n + 1 })} onclick={() => set(list.filter((_, i) => i !== n))}>{t("Remove")}</Button></div>
  </div>
{/each}
{#if list.length < MOST_CONDITIONS}<div><Button size="small" onclick={() => set([...list, { path: "", is: "is" }])}>{t("Add a condition")}</Button></div>{/if}

<style>
  .condition{display:flex;flex-direction:column;gap:7px;padding-bottom:12px;border-bottom:1px solid var(--ln)}
  textarea{resize:vertical}
</style>
