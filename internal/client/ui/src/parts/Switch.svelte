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
  .switch{display:inline-flex;align-items:center;gap:12px;height:48px;padding:0 14px;border:1px solid var(--border-strong);border-radius:24px;background:transparent;font-size:15px;font-weight:500;cursor:pointer}
  .switch:disabled{opacity:.55;cursor:default}
  .track{width:46px;height:26px;padding:3px;border-radius:13px;background:var(--border);transition:background .12s}
  .knob{display:block;width:20px;height:20px;border-radius:50%;background:var(--text-2);transition:transform .12s}
  .on .track{background:var(--primary)}
  .on .knob{background:var(--on-primary);transform:translateX(20px)}
  .word{min-width:28px;text-align:left}
</style>
