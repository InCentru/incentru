<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  /** label says what it turns on and off, for screen readers; the words next to it say which. */
  let { label, on = $bindable(false), disabled = false, onchange }: {
    label: string;
    on?: boolean;
    disabled?: boolean;
    onchange?: (on: boolean) => void;
  } = $props();
  function flip() {
    on = !on;
    onchange?.(on);
  }
</script>

<button class="switch" class:on type="button" role="switch" aria-checked={on} aria-label={label} {disabled} onclick={flip}>
  <span class="track" aria-hidden="true"><span class="knob"></span></span>
  <span class="word" aria-hidden="true">{on ? t("On") : t("Off")}</span>
</button>

<style>
  .switch{display:inline-flex;align-items:center;gap:8px;min-height:var(--ctl-s);padding:0;border:0;border-radius:var(--r-s);background:none;color:var(--t2);cursor:pointer}
  .switch:disabled{opacity:.6;cursor:default}
  .track{flex:none;width:28px;height:16px;padding:2px;border-radius:9px;background:var(--ln2);transition:background .18s}
  .knob{display:block;width:12px;height:12px;border-radius:50%;background:var(--t1);transition:transform .2s cubic-bezier(.3,1.4,.5,1)}
  .on .track{background:var(--ac)}
  .on .knob{background:var(--knob);transform:translateX(12px)}
  .word{min-width:22px;text-align:left}
</style>
