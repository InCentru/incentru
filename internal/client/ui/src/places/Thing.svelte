<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { get } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { app } from "../lib/store.svelte";
  import { number } from "../lib/things";
  import type { ThingView } from "../lib/types";
  import { when } from "../lib/when";
  import Back from "../parts/Back.svelte";
  import Facts from "../parts/Facts.svelte";
  import Gone from "../parts/Gone.svelte";
  import Lately from "../parts/Lately.svelte";
  import OpenIn from "../parts/OpenIn.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Points from "../parts/Points.svelte";
  import Rows from "../parts/Rows.svelte";
  import Section from "../parts/Section.svelte";

  let thing = $state.raw<ThingView | null>(null);
  let error = $state("");
  const ref = $derived(app.route.arg || "");

  async function load(want: string, items = 0) {
    if (!want) {
      location.hash = "#find";
      return;
    }
    if (thing?.ref !== want) thing = null;
    error = "";
    try {
      const got = await get<ThingView>(`/api/things/${encodeURIComponent(want)}${items ? `?items=${items}` : ""}`);
      if (ref === want) thing = got;
    } catch (e) {
      if (ref !== want) return;
      thing = null;
      error = (e as Error).message;
    }
  }
  $effect(() => {
    void app.routeId;
    const want = ref;
    untrack(() => load(want));
  });

  const above = $derived(thing ? [thing.label, thing.system, number(thing)].filter(Boolean).join(" · ") : undefined);
  const facts = $derived.by(() => {
    if (!thing) return [];
    const { state, open, created, updated } = thing;
    const all = [
      { label: t("State"), value: state || "", dot: open === undefined ? undefined : open ? ("warn" as const) : ("ok" as const) },
      { label: t("Created"), value: when(created) },
      { label: t("Changed"), value: when(updated) },
      ...thing.facts,
    ];
    return all.filter((f) => f.value);
  });
</script>

<Back />
{#if error}
  <Gone title={t("Details")} {error} />
{:else}
  <PageHeader {above} title={thing?.title || t("Details")} line={thing?.detail}>
    {#if thing}<OpenIn url={thing.url} system={thing.system} />{/if}
  </PageHeader>
{/if}

{#if thing}
  {@const it = thing}
  {#key it.ref}
    {#if facts.length}<div class="facts"><Facts {facts} /></div>{/if}
    {#each it.links as link, i (i)}
      <Section id={`link-${i}`} title={link.label}>
        {#if link.items.length}
          <Rows items={link.items} count={link.items.length + (link.more || 0)} onall={() => load(it.ref, 200)} />
        {/if}
        {#if link.values.length}
          <ul>{#each link.values as value, n (n)}<li>{value}</li>{/each}</ul>
          {#if link.more && !link.items.length}<p>{tn(link.more, "and {n} more", "and {n} more")}</p>{/if}
        {/if}
      </Section>
    {/each}
    <Points things={it.things} onall={() => load(it.ref, 200)} />
    <Lately noticed={it.noticed} />
  {/key}
{/if}

<style>
  .facts{padding:20px 22px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  li{overflow-wrap:anywhere}
  p{color:var(--text-2);font-size:14px}
</style>
