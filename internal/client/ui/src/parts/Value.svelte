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
  let { real, standin, ai = true, at = 0, title }: {
    real?: string;
    standin: string;
    ai?: boolean;
    /** The row it stands in, from 0: the sweep goes down the rows. */
    at?: number;
    title?: string;
  } = $props();
</script>

{#if real === undefined}<span class="alone">{standin}</span>
{:else}
  <span class={["v", ai && "ai"]} title={ai ? [real, title].filter(Boolean).join(" · ") : title} style:--d={`${Math.min(at * 25, 200)}ms`}><span class="r" aria-hidden={ai || undefined}>{real}</span><span class="h" aria-hidden={!ai || undefined}>{standin}</span></span>
{/if}

<style>
  .alone,.h{font-family:var(--mono);font-size:.92em;color:var(--acl);overflow-wrap:anywhere}
  .v{display:inline-block;position:relative;max-width:100%;vertical-align:baseline}
  .v > *{display:block;overflow-wrap:anywhere;transition:clip-path var(--sweep) cubic-bezier(.45,0,.2,1) var(--d,0ms)}
  .r{clip-path:inset(-3px -3px -3px 0)}
  .h{clip-path:inset(-3px 100% -3px 0)}
  .ai > .r{clip-path:inset(-3px -3px -3px 100%)}
  .ai > .h{clip-path:inset(-3px -3px -3px 0)}
  .v > [aria-hidden]{position:absolute;inset:0;overflow:hidden;user-select:none;-webkit-user-select:none;pointer-events:none}
</style>
