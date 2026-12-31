<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { get } from "../lib/api";
  import { locale, t, tn } from "../lib/i18n";
  import { belongs, type Hit, idOf, offWords, pageOfItem } from "../lib/palette";
  import { setPicked } from "../lib/picked";
  import { to } from "../lib/router";
  import { answers } from "../lib/store.svelte";
  import { number } from "../lib/things";
  import type { Account, FindItem, PersonView, ThingView } from "../lib/types";
  import { when } from "../lib/when";
  import { actionsFor, type Fit, fitting, forPerson } from "../places/fits";
  import Brief from "./Brief.svelte";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import Slab from "./Slab.svelte";

  /** The chosen row of Find: who or what it is, and what can be done with it. */
  let { item, hit, asked, onsearch }: {
    item?: FindItem;
    hit?: Hit;
    /** The task the search asks for, which is then the main button. */
    asked?: { id: string; title: string };
    onsearch: (q: string) => void;
  } = $props();

  const FEW = 6;
  const SOON = 120; // the arrows go past many rows: only the one they stop at is asked for
  let person = $state.raw<PersonView | null>(null);
  let thing = $state.raw<ThingView | null>(null);
  let gone = $state("");
  let all = $state(false);
  const id = $derived(item ? idOf(item) : "");

  $effect(() => {
    const want = id;
    const it = untrack(() => item);
    gone = "";
    all = false;
    if (!it) return;
    const timer = setTimeout(async () => {
      try {
        if (it.kind === "person") {
          const got = await get<PersonView>(`/api/people/${encodeURIComponent(it.id)}?items=1&peek`);
          if (id === want) person = got;
        } else {
          const got = await get<ThingView>(`/api/things/${encodeURIComponent(it.ref || "")}?items=5&peek`);
          if (id === want) thing = got;
        }
      } catch (e) {
        if (id === want) gone = (e as Error).message;
      }
    }, SOON);
    return () => clearTimeout(timer);
  });

  const who = $derived(item?.kind === "person" && person?.id === item.id ? person : null);
  const what = $derived(item && item.kind !== "person" && thing?.ref === item.ref ? thing : null);
  const tasks = $derived(answers().tasks || []);
  const can = $derived<{ fits: Fit[]; main?: string }>(who ? forPerson(tasks, who) : what ? { fits: fitting(tasks, what.kind, [what.system]) } : { fits: [] });
  const main = $derived(asked && item?.kind === "person" ? { id: asked.id, label: asked.title } : can.fits.find((f) => f.id === can.main));
  const others = $derived(can.fits.filter((f) => f.id !== main?.id));
  const actions = $derived(what ? actionsFor(answers().actions || [], tasks, what.kind, what.label, [what.system]).length : 0);

  const line = $derived(item?.kind === "person" ? belongs(item).filter(Boolean).join(" · ") : [item?.label, item?.system, item && number(item)].filter(Boolean).join(" · "));
  const same = (a = "", b = "") => a.trim().toLowerCase() === b.trim().toLowerCase();
  const logins = $derived([...new Set((who?.accounts || []).map((a) => a.login || "").filter((l) => l && !same(l, item?.detail)))].join(", "));
  const step = $derived.by(() => {
    const said = (who?.accounts || []).filter((a) => a.on !== false && typeof a.two_step === "boolean");
    const none = said.filter((a) => !a.two_step).map((a) => a.system);
    return !said.length ? "" : !none.length ? t("On") : none.length === said.length ? t("Not set up") : t("Not in {system}", { system: none.join(", ") });
  });
  const groups = $derived([...new Set((who?.accounts || []).flatMap((a) => a.groups))]);
  const facts = $derived(
    item?.kind === "person"
      ? [
          { label: t("Email"), value: item.detail && !same(item.detail, item.title) ? item.detail : "" },
          { label: t("Login"), value: logins },
          { label: t("Signed in"), value: when(item.seen) },
          { label: t("Second step"), value: step },
        ].filter((f) => f.value)
      : [
          { label: t("State"), value: item?.state || "" },
          { label: t("Changed"), value: when(item?.updated) },
          ...(what?.facts || []).slice(0, FEW),
        ].filter((f) => f.value),
  );
  const members = $derived(what?.kind === "group" ? what.links[0] : undefined);
  const held = $derived(members ? members.items.length + members.values.length + (members.more || 0) : 0);
  const on = (a: Account, off: boolean) => (a.on === false ? t("Turned off") : a.on ? (off ? t("Still on") : t("On")) : t("On or off: not known"));
</script>

