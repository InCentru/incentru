<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { type ComparedLine, type CompareView, differs, lineTitle, lineWords, matches, systemWords, writers } from "../lib/compare";
  import { t, tn } from "../lib/i18n";
  import { setFilled } from "../lib/picked";
  import { to } from "../lib/router";
  import type { FindItem, TaskInput } from "../lib/types";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Menu from "./Menu.svelte";
  import OpenIn from "./OpenIn.svelte";
  import Pick from "./Pick.svelte";
  import Section from "./Section.svelte";

  /**
   * What the systems say of one person or thing: what differs, what is the same, and how each system
   * stands. On a thing that is in one system only, it offers to say which one it is elsewhere.
   */
  let { person = "", thing = "", kind = "person", accounts = 0, me }: {
    person?: string;
    thing?: string;
    kind?: string;
    /** How many accounts the person has: it changes with what is said of who is who. */
    accounts?: number;
    /** The person, as a task is given them. */
    me?: FindItem;
  } = $props();

  let view = $state.raw<CompareView | null>(null);
  let failed = $state("");
  let busy = $state(false);
  const about = $derived(person ? { person } : { thing });
  const path = $derived(person ? `person/${encodeURIComponent(person)}` : `thing/${encodeURIComponent(thing)}`);

  $effect(() => {
    void accounts;
    const want = path;
    untrack(() => {
      view = null;
      failed = "";
      get<CompareView>(`/api/compare/${want}`).then(
        (got) => want === path && (view = got),
        (e: Error) => want === path && (failed = e.message),
      );
    });
  });

  // A system that was just changed is read again: its lines are shown again once it was.
  $effect(() => {
    if (!view?.systems.some((s) => s.reading)) return;
    const want = path;
    const timer = setTimeout(() => get<CompareView>(`/api/compare/${want}`).then((got) => want === path && !busy && (view = got), () => {}), 3000);
    return () => clearTimeout(timer);
  });

  let bringing = $state(false);
  let right = $state("");
  let ticked = $state<Record<string, boolean>>({});
  /** Only a system with something to give the others can be the right one. */
  const rights = $derived([...new Set((view?.systems || []).filter((s) => s.found === "found").map((s) => s.system))].filter((s) => matches(view!.lines, s).some((m) => m.can)));
  const chosen = $derived(right ? matches(view?.lines || [], right) : []);
  const isOn = (m: { line: ComparedLine; on: boolean }) => ticked[m.line.detail] ?? m.on;
  const picked = $derived(chosen.filter((m) => m.can && isOn(m)));

  function bring() {
    if (!view?.task || !picked.length) return;
    // Without a change to the ticks, the task decides, and shows what it leaves out.
    const all = chosen.every((m) => isOn(m) === m.on);
    setFilled(view.task, { ...(me ? { person: me } : { ref: thing }), right, ...(all ? {} : { details: picked.map((m) => m.line.detail) }) });
    location.hash = to("task", view.task);
  }

  async function say(edit: object) {
    busy = true;
    failed = "";
    const want = path;
    try {
      const got = await post<CompareView>("/api/compare/pairs", { ...about, ...edit });
      if (want === path) {
        view = got;
        one = two = "";
        other = null;
      }
    } catch (e) {
      if (want === path) failed = (e as Error).message;
    }
    busy = false;
  }

  const different = $derived((view?.lines || []).filter(differs));
  const same = $derived((view?.lines || []).filter((l) => l.state === "same"));
  const unknown = $derived((view?.lines || []).filter((l) => l.state === "not_known"));

  /** answers are what a person can say of a line that differs. */
  function answers(l: ComparedLine) {
    const out: { label: string; run: () => void }[] = [];
    const facts = l.values.filter((v) => (l.group ? v.state !== "no_group" : v.fact));
    if (facts.length < 2) return out;
    if (l.state === "different") out.push({ label: t("These mean the same"), run: () => say({ what: "value", line: l.detail }) });
    const odd = facts.length === 2 ? facts.slice(1) : facts;
    for (const v of odd)
      out.push({
        label: facts.length > 2
          ? t("{system} means something else", { system: v.system })
          : l.group ? t("Not the same group") : t("Not the same detail"),
        run: () => say({ what: "apart", line: l.detail, side: v.side }),
      });
    return out;
  }

  let one = $state("");
  let two = $state("");
  const key = (v: { side: string; fact?: string }) => `${v.side} ${v.fact}`;
  const pick = (k: string) => view?.alone.find((v) => key(v) === k);
  const alone = $derived((view?.alone || []).filter((v) => v.fact));
  const partners = $derived(alone.filter((v) => v.system !== pick(one)?.system));
  const canPair = $derived(new Set(alone.map((v) => v.system)).size > 1);
  const option = (v: { system: string; label?: string; text?: string }) => `${v.system}: ${v.label}${v.text ? ` (${v.text})` : ""}`;

  let other = $state<unknown>(null);
  const elsewhere = $derived<TaskInput>({ key: "other", label: t("The same in another system"), type: "record", required: false, pick: kind });
