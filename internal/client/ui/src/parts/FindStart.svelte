<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { hour } from "../lib/doing.svelte";
  import { locale, t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { answers } from "../lib/store.svelte";
  import type { FindStart, IndexSystem } from "../lib/types";
  import Mark from "./Mark.svelte";
  import Slab from "./Slab.svelte";

  /** Find before anything is typed: what is in each system and what is worth a look, each a way to look there. */
  let { start, lists, onsearch }: { start: FindStart | null; lists: IndexSystem[]; onsearch: (q: string) => void } = $props();

  const logoOf = (name: string) => answers().connections?.find((c) => c.name === name)?.logo;
  const listOf = (name: string) => lists.find((l) => l.system === name);
  // An older incentru on a server tells what is in its systems, and no more.
  const systems = $derived([
    ...(start?.systems || lists.filter((l) => l.kinds?.length).map((l) => ({ system: l.system, read: l.last, kinds: l.kinds || [] }))),
    ...lists.filter((l) => l.state !== "off" && start && !start.systems.some((s) => s.system === l.system)).map((l) => ({ system: l.system, read: l.last, kinds: [] })),
  ]);
  const state = (l: IndexSystem | undefined, read?: string) =>
    l?.state === "failed" ? t("could not be read") : l?.state === "unsupported" ? t("can't be looked into yet") : l?.state === "refreshing" ? t("being read")
      : l?.state === "waiting" ? t("not read yet") : l?.short ? t("read in part") : read ? t("read {when}", { when: hour(read) }) : "";
</script>

{#if systems.length}
  <section aria-labelledby="find-systems">
    <h2 id="find-systems">{t("What is in your systems")}</h2>
    <ul>
      {#each systems as s (s.system)}
        {@const l = listOf(s.system)}
        {@const words = state(l, s.read)}
        <li>
          <span class="pic"><Mark url={logoOf(s.system)} label={s.system} /></span>
          <span class="name">{s.system}</span>
          <span class="has">
            {#each s.kinds || [] as k (k.kind + k.label)}
              {#if k.query}<button type="button" onclick={() => onsearch(k.query!)}>{k.count.toLocaleString(locale())} {k.label.toLocaleLowerCase(locale())}</button>
              {:else}<span>{k.count.toLocaleString(locale())} {k.label.toLocaleLowerCase(locale())}</span>{/if}
            {/each}
          </span>
          <span class="read">{#if l?.state === "failed" || l?.short}<a href={to("connections", s.system)}>{words}</a>{:else}{words}{/if}</span>
        </li>
      {/each}
    </ul>
  </section>
{/if}
{#if start?.looks.length}
  <section aria-labelledby="find-looks">
    <h2 id="find-looks">{t("Worth a look")}</h2>
    <ul>
      {#each start.looks as l (l.query)}
        <li class="go"><button type="button" onclick={() => onsearch(l.query)}>
          <span class="pic"><Slab /></span><span class="what">{l.label}</span><span class="where">{l.system}</span><span class="n">{l.count.toLocaleString(locale())}</span>
        </button></li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  h2{padding:14px var(--gut) 5px;color:var(--t3);font-size:var(--f-2);font-weight:400}
  section + section h2{padding-top:22px}
  li{display:flex;flex-wrap:wrap;align-items:center;gap:2px 12px;min-height:40px;padding:4px var(--gut);border-bottom:1px solid var(--ln)}
  li.go{padding:0}
  .go button{display:flex;align-items:center;gap:12px;width:100%;min-height:max(40px,var(--ctl));padding:4px var(--gut);border:0;background:none;text-align:left;cursor:pointer;transition:background var(--fast)}
  .go button:hover{background:var(--hov)}
  .go button:focus-visible{outline-offset:-2px}
  .pic{flex:none;display:grid;place-items:center;width:22px}
  .go .pic{transform:scale(.8)}
  .name{flex:0 1 168px;min-width:0;font-weight:500;overflow-wrap:anywhere}
  .has{flex:1 1 200px;display:flex;flex-wrap:wrap;gap:0 14px;min-width:0}
  .has button{min-height:max(24px,var(--ctl-s));padding:0;border:0;background:none;text-decoration:underline;text-decoration-color:var(--ln2);text-underline-offset:3px;cursor:pointer}
  .has button:hover{text-decoration-color:currentColor}
  .has span{align-self:center;color:var(--t2)}
  .read,.where{color:var(--t3);font-size:var(--f-2)}
  .what{min-width:0}
  .n{margin-left:auto;font-weight:600}
  @media (max-width:640px){.has{order:1;flex-basis:100%;padding-left:34px}.read{margin-left:auto}}
</style>
