<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { BrakeRun } from "../lib/approvals";
  import { locale, t } from "../lib/i18n";

  /** How much the last runs of a task were to change, the newest first. */
  let { runs }: { runs?: BrakeRun[] } = $props();

  const SHOWN = 7;
  const shown = $derived((runs || []).slice(0, SHOWN));
  const n = (x: number) => x.toLocaleString(locale());
  const at = (iso: string) => new Date(iso).toLocaleString(locale(), { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
</script>

{#if shown.length}
  <div class="scroll">
    <table class="t stack">
      <caption class="sr">{t("What its last runs were to change")}</caption>
      <thead><tr><th>{t("When")}</th><th class="n">{t("Added")}</th><th class="n">{t("Changed")}</th><th class="n">{t("Turned off")}</th><th class="n">{t("Removed")}</th><th class="n">{t("In the list")}</th></tr></thead>
      <tbody>
        {#each shown as r (r.at)}
          <tr>
            <td data-label={t("When")}><span>{at(r.at)}</span></td>
            <td class="n" data-label={t("Added")}><span>{n(r.made)}</span></td>
            <td class="n" data-label={t("Changed")}><span>{n(r.changed)}</span></td>
            <td class="n" data-label={t("Turned off")}><span>{n(r.turned_off)}</span></td>
            <td class="n" data-label={t("Removed")}><span>{n(r.removed)}</span></td>
            <td class="n" data-label={t("In the list")}><span>{n(r.read)}</span></td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  .t{width:100%;border-collapse:collapse;border-top:1px solid var(--ln)}
  @media (min-width:641px){.n{text-align:right}}
</style>
