<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { get } from "../lib/api";
  import { need, pageOf } from "../lib/parts.svelte";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask } from "../lib/store.svelte";
  import { number } from "../lib/things";
  import type { FindItem, TaskRun, ThingView } from "../lib/types";
  import { when } from "../lib/when";
  import { keeps } from "../lib/target.svelte";
  import Facts from "../parts/Facts.svelte";
  import Gone from "../parts/Gone.svelte";
  import Lately from "../parts/Lately.svelte";
  import MoreActions from "../parts/MoreActions.svelte";
  import OpenIn from "../parts/OpenIn.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Points from "../parts/Points.svelte";
  import Rows from "../parts/Rows.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Section from "../parts/Section.svelte";
  import SideHead from "../parts/SideHead.svelte";
  import TaskButtons from "../parts/TaskButtons.svelte";
  import { actionsFor, fitting, runsAbout } from "./fits";
  import Wait from "../parts/Wait.svelte";

  /** pane: it stands beside another page. */
  let { id, pane = false }: { id: string; pane?: boolean } = $props();
  need("differences", () => app.route.name === "thing");
  const Differences = $derived(pageOf("differences"));

  let thing = $state.raw<ThingView | null>(null);
  let error = $state("");
  const ref = $derived(id);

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

  let runs = $state.raw<TaskRun[]>([]);
  onMount(() => {
    ask("tasks", "/api/tasks").catch(() => {});
    ask("actions", "/api/actions").catch(() => {});
    get<TaskRun[] | null>("/api/runs").then((r) => (runs = r || []), () => {});
  });
  const fits = $derived(thing ? fitting(answers().tasks || [], thing.kind, [thing.system]) : []);
  const more = $derived(thing ? actionsFor(answers().actions || [], answers().tasks || [], thing.kind, thing.label, [thing.system]) : []);
  const done = $derived(
    thing ? runsAbout(runs, (a) => a.kind === thing?.kind && a.id === thing?.id && a.system === thing?.system) : [],
  );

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

{#if error}
  <Gone title={t("Details")} {error} {pane} />
{:else if pane}
  <SideHead {above} title={thing?.title || t("Details")} line={thing?.detail} href={to("thing", id)} />
  {#if thing}<OpenIn url={thing.url} system={thing.system} />{/if}
{:else}
  <PageHeader {above} title={thing?.title || t("Details")} line={thing?.detail}>
    {#if thing}<OpenIn url={thing.url} system={thing.system} />{/if}
  </PageHeader>
{/if}

{#if thing}
  {@const it = thing}
  {@const me: FindItem = { kind: it.kind, id: it.id, ref: it.ref, title: it.title, system: it.system, state: it.state, label: it.label }}
  {#key it.ref}
    <TaskButtons {fits} item={me} />
    <MoreActions actions={more} item={me} />
    {#if facts.length}<div class="facts"><Facts {facts} /></div>{/if}
    {#if Differences}<Differences thing={it.ref} kind={it.kind} />{/if}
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
    <Lately noticed={it.noticed} runs={done} />
    {#if keeps()}<Section id="copy" title={t("Send it to someone")}>
      <SaveCopy source={{ thing: it.ref }} label={t("Save a copy without names")} line={t("Need to send this to someone? Save a copy with names, email addresses and other details replaced. Only this computer can put them back.")} />
    </Section>{/if}
  {/key}
{/if}

<Wait on={!thing && !error} what={t("Reading what your systems have on this")} />

<style>
  .facts{padding:0}
  li{overflow-wrap:anywhere}
  p{color:var(--t2);font-size:var(--f-2)}
</style>
