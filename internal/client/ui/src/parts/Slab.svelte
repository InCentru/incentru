<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  /** The slab of the logo as the sign of a step. Words always stand next to it. */
  let { state: look = "done" }: { state?: "dim" | "run" | "done" | "wait" | "ask" } = $props();
  // One that ran while someone looked settles into its place.
  let ran = $state(false);
  $effect(() => {
    if (look === "run") ran = true;
  });
</script>

<span class={["slab", look, ran && look !== "run" && "settle"]} aria-hidden="true"></span>

<style>
  .slab{--top:var(--st);--left:var(--sl);--right:var(--sr);position:relative;flex:none;display:block;width:22px;height:14px;background:linear-gradient(90deg,var(--left) 50%,var(--right) 50%);clip-path:polygon(50% 0,100% 39.3%,100% 60.7%,50% 100%,0 60.7%,0 39.3%)}
  .slab::before{content:"";position:absolute;inset:0;background:var(--top);clip-path:polygon(50% 0,100% 39.3%,50% 78.6%,0 39.3%);transition:background .25s}
  .dim{opacity:.32}
  .run{--top:var(--run-t);--left:var(--run-l);--right:var(--run-r);animation:ic-lift .5s cubic-bezier(.4,0,.4,1) infinite alternate}
  .ask{--top:var(--run-t);--left:var(--run-l);--right:var(--run-r)}
  .wait{--top:var(--wait-t);--left:var(--wait-l);--right:var(--wait-r)}
  .settle{animation:ic-set .36s cubic-bezier(.3,1.5,.5,1) both}
</style>
