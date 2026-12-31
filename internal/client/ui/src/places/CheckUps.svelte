<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers, ask } from "../lib/store.svelte";
  import type { CheckUpStarted, CheckUpSummary } from "../lib/types";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";
  import { newCheckUp, rows, subject } from "./checkup";
  import { WEBSITE } from "./systems";
  import Wait from "../parts/Wait.svelte";

  let list = $state.raw<CheckUpSummary[]>([]);
  let address = $state("");
  let error = $state("");
  let busy = $state(false);

  onMount(() => {
    ask("connections", "/api/connections").catch(() => {});
    get<CheckUpSummary[] | null>("/api/check-ups").then((l) => (list = l || []), (e) => (error = (e as Error).message));
  });
  const all = $derived(rows(answers().connections || [], list, WEBSITE));

  async function start(of: string) {
    if (!of.trim()) return;
    busy = true;
    error = "";
    try {
      location.hash = to("checkup", (await post<CheckUpStarted>("/api/check-ups", { address: of.trim() })).id);
    } catch (e) {
      error = (e as Error).message;
    }
    busy = false;
  }
</script>

{#snippet last(c: CheckUpSummary)}
  <span class="quiet"><a href={to("checkup", c.id)}>{c.words}</a> · {when(c.made)}{#if c.change}{" · " + c.change}{/if}</span>
{/snippet}

<PageHeader title={t("Check-up")} line={t("Type a website's address to see what to fix, what is worth doing and what is fine. It only looks: nothing is changed, and the result stays on this computer.")} />

<form onsubmit={(e) => { e.preventDefault(); void start(address); }}>
  <label class="field">
    <span>{t("Website address")}</span>
    <input class="in" bind:value={address} placeholder={"example.org"} autocomplete="url" autocapitalize="none" spellcheck="false" inputmode="url">
  </label>
  <Button kind="primary" type="submit" disabled={busy || !address.trim()}>{busy ? t("Working…") : t("Check")}</Button>
</form>
<Wait on={busy} what={t("Looking at {address}…", { address: address.trim() })} kinds={["check"]} />
{#if error}<ErrorBox text={error} />{/if}

{#if all.systems.length}
  <Section id="systems" title={t("Your systems")}>
    <ul class="lines">
      {#each all.systems as s (s.name)}
        <li>
          <Mark url={s.logo} label={s.name} />
          <div class="what"><strong>{s.name}</strong>{#if s.last}{@render last(s.last)}{:else}<span class="quiet">{t("Not checked yet")}</span>{/if}</div>
          <Button href={newCheckUp(s.name)} label={t("Check up {name}", { name: s.name })}>{t("Check up")}</Button>
        </li>
      {/each}
    </ul>
  </Section>
{/if}

{#if all.others.length}
  <Section id="others" title={t("Websites you checked")}>
    <ul class="lines">
      {#each all.others as c (c.id)}
        <li>
          <div class="what"><strong>{subject(c)}</strong>{@render last(c)}</div>
          <Button disabled={busy} onclick={() => start(subject(c))} label={t("Check {name} again", { name: subject(c) })}>{t("Check again")}</Button>
        </li>
      {/each}
    </ul>
  </Section>
{/if}

<style>
  form{display:flex;flex-wrap:wrap;align-items:flex-end;gap:8px}
  .field{flex:1 1 280px;max-width:420px;display:flex;flex-direction:column;gap:4px;font-weight:500}
  .what{flex:1 1 220px;display:flex;flex-direction:column;min-width:0;overflow-wrap:anywhere}
  .quiet{color:var(--t2);font-size:var(--f-2)}
</style>
