<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** A row of buttons of which one is chosen. */
  let { options, value, label, onpick, chosen, wide = false }: {
    options: { value: string; label: string; disabled?: boolean; title?: string }[];
    value: string;
    /** For several chosen at once; value is then ignored. */
    chosen?: string[];
    label: string;
    /** As wide as its place, each button the same. */
    wide?: boolean;
    onpick: (value: string) => void;
  } = $props();
</script>

<span class={["seg", wide && "wide"]} role="group" aria-label={label}>
  {#each options as o (o.value)}
    <button type="button" aria-pressed={chosen ? chosen.includes(o.value) : o.value === value} disabled={o.disabled} title={o.title} onclick={() => onpick(o.value)}>{o.label}</button>
  {/each}
</span>

<style>
  .seg{display:inline-flex;flex-wrap:wrap;gap:2px;max-width:100%;padding:2px;border-radius:var(--r);background:var(--btn)}
  .wide{display:flex}
  .wide button{flex:1}
  button{min-height:var(--ctl-s);padding:2px 9px;border:0;border-radius:var(--r-s);background:none;color:var(--t2);font-size:12.5px;font-weight:500;cursor:pointer;transition:background var(--fast),color var(--fast)}
  button:hover:not(:disabled){color:var(--t1)}
  button[aria-pressed="true"]{background:var(--bg);color:var(--t1);box-shadow:0 0 0 1px var(--ln2)}
  button:disabled{opacity:.45;cursor:default}
</style>
