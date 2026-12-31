<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // How to put incentru on a machine that is always on, step by step for the machine chosen.
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { copyText } from "../lib/copies";
  import Slab from "../parts/Slab.svelte";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { copyFor, MACHINES, type Machine, type Place, PLACES } from "../lib/serverplaces";
  import { toast } from "../lib/store.svelte";
  import type { ServerSetUp } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Chip from "../parts/Chip.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Wait from "../parts/Wait.svelte";

  let { place }: { place: Place } = $props();

  const machines = $derived(MACHINES.filter((m) => m.place === place));
  let picked = $state("");
  const machine = $derived<Machine | undefined>(machines.length === 1 ? machines[0] : machines.find((m) => m.id === picked));
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  let given = $state<ServerSetUp | null>(null);
  let error = $state("");
  onMount(async () => {
    try {
      given = await get<ServerSetUp>("/api/servers/set-up");
    } catch (e) {
      error = (e as Error).message;
    }
  });

  async function copy(text: string) {
    const copied = await copyText(text);
    toast(copied ? t("Copied") : t("Select the text and copy it yourself."), !copied);
  }
</script>

<section class="panel" aria-labelledby="setup">
  <h2 id="setup">{t(PLACES[place].title)}</h2>
  {#if machines.length > 1}
    <p id="which">{t(PLACES[place].ask)}</p>
    <div class="chips" role="group" aria-labelledby="which">
      {#each machines as m (m.id)}<Chip label={t(m.name)} on={machine?.id === m.id} onclick={() => (picked = m.id)} />{/each}
    </div>
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
  <Wait on={!given && !error} what={t("Reading how to set it up")} />
  {#if machine && given}
    <ol class="steplist">
      {#each machine.steps as s, i (machine.id + i)}
        <li>
          <Slab />
          <span>{t(s.text)}</span>
          {#if s.copy}
            {@const text = copyFor(s.copy, given, zone)}
            <div class="commands">
              <pre class:long={s.copy === "compose"}>{text}</pre>
              <Button onclick={() => copy(text)}>{t("Copy")}</Button>
            </div>
          {/if}
        </li>
      {/each}
    </ol>
    {#if machine.untried}<p class="quiet">{t("These steps come from the maker's documentation. We haven't tried them on a real one yet, so a name may differ.")}</p>{/if}
    <div class="buttons">
      <Button kind="primary" href={to("server", "connect")}>{t("Connect to it")}</Button>
      <a class="guide" href={given.guide} target="_blank" rel="noopener noreferrer">{t("Read the whole guide")}</a>
    </div>
  {/if}
</section>

<style>
  .panel{align-items:flex-start;max-width:760px}
  p{max-width:75ch}
  .guide{display:inline-flex;align-items:center;min-height:var(--ctl)}
  .chips{display:flex;flex-wrap:wrap;gap:4px}
  li > span{grid-column:2;max-width:75ch}
  .commands{grid-column:2;display:flex;flex-wrap:wrap;align-items:flex-start;gap:8px 14px;margin:6px 0;padding:9px 11px;border-radius:var(--r);background:var(--btn)}
  pre{flex:1 1 280px;min-width:0;font-size:var(--f-2);line-height:1.7;white-space:pre-wrap;overflow-wrap:anywhere}
  .long{max-height:260px;overflow:auto;white-space:pre;overflow-wrap:normal}
</style>
