<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** What the person's organisation collects of their AI sessions, in full. */
  import { locale, t, tn } from "../lib/i18n";
  import type { Oversight } from "../lib/oversight.svelte";
  import Facts from "./Facts.svelte";
  import Section from "./Section.svelte";

  let { o }: { o: Oversight } = $props();
  const facts = $derived([
    { label: t("Since"), value: new Date(o.since).toLocaleString(locale(), { dateStyle: "long", timeStyle: "short" }) },
    { label: t("Why"), value: o.reason },
    { label: t("In the record"), value: t("Which AI tool it was, what it said the session was for, the systems, the steps and the counts. Names and other details are hidden in it.") },
    { label: t("Not in it"), value: t("What you and the AI tool write to each other, the hidden details themselves, and the names of systems {org} wasn't told about.", { org: o.org }) },
    { label: t("Who can look"), value: o.look.join(", ") },
    { label: t("Kept for"), value: [tn(o.keep_days, "{n} day", "{n} days"), o.longer_because].filter(Boolean).join(" · ") },
    { label: t("Hidden names"), value: t("Somebody who can look can open them only with a reason, and only while this computer still keeps them. You see who did, when and why, on the session.") },
  ]);
</script>

<div class="terms">
  <Section id="terms" title={t("{org} keeps a record of your AI sessions", { org: o.org })}>
    <Facts {facts} />
    <p class="quiet">{t("Sessions that began before this are not sent. Open a session to see exactly what {org} has of it.", { org: o.org })}</p>
  </Section>
</div>

<style>
  .terms{max-width:720px}
</style>
