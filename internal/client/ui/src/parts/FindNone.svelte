<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { hour } from "../lib/doing.svelte";
  import { locale, t, tn } from "../lib/i18n";
  import type { FindAsk } from "../lib/types";
  import { names } from "../lib/when";
  import Slab from "./Slab.svelte";

  /**
   * Nothing on this computer fits: what was looked through and how old it is, and each system that is
   * asked for the name, step by step.
   */
  let { ask, count, read, soon, problem }: {
    ask: FindAsk | null;
    /** How many names were looked through, and when the oldest of them were read. */
    count: number;
    read?: string;
    /** The systems are about to be asked. */
    soon: boolean;
    problem?: string;
  } = $props();

  const asked = $derived((ask?.systems || []).filter((s) => s.state !== "cannot"));
  const cannot = $derived((ask?.systems || []).filter((s) => s.state === "cannot").map((s) => s.system));
  const found = $derived(asked.filter((s) => s.new > 0).map((s) => s.system));
  const head = $derived(
    found.length ? t("Found in {systems}, not in the list yet.", { systems: names(found) })
      : soon || (ask && !ask.done) ? t("Not in the list. incentru asks the systems themselves.")
        : ask && asked.length ? (cannot.length || asked.some((s) => s.state === "failed") ? t("Nothing by that name in the systems that answered.") : t("Nothing by that name in any system."))
          : t("Nothing in the list fits."),
  );
  const slab = (state: string) => (state === "asking" ? "run" : state === "found" ? "ask" : state === "failed" ? "wait" : "done") as "run" | "ask" | "wait" | "done";
  const took = (ms?: number) => (ms === undefined ? "" : t("{n} s", { n: (ms / 1000).toLocaleString(locale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 }) }));
</script>

<section class="none" aria-label={t("What was looked through")}>
  <h2>{head}</h2>
  <ol class="steplist">
    <li class={{ go: asked.length > 0 }}>
      <Slab />
      <span><span class="what">{t("Looked through the list on this computer")}</span>
        <span class="more">{[count && tn(count, "{names} name", "{names} names", { names: count.toLocaleString(locale()) }), read && t("read {when}", { when: hour(read) })].filter(Boolean).join(", ")}{count || read ? ". " : ""}{t("Nothing fits.")}</span></span>
    </li>
    {#each asked as s, i (s.system)}
      <li class={{ go: i < asked.length - 1 && s.state !== "asking" }}>
        <Slab state={slab(s.state)} />
        <span><span class="what">{s.state === "asking" ? s.what : s.system}</span>
          {#if s.state !== "asking"}<span class="more">{s.problem || s.says}</span>{:else}<span class="more">{t("It may have been added since the list was read.")}</span>{/if}</span>
        <span class="took">{took(s.took_ms)}</span>
      </li>
    {/each}
  </ol>
  {#if cannot.length}<p>{t("{systems} can't be asked for a name.", { systems: names(cannot) })}</p>{/if}
  {#if problem}<p>{problem}</p>{/if}
</section>

<style>
  .none{max-width:660px;padding:22px var(--gut) 10px}
  h2{padding-bottom:18px;font-size:var(--f-k);font-weight:500;line-height:1.35;text-wrap:balance}
  .what{display:block;font-weight:500;overflow-wrap:anywhere}
  .more,.took,p{color:var(--t3)}
  .took{font-size:var(--f-2);white-space:nowrap}
</style>
