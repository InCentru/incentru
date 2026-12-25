<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // Found looks at an address the person typed, says which systems are there and adds the ticked
  // ones with one press: one approval on the site's own page serves all that share it.
  import { onDestroy, untrack } from "svelte";
  import { ApiError, post } from "../lib/api";
  import { setSettings } from "../lib/draft";
  import { t } from "../lib/i18n";
  import { to } from "../lib/router";
  import { openWindow, signIn, Stopped } from "../lib/signin";
  import { refreshOverview } from "../lib/store.svelte";
  import type { TestResult } from "../lib/systemtypes";
  import { nameFor, press, pressWords, ticked, way, type Found, type FoundSystem } from "../places/recognise";
  import { WEBSITE } from "../places/systems";
  import Button from "./Button.svelte";
  import Dot from "./Dot.svelte";
  import FailedChecks from "./FailedChecks.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Mark from "./Mark.svelte";
  import SignInWait from "./SignInWait.svelte";

  let { address, taken, onadded }: {
    /** The address as the person typed it. */
    address: string;
    /** The names other systems already have. */
    taken: string[];
    /** Called for each system added, with what its first check found. */
    onadded?: (name: string, key: string, result?: TestResult) => void;
  } = $props();

  let found = $state<Found | null>(null);
  let problem = $state("");
  // tries counts the looks at this address: another one starts when it changes.
  let tries = $state(0);
  let picked = $state<string[]>([]);
  // What became of each system in this list, by key.
  let added = $state<Record<string, { name: string; result?: TestResult }>>({});
  let failed = $state<Record<string, string>>({});
  let busy = $state(false);
  let waiting = $state.raw<{ system: { sign_in_type?: string }; stop: AbortController } | null>(null);
  let names: string[] = untrack(() => [...taken]);

  $effect(() => {
    const typed = address;
    void tries;
    let over = false;
    found = null;
    problem = "";
    added = {};
    failed = {};
    post<Found>("/api/recognise", { address: typed })
      .then((f) => {
        if (over) return;
        found = f;
        picked = ticked(f.systems);
      })
      .catch((e: Error) => {
        if (!over) problem = e.message;
      });
    return () => (over = true);
  });
  onDestroy(() => waiting?.stop.abort());

  const left = $derived((found?.systems || []).filter((s) => !added[s.key]));
  const next = $derived(press(left, picked));
  const canAdd = $derived((found?.systems || []).some((s) => !s.have && !added[s.key] && way(s) !== "form"));

  function toggle(key: string) {
    picked = picked.includes(key) ? picked.filter((k) => k !== key) : [...picked, key];
  }

  /** bring installs the integration of a system when it is not on this computer. */
  async function bring(s: FoundSystem): Promise<boolean> {
    if (s.here) return true;
    try {
      await post("/api/integrations/install", { key: s.key, version: "" });
      s.here = true;
      return true;
    } catch (e) {
      failed[s.key] = (e as Error).message;
      return false;
    }
  }

  async function save(s: FoundSystem, handle?: string) {
    const name = nameFor(s, found!.address, names);
    names.push(name);
    try {
      const saved = await post<{ name?: string }>("/api/connections", { name, connector: s.key, set: s.set, secrets: {}, sign_in: handle });
      const as = saved?.name || name;
      const result = await post<TestResult>(`/api/connections/${encodeURIComponent(as)}/test`, {}).catch(() => undefined);
      added[s.key] = { name: as, result };
      onadded?.(as, s.key, result);
    } catch (e) {
      names = names.filter((n) => n !== name);
      failed[s.key] = (e as Error).message;
    }
  }

  /** approve signs in once for the systems of one group and saves each of them. */
  async function approve(group: FoundSystem[], win: Window | null) {
    const ready: FoundSystem[] = [];
    for (const s of group) if (await bring(s)) ready.push(s);
    if (!ready.length) {
      win?.close();
      return;
    }
    const [first, ...rest] = ready;
    const stop = new AbortController();
    waiting = { system: { sign_in_type: first.sign_in }, stop };
    try {
      const handle = await signIn(first.key, "", first.set, win, { also: rest.map((s) => s.key), signal: stop.signal });
      waiting = null;
      for (const s of ready) await save(s, handle);
    } catch (e) {
      if (e instanceof Stopped) return;
      for (const s of ready) {
        // A button that can't work here leaves the form as the way to add it.
        if (e instanceof ApiError && e.byHand) s.problem = e.message;
        else failed[s.key] = (e as Error).message;
      }
    } finally {
      waiting = null;
    }
  }

  async function add() {
    const now = next;
    // The page to approve on opens inside the click, or the browser blocks it.
    const win = now.approve.length ? openWindow() : null;
    busy = true;
    failed = {};
    // One that fails doesn't undo or stop the others.
    await Promise.all([(async () => { for (const s of now.now) await save(s); })(), now.approve.length ? approve(now.approve, win) : undefined]);
    refreshOverview().catch(() => {});
    busy = false;
  }

  /** form opens a system's own form with what the address already says filled in. */
  async function form(s: FoundSystem) {
    busy = true;
    if (await bring(s)) {
      setSettings(s.key, s.set, !!s.problem);
      location.hash = to("connect", s.key);
    }
    busy = false;
  }

  function line(s: FoundSystem): string {
    if (s.have) return t("Already added as {name}.", { name: s.have });
    if (s.problem) return s.problem;
    if (s.key === WEBSITE) return t("Whether it is up, its certificate, its domain and broken links. No sign-in needed.");
    return way(s) === "approve" ? t("You approve it on the site's own page. Nothing to copy.") : t("Its address is filled in. It needs a sign-in you type or paste.");
  }
