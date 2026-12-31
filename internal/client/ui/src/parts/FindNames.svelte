<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { belongs, meant, MOST, type Named, who } from "../lib/palette";
  import type { FindItem, FindResult } from "../lib/types";
  import { plain } from "../places/actions";
  import Button from "./Button.svelte";
  import Slab from "./Slab.svelte";
  import Wait from "./Wait.svelte";

  /** Several pasted names: each is looked for by itself, and who is meant is asked where several fit. */
  let { pasted, ongo, onclose }: { pasted: string[]; ongo: (people: FindItem[]) => void; onclose: () => void } = $props();
  const AT_ONCE = 4;
  const most = $derived(pasted.slice(0, MOST));
  let names = $state.raw<Named[]>([]);
  onMount(() => {
    let here = true;
    names = most.map((text) => ({ text, state: "looking", people: [] }));
    let next = 0;
    const work = async () => {
      while (next < names.length && here) {
        const at = next++;
        const name = names[at].text;
        let got: Named;
        try {
          const r = await get<FindResult>(`/api/find?kinds=person&limit=10&q=${encodeURIComponent(name)}`);
          got = who(name, (r.groups || []).filter((g) => g.kind === "person").flatMap((g) => g.items));
        } catch {
          got = { text: name, state: "failed", people: [] };
        }
        if (here) names = names.map((n, i) => (i === at ? got : n));
      }
    };
    for (let i = 0; i < AT_ONCE; i++) void work();
    return () => { here = false; };
  });
  const people = $derived(meant(names));
  const left = $derived(names.filter((n) => n.state === "looking").length);
  const pick = (at: number, id: string) => (names = names.map((n, i) => (i === at ? { ...n, chosen: id } : n)));
  const says = (n: Named) =>
    n.state === "none" ? t("Not found") : n.state === "failed" ? t("Could not be looked for") : n.state === "many" ? tn(n.people.length, "{n} fits: choose", "{n} fit: choose who is meant") : "";
  /** about tells who was found for a name: by their own name too, when it is not the one pasted. */
  function about(n: Named): string {
    const p = n.state === "one" && n.people.find((x) => x.id === n.chosen);
    return p ? [plain(p.title) !== plain(n.text) && p.title, p.detail, belongs(p)[0]].filter(Boolean).join(" · ") : "";
  }
</script>

<section aria-labelledby="find-names">
  <h2 id="find-names">{t("The names you pasted")}</h2>
  {#if left}<div class="wait"><Wait what={tn(left, "Looking for {n} name in your systems", "Looking for {n} names in your systems")} /></div>{/if}
  <ul>
    {#each names as n, at (n.text)}
      <li>
        <div class="name"><span class="tiny"><Slab state={n.chosen ? "done" : n.state === "looking" ? "run" : n.state === "many" ? "wait" : "dim"} /></span>
          <span class="title">{n.text}</span><span class="detail">{about(n)}</span><span class="state">{says(n)}</span></div>
        {#if n.state === "many"}
          <fieldset><legend class="sr">{t("Who is meant by {name}", { name: n.text })}</legend>
            {#each n.people as p (p.id)}
              <label><input type="radio" name={"name-" + at} checked={n.chosen === p.id} onchange={() => pick(at, p.id)} /><span class="title">{p.title}</span><span class="detail">{[p.detail, belongs(p)[0]].filter(Boolean).join(" · ")}</span></label>
            {/each}
          </fieldset>
        {/if}
      </li>
    {/each}
  </ul>
  {#if pasted.length > MOST}<p>{t("Only the first {n} names are looked for.", { n: MOST })}</p>{/if}
  <div class="buttons">
    <Button kind="primary" disabled={!people.length || left > 0} onclick={() => ongo(people)}>{left || people.length ? tn(people.length, "Choose what to do for this person", "Choose what to do for these {n} people") : t("None of them was found")}</Button>
    <Button kind="quiet" onclick={onclose}>{t("Let go")}</Button>
  </div>
  <p class="sr" role="status">{left ? "" : tn(people.length, "{n} person found", "{n} people found")}</p>
</section>

<style>
  h2{padding:14px var(--gut) 5px;color:var(--t3);font-size:var(--f-2);font-weight:400}
  .wait,.buttons,section > p:not(.sr){padding:12px var(--gut)}
  li{border-bottom:1px solid var(--ln)}
  .name,label{display:flex;flex-wrap:wrap;align-items:center;gap:2px 11px;min-height:max(40px,var(--ctl));padding:4px var(--gut)}
  label{padding-left:calc(var(--gut) + 33px);cursor:pointer}
  label:hover{background:var(--hov)}
  fieldset{margin:0;padding:0;border:0}
  .tiny{flex:none;transform:scale(.8)}
  .title{font-weight:500;overflow-wrap:anywhere}
  .detail,.state{color:var(--t3);overflow-wrap:anywhere}
  .state{margin-left:auto}
</style>
