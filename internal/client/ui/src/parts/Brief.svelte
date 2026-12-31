<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, find, inSystem, type Side } from "../lib/store.svelte";
  import { names } from "../lib/when";
  import { look } from "../places/first/begin";
  import { homeRows } from "../places/systems";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import Facts from "./Facts.svelte";
  import Shown from "./Shown.svelte";
  import SideHead from "./SideHead.svelte";
  import Slab from "./Slab.svelte";

  /** A task, an action, a routine or a system in short: what it is, and where to go on with it. */
  let { side }: { side: Side } = $props();

  const task = $derived(side.kind === "task" ? (answers().tasks || []).find((k) => k.id === side.id) : undefined);
  const action = $derived(side.kind === "task" ? (answers().actions || []).find((a) => a.id === side.id) : undefined);
  const system = $derived(side.kind === "system" ? homeRows(answers()).find((s) => s.name === side.id) : undefined);
  const what = $derived(task?.description || action?.description);
  const changes = $derived(task?.changes ?? action?.changes);
  const facts = $derived(
    [
      { label: t("Works on"), value: names(task?.systems || (action ? [action.system] : [])) },
      { label: t("Changes"), value: changes === undefined ? "" : changes ? t("Changes something: waits for your OK") : t("Only looks") },
    ].filter((f) => f.value),
  );
</script>

{#if side.kind === "system"}
  <SideHead title={side.title} line={system ? undefined : side.line} />
  {#if system}<p class="state"><Dot state={system.dot} />{system.words}</p>{/if}
  <div class="buttons">
    <Button kind="primary" href={to("connections", side.id)}>{t("Open its page")}</Button>
    <Button onclick={() => find(inSystem(side.id))}>{t("See what is in it")}</Button>
    <Button href={to("tasks", side.id)}>{t("What it can do")}</Button>
  </div>
{:else}
  <SideHead title={side.title} line={what || side.line} />
  <div class="buttons">
    <Button kind="primary" href={to(side.kind, side.id)}>{side.kind === "routine" ? t("Open its page") : t("Open the task")}</Button>
  </div>
  {#if side.check}
    {@const check = side.check}
    <section class="check" aria-label={t("The first look")} aria-live="polite" aria-busy={check.busy}>
      <Slab state={check.busy ? "run" : check.bad ? "wait" : "done"} />
      <div>
        {#if check.busy}<p>{t("Looking. Nothing is changed.")}</p>
        {:else}
          {#each check.says as line, i (i)}<p>{line}</p>{/each}
          {#each check.results || [] as result, i (i)}
            <Shown shown={result} compact />
          {/each}
          {#if !check.results?.length}<p class="quiet">{t("It only looked. Nothing has changed.")}</p>{/if}
          <div><Button size="small" onclick={() => look(side)}>{t("Check again")}</Button></div>
        {/if}
      </div>
    </section>
  {/if}
  {#if facts.length}<Facts {facts} />{/if}
{/if}

<style>
  .state{display:flex;align-items:center;gap:7px;color:var(--t2)}
  .check{display:flex;align-items:flex-start;gap:12px;padding-block:14px;border-block:1px solid var(--ln)}
  .check > div{flex:1;min-width:0;display:flex;flex-direction:column;gap:6px;overflow-wrap:anywhere}
  .quiet{color:var(--t3)}
</style>
