<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** A row of buttons of which one is chosen. */
  let { options, value, label, onpick, chosen }: {
    options: { value: string; label: string; disabled?: boolean; title?: string }[];
    value: string;
    /** For several chosen at once; value is then ignored. */
    chosen?: string[];
    label: string;
    onpick: (value: string) => void;
  } = $props();
</script>

<span class="seg" role="group" aria-label={label}>
  {#each options as o (o.value)}
    <button type="button" aria-pressed={chosen ? chosen.includes(o.value) : o.value === value} disabled={o.disabled} title={o.title} onclick={() => onpick(o.value)}>{o.label}</button>
  {/each}
</span>

<style>
  .seg{display:inline-flex;flex-wrap:wrap;border:1px solid var(--border-strong);border-radius:12px;overflow:hidden}
  button{min-height:44px;padding:6px 16px;border:0;background:transparent;font-size:15px;cursor:pointer}
  button + button{border-left:1px solid var(--border-strong)}
  button:hover:not(:disabled){background:var(--surface-2)}
  button[aria-pressed="true"]{background:var(--primary);color:var(--on-primary);font-weight:600}
  button:disabled{opacity:.45;cursor:default}
</style>