<aside class="chosen" aria-label={t("What is chosen")}>
  {#if item}
    {@const it = item}
    {#key id}
      <div class="sheet">
        <div class="top">
          <h2>{it.title}</h2>
          {#if line}<p class="line">{line}</p>{/if}
          {#each it.new || [] as n (n.system)}<p class="new">{t("Found in {system}, not in the list yet.", { system: n.system })}</p>{/each}
          {#if who?.namesakes}<p class="same">{tn(who.namesakes, "One other person has the same name.", "{n} others have the same name.")}</p>{/if}
          <p><a href={pageOfItem(it)}>{it.kind === "person" ? t("Open their page") : t("Open its page")}</a></p>
        </div>
        {#if main}<div><Button kind="primary" href={to("task", main.id)} onclick={() => setPicked(main.id, it)}>{main.label}</Button></div>{/if}
        {#if facts.length}<dl>{#each facts as f, i (i)}<dt>{f.label}</dt><dd>{f.value}</dd>{/each}</dl>{/if}
        {#if members && held}<p>{members.label}: {held.toLocaleString(locale())} <button type="button" class="link" onclick={() => onsearch(t("who is in {group}", { group: it.title }))}>{t("Show its people")}</button></p>{/if}
        {#if who}
          <section><h3>{t("Accounts")}</h3>
            <ul>{#each who.accounts as a (a.system + "/" + a.id)}<li><span class="cut">{a.system}</span><span class="state"><Dot state={a.on ? "ok" : "none"} />{on(a, !!offWords(it))}</span></li>{/each}</ul>
          </section>
          {#if groups.length}<section><h3>{t("Groups")}</h3><p class="soft">{groups.slice(0, 2 * FEW).join(", ")}{groups.length > 2 * FEW ? " " + tn(groups.length - 2 * FEW, "and {n} more", "and {n} more") : ""}</p></section>{/if}
        {/if}
        {#if others.length}
          <section><h3>{t("What you can do")}</h3>
            {#each all ? others : others.slice(0, FEW) as f (f.id)}
              <a class="do" href={to("task", f.id)} onclick={() => setPicked(f.id, it)}><span class="tiny"><Slab /></span><span>{f.label}</span></a>
            {/each}
            {#if others.length > FEW && !all}<Button kind="quiet" size="small" onclick={() => (all = true)}>{t("More tasks")}</Button>{/if}
          </section>
        {:else if actions}<p class="soft">{t("Its page has what you can do with it.")}</p>{/if}
        {#if gone}<p class="soft" role="alert">{gone}</p>{/if}
      </div>
    {/key}
  {:else if hit?.side}{#key hit.id}<Brief side={hit.side} />{/key}
  {:else if hit}
    <div class="top"><h2>{hit.title}</h2>{#if hit.detail}<p class="line">{hit.detail}</p>{/if}</div>
    {#if hit.href}<div><Button kind="primary" href={hit.href}>{t("Open its page")}</Button></div>{/if}
  {/if}
</aside>

<style>
  .chosen{position:sticky;top:var(--head);flex:none;align-self:flex-start;display:flex;flex-direction:column;gap:18px;width:var(--pane-w);height:calc(100vh - var(--head));padding:18px 18px 22px;border-left:1px solid var(--ln);background:var(--pane);overflow:auto;scrollbar-width:thin;scrollbar-color:var(--ln2) transparent}
  .sheet{display:flex;flex-direction:column;gap:18px;animation:ic-fade var(--in) var(--ease) both}
  .top{display:flex;flex-direction:column;gap:3px}
  h2{font-size:var(--f-t);line-height:1.35}
  h3{padding-bottom:5px;font-weight:500}
  .line,dt,.new{color:var(--t3)}
  .same,.soft,.state{color:var(--t2)}
  .new{color:var(--acl)}
  a,.link{color:var(--acl);font-weight:500;text-decoration:none}
  a:hover,.link:hover{text-decoration:underline}
  .link{padding:0;border:0;background:none;cursor:pointer}
  dl{display:grid;grid-template-columns:92px minmax(0,1fr);gap:7px 10px}
  li{display:flex;align-items:center;gap:9px;min-height:32px;border-top:1px solid var(--ln)}
  .cut{flex:1;min-width:0;overflow-wrap:anywhere}
  .state{display:flex;align-items:center;gap:7px}
  .do{display:flex;align-items:center;gap:10px;min-height:max(34px,var(--ctl));margin:0 -8px;padding:4px 8px;border-radius:var(--r);color:var(--t1);transition:background var(--fast)}
  .do:hover{background:var(--hov);text-decoration:none}
  .tiny{flex:none;transform:scale(.8)}
  @media (max-width:640px){.chosen{display:none}}
</style>
