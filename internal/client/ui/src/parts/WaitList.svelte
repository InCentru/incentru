<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** What waits, one line each, next to the one that is open. */
  import { t } from "../lib/i18n";
  import { has, type Entry } from "../places/entries";
  import Slab from "./Slab.svelte";

  let { list, current, onopen }: {
    list: Entry[];
    /** The key of what is open. */
    current: string;
    onopen: (e: Entry) => void;
  } = $props();
  const href = (e: Entry) => (e.kind === "change" ? "#approvals/" + encodeURIComponent(e.changes![0].id) : "#approvals");
</script>

<nav aria-label={t("What waits")}>
  <ul>
    {#each list as e (e.key)}
      <li>
        <a href={href(e)} aria-current={has(e, current) ? "true" : undefined} class:past={e.state !== "waiting"} onclick={() => onopen(e)}>
          <Slab state={e.slab} />
          <span class="text"><span class="name">{e.title}</span>{#if e.line}<span class="sub">{e.line}</span>{/if}</span>
        </a>
      </li>
    {/each}
  </ul>
</nav>

<style>
  nav{position:sticky;top:var(--head);max-height:calc(100dvh - var(--head));overflow-y:auto;padding:8px;scrollbar-width:thin}
  ul{display:flex;flex-direction:column;gap:2px}
  a{display:grid;grid-template-columns:22px minmax(0,1fr);gap:2px 10px;align-items:start;padding:9px 10px;border-radius:var(--r);text-decoration:none;transition:background var(--fast)}
  a > :global(.slab){margin-top:3px}
  a:hover{background:var(--hov)}
  a[aria-current]{background:var(--btn)}
  .text{display:flex;flex-direction:column;gap:1px;min-width:0;overflow-wrap:anywhere}
  .name{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:3;line-clamp:3;overflow:hidden;font-weight:500}
  .past .name{color:var(--t2)}
  @media (max-width:900px){nav{position:static;max-height:none}a{min-height:44px}}
</style>
