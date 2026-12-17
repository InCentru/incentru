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
  .toast{position:fixed;left:50%;bottom:28px;z-index:40;transform:translateX(-50%);width:max-content;max-width:min(560px,calc(100vw - 32px));padding:14px 20px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2);font-size:15px;overflow-wrap:anywhere}
  .bad{border-color:var(--bad)}
  @media (max-width:640px){.toast{bottom:88px}}
</style>
