<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { countText } from "../lib/counts";
  import { t } from "../lib/i18n";
  import type { TestResult } from "../lib/systemtypes";
  import Dot from "./Dot.svelte";
  import FailedChecks from "./FailedChecks.svelte";
  /** What testing a system's settings found, in plain words. */
  let { result }: { result: TestResult } = $props();
  const seen = $derived(
    (result.counts ?? [])
      .filter((c) => c.n > 0)
      .map((c) => `${c.label} ${countText(c)}`)
      .join(" · "),
  );
</script>

<div class="result" role="status">
  {#if result.works}
    <p class="head"><Dot state="ok" /><strong>{t("Works")}</strong></p>
    {#if result.system_version}
      <p class="line">{t("System version {version}", { version: result.system_version })}</p>
    {/if}
    {#if seen}
      <p class="line">{t("Can see {counts}", { counts: seen })}</p>
    {/if}
    <FailedChecks {result} />
  {:else}
    <p class="head"><Dot state="bad" /><strong>{result.title || t("This doesn't work yet.")}</strong></p>
    {#if result.hint}
      <p class="line">{t("How to fix it:")} {result.hint}</p>
    {/if}
    {#if result.message}
      <details class="fold">
        <summary>{t("Show details")}</summary>
        <p class="mono">{result.message}</p>
      </details>
    {/if}
  {/if}
</div>

<style>
  .result{display:grid;gap:5px;padding:10px 12px;border-radius:var(--r);background:var(--btn);animation:ic-in var(--in) var(--ease) both}
  .head{display:flex;align-items:baseline;gap:7px}
  .line{color:var(--t2)}
  .mono{margin-top:4px;white-space:pre-wrap}
</style>
