<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { locale, tn } from "../lib/i18n";
  import { differing } from "../places/beside";

  /** Everything the two results have in common in one row, with the places where they differ marked. */
  let { marks, of, same }: { marks: string; of: number; same: number } = $props();
  const spans = $derived(differing(marks));
  const all = $derived(tn(of, "{n} in one row", "{n} in one row", { n: of.toLocaleString(locale()) }));
  const agree = $derived(tn(same, "{n} the same", "{n} the same", { n: same.toLocaleString(locale()) }));
</script>

<div>
  <div class="map" role="img" aria-label={all + ", " + agree}>
    {#each spans as s (s.left)}<i style:left={s.left + "%"} style:width={"max(4px, " + s.width + "%)"}></i>{/each}
    <span class="lens"></span>
  </div>
  <div class="ends"><span>{all}</span><span>{agree}</span></div>
</div>

<style>
  .map{position:relative;height:26px;border-radius:4px;overflow:hidden;background:repeating-linear-gradient(90deg,var(--ln2) 0 2px,transparent 2px 5px)}
  i{position:absolute;top:0;bottom:0;margin-left:-1px;background:var(--wa)}
  .lens{position:absolute;top:0;bottom:0;left:-90px;width:90px;background:linear-gradient(90deg,transparent,var(--sel));border-right:1.5px solid var(--ac);animation:pass 1.1s cubic-bezier(.4,0,.5,1) both}
  @keyframes pass{from{left:-90px}to{left:100%}}
  .ends{display:flex;justify-content:space-between;gap:12px;padding-top:6px;color:var(--t3);font-size:var(--f-2)}
  @media (prefers-reduced-motion:reduce){.lens{display:none}}
</style>
