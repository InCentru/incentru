<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** What the organisation has of an AI session, exactly as it was sent, and who opened its names. */
  import { t, tn } from "../lib/i18n";
  import type { SessionOrg } from "../lib/sessions";
  import { when } from "../lib/when";
  import { stepRows } from "../places/sessionSteps";
  import Section from "./Section.svelte";
  import SessionSteps from "./SessionSteps.svelte";

  let { o }: { o: SessionOrg } = $props();
  const rows = $derived(stepRows(o.steps || [], o.purposes || [], o.name));
  const purpose = $derived((o.purposes || []).at(-1)?.text);
  const title = $derived(
    o.state === "has" ? t("{org} has this record", { org: o.name })
      : o.state === "waits" ? t("{org} gets this record", { org: o.name })
        : t("{org} does not get this record", { org: o.name }),
  );
</script>

<Section id="org" {title}>
  {#if o.state === "has"}
    <details class="fold">
      <summary>{t("See exactly what it has")}</summary>
      <div class="sent">
        <p class="quiet">{t("Sent {when}, encrypted for {org}.", { when: when(o.sent || ""), org: o.name })}</p>
        {#if purpose}<p>{t("What for, in the AI's words: {text}", { text: purpose })}</p>{/if}
        <SessionSteps {rows} more={o.more} ai />
        {#if o.cut}<p class="quiet">{tn(o.cut, "{n} step in the middle was left out to keep the record small.", "{n} steps in the middle were left out to keep the record small.")}</p>{/if}
      </div>
    </details>
  {:else if o.state === "waits"}
    <p class="quiet">{t("It is sent when this computer is connected and the session pauses. Then you see here exactly what was sent.")}</p>
  {:else}
    <p class="quiet">{t("The AI tool was not given the notice that is in force now when this session began, so nothing more of it is sent.")}</p>
  {/if}
  {#if o.looks.length}
    <h3>{t("Who opened the names")}</h3>
    <ul class="looks">
      {#each o.looks as l (l.at + l.name)}
        <li>
          <span class="who">{l.name}</span> <span class="quiet">{when(l.at)} · {l.values ? tn(l.values, "{n} detail opened", "{n} details opened") : t("the details were no longer kept")}</span>
          <span class="why">{l.why}</span>
        </li>
      {/each}
    </ul>
  {:else if o.state === "has"}
    <p>{t("Nobody has opened the names of this session.")}</p>
  {/if}
</Section>

<style>
  .sent{display:flex;flex-direction:column;gap:8px;padding-top:6px}
  .looks{display:flex;flex-direction:column;gap:8px;max-width:640px}
  .looks li{overflow-wrap:anywhere}
  .who{font-weight:500}
  .why{display:block}
</style>
