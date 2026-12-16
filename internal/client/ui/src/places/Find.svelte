<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, app, ask } from "../lib/store.svelte";
  import type { FindResult } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Empty from "../parts/Empty.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import SearchField from "../parts/SearchField.svelte";
  import Section from "../parts/Section.svelte";

  let text = $state(app.route.arg || "");
  // What was found holds people's names, so it stays in memory.
  let found = $state.raw<FindResult | null>(null);
  let asked = $state("");
  let error = $state("");
  const none = $derived(answers().connections?.length === 0);
  // A system whose list isn't started yet is "waiting"; the search itself knows of started ones.
  const filling = $derived(!!found?.filling || !!answers().index?.systems?.some((s) => s.state === "waiting"));

  async function find(q: string) {
    asked = q;
    // The address keeps the search, so it can be opened again, without a new step in the history
    // for every letter.
    history.replaceState(null, "", location.pathname + to("find", q));
    app.route = { name: "find", arg: q || null, hash: location.hash };
    error = "";
    ask("index", "/api/index").catch(() => {});
    if (!q) {
      found = null;
      return;
    }
    try {
      const got = await get<FindResult>("/api/find?limit=20&q=" + encodeURIComponent(q));
      if (asked === q) found = got;
    } catch (e) {
      if (asked === q) {
        found = null;
        error = (e as Error).message;
      }
    }
  }
  let timer: ReturnType<typeof setTimeout>;
  const soon = (q: string) => {
    clearTimeout(timer);
    timer = setTimeout(() => find(q), 200);
  };
  const atOnce = (q: string) => {
    clearTimeout(timer);
    find(q);
  };
  // The address changes from outside too: a search on Home, a link, the back button.
  $effect(() => {
    const q = app.route.name === "find" ? app.route.arg || "" : "";
    if (q === asked) return;
    text = q;
    atOnce(q);
  });
  onMount(() => {
    ask("connections", "/api/connections").catch(() => {});
    return () => clearTimeout(timer);
  });
</script>

<PageHeader title={t("Find")} line={t("Looks in all your systems at once. The search runs on this computer.")} />
<SearchField bind:value={text} onsearch={atOnce} oninput={soon} />

{#if error}<ErrorBox text={error} />{/if}

<div class="found" aria-live="polite">
  {#if none}
    <Empty icon="plug" title={t("No system to look in yet")}>
      {t("Add a system first. incentru then keeps a list of the people and things in it, so you can find them here.")}
      {#snippet buttons()}<Button kind="primary" href="#connect">{t("Add a system")}</Button>{/snippet}
    </Empty>
  {:else if found && asked}
    {#each found.groups || [] as group (group.kind)}
      <Section id={`kind-${group.kind}`} title={group.label}>
        <ul class="rows">
          {#each group.items as item (`${item.system || ""}/${item.id}`)}
            <li>
              <span class="what"><strong>{item.title}</strong>{#if item.detail}<span>{item.detail}</span>{/if}</span>
              <span class="where">{(item.systems?.length ? item.systems : [item.system]).filter(Boolean).join(", ")}</span>
            </li>
          {/each}
        </ul>
        {#if group.more}<p class="note">{tn(group.more, "and {n} more", "and {n} more")}</p>{/if}
      </Section>
    {:else}
      <p class="note">{t("Nothing found for “{text}”.", { text: asked })}</p>
    {/each}
    {#if filling}<p class="note">{t("incentru is still listing what is in your systems, so more may come.")}</p>{/if}
  {:else if !asked}
    <Empty icon="find" title={t("Find anyone or anything")}>
      {t("Type a name, an email address or a few words from a title, such as an order, a page, a file or a ticket.")}
    </Empty>
  {/if}
</div>

<style>
  .found{display:flex;flex-direction:column;gap:28px}
  .rows{border:1px solid var(--border);border-radius:16px;overflow:hidden}
  li{display:flex;flex-wrap:wrap;align-items:center;gap:6px 18px;min-height:64px;padding:12px 20px;background:var(--surface)}
  li + li{border-top:1px solid var(--border)}
  .what{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:2px;overflow-wrap:anywhere}
  .what strong{font-weight:500}
  .what span,.where,.note{color:var(--text-2);font-size:14px}
</style>
