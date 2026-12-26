<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // How to put incentru on a machine that is always on, step by step for the machine chosen.
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { copyFor, MACHINES, type Machine, type Place, PLACES } from "../lib/serverplaces";
  import { toast } from "../lib/store.svelte";
  import type { ServerSetUp } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import Chip from "../parts/Chip.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";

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

<a class="back" href={to("server")}><Icon name="back" size={18} />{t("Server and team")}</a>
<section class="panel" aria-labelledby="setup">
  <h2 id="setup">{t(PLACES[place].title)}</h2>
  {#if machines.length > 1}
    <p id="which">{t(PLACES[place].ask)}</p>
    <div class="chips" role="group" aria-labelledby="which">
      {#each machines as m (m.id)}<Chip label={t(m.name)} on={machine?.id === m.id} onclick={() => (picked = m.id)} />{/each}
    </div>
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
  {#if machine && given}
    <ol>
      {#each machine.steps as s, i (machine.id + i)}
        <li>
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
      <Button kind="primary" size="large" href={to("server", "connect")}>{t("Connect to it")}</Button>
      <a class="guide" href={given.guide} target="_blank" rel="noopener noreferrer">{t("Read the whole guide")}</a>
    </div>
  {/if}
</section>

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;min-height:44px;margin:-8px 0 -16px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  .panel{display:flex;flex-direction:column;align-items:flex-start;gap:16px;max-width:760px;padding:28px 32px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  h2{font-size:20px;font-weight:600}
  p{max-width:65ch}
  .buttons{align-items:center}
  .guide{display:inline-flex;align-items:center;min-height:44px}
  .chips{display:flex;flex-wrap:wrap;gap:10px}
  ol{list-style:decimal;display:flex;flex-direction:column;gap:18px;width:100%;margin:0;padding-left:24px}
  li{padding-left:6px;max-width:100%}
  li > span{display:block;max-width:62ch}
  .commands{display:flex;flex-wrap:wrap;align-items:flex-start;gap:12px 20px;margin-top:10px;padding:16px 20px;border:1px solid var(--border);border-radius:12px;background:var(--surface-2)}
  pre{flex:1 1 280px;min-width:0;margin:0;font-family:var(--mono);font-size:15px;line-height:1.7;white-space:pre-wrap;overflow-wrap:anywhere}
  .long{max-height:260px;overflow:auto;font-size:14px;white-space:pre;overflow-wrap:normal}
  @media (max-width:640px){.panel{padding:22px 18px}}
</style>