</script>

<section class="found" aria-label={t("What is at this address")} aria-busy={!found && !problem}>
  {#if problem}
    <ErrorBox text={problem} />
    <div><Button onclick={() => tries++}>{t("Try again")}</Button></div>
  {:else if !found}
    <p class="dim" role="status">{t("Looking at {address}…", { address })}</p>
  {:else}
    <div class="says" role="status">
      <h2>{found.says}</h2>
      <p class="dim">{found.moved ? t("It sent incentru on to {address}, so that address is used.", { address: found.address }) : found.address}</p>
    </div>
    <ul>
      {#each found.systems as s (s.key)}
        {@const done = added[s.key]}
        {@const how = way(s)}
        <li>
          {#if how !== "form" && !s.have && !done}
            <input type="checkbox" id="found-{s.key}" checked={picked.includes(s.key)} disabled={busy} onchange={() => toggle(s.key)} />
          {/if}
          <Mark url={s.logo} label={s.name} size={48} />
          <div class="about">
            <label for="found-{s.key}">{s.name}</label>
            {#if done}
              <p><Dot state={done.result && !done.result.works ? "warn" : "ok"} />
                {done.result && !done.result.works
                  ? t("Added as {name}, but its check says: {problem}", { name: done.name, problem: done.result.title || t("This doesn't work yet.") })
                  : t("Added as {name}.", { name: done.name })}</p>
              <FailedChecks result={done.result} />
            {:else}
              <p>{line(s)}</p>
              {#if how === "approve" && !s.have && s.sign_in_note}<p>{s.sign_in_note}</p>{/if}
            {/if}
            {#if failed[s.key]}<ErrorBox text={failed[s.key]} />{/if}
          </div>
          {#if done || s.have}
            <Button href={to("connections", done?.name || s.have!)}>{t("Open")}</Button>
          {:else if how === "form" || failed[s.key]}
            <Button disabled={busy} onclick={() => form(s)}>{s.key === WEBSITE || how === "form" && !s.problem ? t("Set up") : t("Set it up by hand")}</Button>
          {/if}
        </li>
      {/each}
    </ul>
    {#if waiting}
      <SignInWait system={waiting.system} onstop={() => waiting?.stop.abort()} />
    {/if}
    {#if canAdd}
      <div><Button kind="primary" size="large" disabled={busy || !(next.now.length + next.approve.length)} onclick={add}>{busy ? t("Working…") : pressWords(next)}</Button></div>
    {/if}
  {/if}
</section>

<style>
  .found{display:flex;flex-direction:column;gap:20px;padding:24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .says{display:flex;flex-direction:column;gap:4px}
  h2{margin:0;font-size:21px;line-height:1.3;font-weight:600}
  p{margin:0}
  .dim{color:var(--text-2);font-size:15px;overflow-wrap:anywhere}
  ul{list-style:none;margin:0;padding:0;display:flex;flex-direction:column}
  li{display:flex;flex-wrap:wrap;align-items:center;gap:12px 16px;padding:14px 0;border-top:1px solid var(--border)}
  input{width:20px;height:20px;margin:0;accent-color:var(--primary)}
  .about{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:4px;font-size:15px;color:var(--text-2)}
  .about p{display:flex;align-items:baseline;gap:8px;overflow-wrap:anywhere}
  label{font-size:17px;font-weight:600;color:var(--text)}
</style>
