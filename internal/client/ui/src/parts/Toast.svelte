<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { app } from "../lib/store.svelte";
</script>

<!-- Both boxes are always there, so a screen reader notices when text arrives in one. -->
<div role="status">{#if app.toast && !app.toast.bad}<p class="toast">{app.toast.text}</p>{/if}</div>
<div role="alert">{#if app.toast?.bad}<p class="toast bad">{app.toast.text}</p>{/if}</div>

<style>
  .toast{position:fixed;left:0;right:0;bottom:20px;z-index:40;width:max-content;max-width:min(520px,calc(100vw - 32px));margin:0 auto;padding:9px 14px;border-radius:var(--r);background:var(--up);box-shadow:var(--sh);overflow-wrap:anywhere;animation:ic-in var(--in) var(--ease) both}
  .bad{color:var(--ba)}
  @media (max-width:640px){.toast{bottom:calc(72px + var(--doing))}}
</style>