</script>

{#if view?.several}
  {@const v = view}
  <Section id="differences" title={t("What differs between systems")}>
    {#if failed}<ErrorBox text={failed} />{/if}
    {#if different.length}
      <ul class="lines">
        {#each different as l (l.detail)}
          {@const say = answers(l)}
          <li>
            <span class="words"><b>{lineTitle(l)}:</b> {lineWords(l)}{#each writers(l) as w (w)}<span class="note">{w}</span>{/each}</span>
            {#if say.length}<Menu label={t("Not right?")} name={t("Not right? {detail}", { detail: lineTitle(l) })} items={say.map((s) => ({ ...s, disabled: busy }))} />{/if}
          </li>
        {/each}
      </ul>
      {#if v.task && rights.length && (me || thing)}
        {#if !bringing}
          <div class="buttons"><Button kind="primary" onclick={() => { bringing = true; right = rights.length === 1 ? rights[0] : ""; ticked = {}; }}>{t("Bring it up to date")}</Button></div>
        {:else}
          <div class="bring">
            <label for="right-system">{t("Which system is right?")}</label>
            <select class="in" id="right-system" bind:value={right} onchange={() => (ticked = {})}>
              <option value="">{t("Choose…")}</option>
              {#each rights as r (r)}<option value={r}>{r}</option>{/each}
            </select>
            {#each chosen as m (m.line.detail)}
              <label class="tick">
                <input type="checkbox" disabled={!m.can} checked={isOn(m) && m.can} onchange={(e) => (ticked = { ...ticked, [m.line.detail]: e.currentTarget.checked })} />
                <span class="words"><b>{lineTitle(m.line)}:</b> {m.words}</span>
              </label>
              {#each m.there as system (system)}
                <p class="there">{t("Change it in {system}.", { system })} <OpenIn url={v.systems.find((s) => s.system === system && s.url)?.url} {system} /></p>
              {/each}
            {/each}
            <div class="buttons">
              <Button kind="primary" disabled={!picked.length} onclick={bring}>{t("See the changes")}</Button>
              <Button kind="quiet" onclick={() => (bringing = false)}>{t("Cancel")}</Button>
            </div>
          </div>
        {/if}
      {/if}
    {:else if v.lines.length}
      <p>{t("Nothing differs in what incentru could compare.")}</p>
    {:else}
      <p>{t("These systems have no detail in common that incentru can compare.")}</p>
    {/if}

    {#each [{ list: same, title: tn(same.length, "{n} detail is the same", "{n} details are the same") }, { list: unknown, title: tn(unknown.length, "{n} detail is known in one system only", "{n} details are known in one system only") }] as fold (fold.list)}
      {#if fold.list.length}
        <details class="fold">
          <summary>{fold.title}</summary>
          <ul class="lines">
            {#each fold.list as l (l.detail)}<li><span class="words"><b>{lineTitle(l)}:</b> {lineWords(l)}</span></li>{/each}
          </ul>
        </details>
      {/if}
    {/each}

    <ul class="systems">
      {#each v.systems as s (`${s.system} ${s.side}`)}
        <li>
          <b>{s.system}</b>
          <span>{systemWords(s, v.kind === "person")}</span>
          {#if s.reading}<span>{t("Reading it again…")}</span>{/if}
          {#if s.synced_from}<span>{t("Its details come from {source} by its own sync.", { source: s.synced_from })}</span>{/if}
        </li>
      {/each}
    </ul>

    {#if canPair || v.said.length}
      <details class="fold">
        <summary>{t("What counts as the same")}</summary>
        <div class="pairs">
          {#each v.said as s (s.id)}
            <div class="said"><span>{s.text}</span><Button disabled={busy} onclick={() => say({ what: "forget", id: s.id })}>{t("Take back")}</Button></div>
          {/each}
          {#if canPair}
            <p>{t("Two systems can have different names for one detail, such as Department and Team. Choose both to compare them for everybody.")}</p>
            <div class="two">
              <select class="in" aria-label={t("Detail in one system")} bind:value={one} onchange={() => (two = "")}>
                <option value="">{t("Choose…")}</option>
                {#each alone as a (key(a))}<option value={key(a)}>{option(a)}</option>{/each}
              </select>
              <select class="in" aria-label={t("The same detail in another system")} bind:value={two} disabled={!one}>
                <option value="">{t("Choose…")}</option>
                {#each partners as a (key(a))}<option value={key(a)}>{option(a)}</option>{/each}
              </select>
              <Button disabled={busy || !one || !two} onclick={() => {
                const [a, b] = [pick(one), pick(two)];
                if (a && b) say({ what: "detail", a: { side: a.side, fact: a.fact }, b: { side: b.side, fact: b.fact } });
              }}>{t("They are the same")}</Button>
            </div>
          {/if}
        </div>
      </details>
    {/if}
  </Section>
{:else if view && thing}
  <details class="fold">
    <summary>{t("Is it in another system too?")}</summary>
    <div class="pairs">
      {#if failed}<ErrorBox text={failed} />{/if}
      <p>{t("Choose the same one there, and incentru shows what differs between the two.")}</p>
      <div class="two">
        <Pick id="same-thing" input={elsewhere} bind:value={other} />
        <Button disabled={busy || !(other as FindItem | null)?.ref} onclick={() => say({ what: "thing", other: (other as FindItem).ref })}>{t("They are the same")}</Button>
      </div>
    </div>
  </details>
{/if}

<style>
  ul{list-style:none;margin:0;padding:0}
  .lines li{display:flex;align-items:center;justify-content:space-between;gap:6px 14px;padding:9px 0;border-top:1px solid var(--ln)}
  .words{min-width:0;overflow-wrap:anywhere}
  b{font-weight:600}
  .note{display:block;color:var(--t2);font-size:var(--f-2)}
  .bring{display:grid;gap:8px;padding:12px 0}
  .bring select{max-width:360px}
  .tick{display:flex;align-items:flex-start;gap:9px;min-height:var(--row)}
  .there{margin:0 0 0 26px;font-size:var(--f-2)}
  .buttons{display:flex;flex-wrap:wrap;gap:8px;margin-top:10px}
  .systems{margin-top:10px}
  .systems li{display:flex;flex-wrap:wrap;gap:2px 10px;padding:7px 0;border-top:1px solid var(--ln);color:var(--t2);font-size:var(--f-2)}
  .systems b{color:var(--t1)}
  .pairs{display:grid;gap:10px;padding:6px 0}
  .said{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px 14px}
  .said span{flex:1 1 280px;overflow-wrap:anywhere}
  .two{display:flex;flex-wrap:wrap;align-items:flex-start;gap:8px}
  .two select{flex:1 1 220px;min-width:0}
  p{color:var(--t2)}
</style>
