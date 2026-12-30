<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { get } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import type { Beside, BesideGroup, BesideRow } from "../lib/types";
  import { groupTitle, groupWords } from "../places/beside";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Seg from "./Seg.svelte";

  /** Differences that look alike: what they have in common, both values of each, and what the person makes of them. */
  let { of, group, busy = false, onchoose }: {
    of: Pick<Beside, "id" | "kind">;
    group: BesideGroup;
    busy?: boolean;
    onchoose: (choice: string) => void;
  } = $props();

  let more = $state.raw<BesideRow[]>([]);
  let error = $state("");
  let asking = $state(false);
  const rows = $derived([...group.first, ...more]);
  const left = $derived(group.count - rows.length);
  const change = $derived(of.kind === "change");
  const title = $derived(groupTitle(group));
  /** A row that only one of the two files has is named, without values. */
  const named = $derived(!change && group.state !== "different" && group.state !== "unseen" && rows.every((r) => !r.script && !r.task));

  async function next() {
    asking = true;
    error = "";
    try {
      const got = await get<{ rows: BesideRow[] }>(`/api/beside/${encodeURIComponent(of.id)}/rows?group=${group.n}&from=${rows.length}`);
      more = [...more, ...got.rows];
    } catch (e) {
      error = (e as Error).message;
    } finally {
      asking = false;
    }
  }
</script>

{#snippet value(v: string | undefined)}{#if v}<span class="value">{v}</span>{:else}<span class="quiet">{t("nothing")}</span>{/if}{/snippet}

<section class={["group", { fine: group.choice === "fine" }]} aria-label={title || groupWords(group, of.kind)}>
  <div class="head">
    <div>
      {#if title}<h3>{title}</h3>{/if}
      <p class={title ? "quiet" : "lone"}>{groupWords(group, of.kind)} · {group.count}</p>
    </div>
    {#if group.state !== "unseen"}
      <Seg label={t("What to do about these differences")} value={group.choice || ""}
        options={[{ value: "fine", label: t("That's fine"), disabled: busy }, { value: "fix", label: t("Should be like the script"), disabled: busy }]}
        onpick={(v) => onchoose(v === group.choice ? "" : v)} />
    {/if}
  </div>
  {#if group.say}<p class="say">{group.say}</p>{/if}
  {#if rows.length}
    <div class="scroll">
      <table class="t small stack">
        <thead><tr>
          <th scope="col">{t("Name")}</th>
          {#if group.state === "unseen"}<th scope="col">{t("What the task would do")}</th>
          {:else if !named}
            {#if change}<th scope="col">{t("Before")}</th>{/if}
            <th scope="col">{t("Script")}</th><th scope="col">{t("Task")}</th>
          {/if}
        </tr></thead>
        <tbody>
          {#each rows as r, i (i)}
            <tr>
              <td data-label={t("Name")}>{r.key}</td>
              {#if group.state === "unseen"}<td data-label={t("What the task would do")}>{@render value(r.task || r.what)}</td>
              {:else if !named}
                {#if change}<td data-label={t("Before")}>{@render value(r.start)}</td>{/if}
                <td data-label={t("Script")}>{@render value(r.script)}</td>
                <td data-label={t("Task")}>{@render value(r.task)}</td>
              {/if}
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
  {#if left > 0}<div class="buttons"><Button kind="quiet" disabled={asking} onclick={next}>{tn(left, "Show {n} more", "Show {n} more")}</Button></div>{/if}
</section>

<style>
  .group{display:flex;flex-direction:column;gap:8px;padding-top:14px;border-top:1px solid var(--ln)}
  .head{display:flex;flex-wrap:wrap;align-items:flex-start;justify-content:space-between;gap:8px 16px}
  .lone{font-weight:500}
  .value{overflow-wrap:anywhere;white-space:pre-wrap}
  .fine table{color:var(--t2)}
</style>
