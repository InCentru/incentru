<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import type { Snippet } from "svelte";
  /** One line of a question: a picture, what it is, and what it needs on the right. */
  let { title, line, end, on = false, expands = false, disabled = false, role, onclick, picture, action }: {
    title: string;
    line?: string;
    end?: string;
    /** It is the one chosen or open. */
    on?: boolean;
    /** It opens what stands under it, rather than being an answer. */
    expands?: boolean;
    disabled?: boolean;
    role?: "radio";
    onclick?: () => void;
    picture: Snippet;
    /** A button in place of the words on the right. */
    action?: Snippet;
  } = $props();
</script>

<div class={["row", on && "on"]}>
  {#if onclick}
    <button type="button" class="line" {role} {disabled} aria-checked={role ? on : undefined} aria-expanded={expands ? on : undefined} {onclick}>
      <span class="picture">{@render picture()}</span>
      <span class="what"><span class="name">{title}</span>{#if line}<span class="about" title={end ? line : undefined}>{line}</span>{/if}</span>
      <span class="end">{end}</span>
    </button>
  {:else}
    <div class="line">
      <span class="picture">{@render picture()}</span>
      <span class="what"><span class="name">{title}</span>{#if line}<span class="about">{line}</span>{/if}</span>
      <span class="end">{#if action}{@render action()}{:else}{end}{/if}</span>
    </div>
  {/if}
</div>

<style>
  .row{border-top:1px solid var(--ln);animation:ic-in var(--in) var(--ease) both}
  .row:last-child{border-bottom:1px solid var(--ln)}
  .line{display:grid;grid-template-columns:24px minmax(0,1fr) auto;align-items:center;gap:0 12px;width:100%;min-height:50px;padding:6px 10px 6px 8px;border:0;background:none;color:inherit;font:inherit;text-align:left;transition:background var(--fast)}
  button.line{cursor:pointer}
  button.line:hover{background:var(--hov)}
  button.line:disabled{cursor:default}
  .on > .line,.on > button.line:hover{background:var(--sel)}
  .picture{display:flex;justify-content:center}
  .what{display:flex;flex-direction:column;min-width:0;overflow-wrap:anywhere}
  .name{font-weight:500}
  .about,.end{color:var(--t3)}
  [role="radio"]:has(.end:not(:empty)) .about{white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
  .end{max-width:250px;text-align:right}
  @media (max-width:640px){.end{max-width:110px}}
</style>
