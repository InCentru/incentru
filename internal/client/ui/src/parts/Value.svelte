<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /**
   * A real value and its stand-in at one place, with ai saying which of the two is in sight. The
   * other is swept away, and is not there for a screen reader or for copying. Without a real
   * value there is only the stand-in.
   */
  let { real, standin, ai = true, at = 0, title, tight = false }: {
    real?: string;
    standin: string;
    ai?: boolean;
    /** The row it stands in, from 0: the sweep goes down the rows. */
    at?: number;
    title?: string;
    /** In a sentence: it is as wide as the one in sight, except on a phone, where the lines would break elsewhere. "always" is for a phone too. */
    tight?: boolean | "always";
  } = $props();
</script>

{#if real === undefined}<span class="alone">{standin}</span>
{:else}
  <span class={["v", ai && "ai", tight === "always" ? "always" : tight && "tight"]} title={ai ? [real, title].filter(Boolean).join(" · ") : title} style:--d={`${Math.min(at * 25, 200)}ms`}><span class="r" aria-hidden={ai || undefined}>{real}</span><span class="h" aria-hidden={!ai || undefined}>{standin}</span></span>
{/if}

<style>
  .alone,.h{font-family:var(--mono);font-size:.92em;color:var(--acl);overflow-wrap:anywhere}
  .v{display:inline-grid;max-width:100%;vertical-align:bottom}
  .v > *{grid-area:1/1;min-width:0;overflow-wrap:anywhere;transition:clip-path var(--sweep) cubic-bezier(.45,0,.2,1) var(--d,0ms)}
  .r{clip-path:inset(-3px -3px -3px 0)}
  .h{clip-path:inset(-3px 100% -3px 0)}
  .ai > .r{clip-path:inset(-3px -3px -3px 100%)}
  .ai > .h{clip-path:inset(-3px -3px -3px 0)}
  .tight{vertical-align:baseline}
  @media (min-width:641px){
    .tight{position:relative}
    .tight > [aria-hidden]{position:absolute;left:0;top:0;max-width:none;white-space:nowrap}
  }
  .always{position:relative;vertical-align:baseline}
  .always > [aria-hidden]{position:absolute;inset:0;overflow:hidden;white-space:nowrap}
  .always > .h{white-space:nowrap}
  .v > [aria-hidden]{user-select:none;-webkit-user-select:none;pointer-events:none}
</style>
