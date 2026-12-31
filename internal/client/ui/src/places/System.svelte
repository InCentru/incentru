<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { sure } from "../lib/sure.svelte";
  import { untrack } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { t, tn } from "../lib/i18n";
  import { updateIntegration } from "../lib/integrationupdate";
  import { to } from "../lib/router";
  import { canSignIn, openWindow, signIn, Stopped } from "../lib/signin";
  import { answers, app, ask, find, inSystem, keep, refreshOverview, toast } from "../lib/store.svelte";
  import { keeps, manages } from "../lib/target.svelte";
  import type { ConnectionDetail, ConnectorInfo, IntegrationEntry, Integrations, TestResult as Result } from "../lib/systemtypes";
  import type { CheckUpSummary, Health, IndexView, TaskSummary } from "../lib/types";
  import { when } from "../lib/when";
  import { updatedNow, updating } from "../lib/updateall.svelte";
  import type { OwnActions } from "../lib/ownactions";
  import ActionGroups from "../parts/ActionGroups.svelte";
  import Wait from "../parts/Wait.svelte";
  import AddAction from "../parts/AddAction.svelte";
  import { type Offer, offers } from "../parts/suggestions";
  import Suggestions from "../parts/Suggestions.svelte";
  import Button from "../parts/Button.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Mark from "../parts/Mark.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Section from "../parts/Section.svelte";
  import SetupSteps from "../parts/SetupSteps.svelte";
  import Switch from "../parts/Switch.svelte";
  import SignInWait from "../parts/SignInWait.svelte";
  import SystemForm from "../parts/SystemForm.svelte";
  import TestResult from "../parts/TestResult.svelte";
  import { newCheckUp } from "./checkup";
  import { cards } from "./systems";
  import { withoutTasks } from "./actions";
  import { type Advice, failed as failedChecks, listed, passed, type SystemWatch, todo, todoLine } from "./system";

  const name = $derived(app.route.arg || "");
  let detail = $state<ConnectionDetail | null>(null);
  let connector = $state<ConnectorInfo | null>(null);
  let advice = $state<Advice[]>([]);
  let offered = $state<Offer[]>([]);
  let tasks = $state.raw<TaskSummary[]>([]);
  let watches = $state.raw<SystemWatch[]>([]);
  let error = $state("");
  let checkedUp = $state.raw<CheckUpSummary>();
  // The system's integration in the marketplace, which says when a newer version is on offer.
  let market = $state.raw<IntegrationEntry>();
  // The actions added to its integration, and what a new one starts from.
  let own = $state.raw<OwnActions>();

  const readOwn = (who: string) =>
    get<OwnActions>(`/api/own-actions?system=${encodeURIComponent(who)}`).then((o) => { if (who === name) own = o; }, () => {});
  /** The tasks and actions change with the added ones. */
  function ownChanged() {
    const who = name;
    readOwn(who);
    ask("actions", "/api/actions").catch(() => {});
    get<TaskSummary[] | null>(`/api/tasks?system=${encodeURIComponent(who)}`).then((k) => { if (who === name) tasks = todo(k || []); }, () => {});
  }

  async function load(who: string) {
    error = "";
    try {
      const [d, all, o] = await Promise.all([
        get<ConnectionDetail>(`/api/connections/${encodeURIComponent(who)}`),
        get<ConnectorInfo[] | null>("/api/connectors"),
        manages() && !detail ? offers(who) : null,
      ]);
      if (who !== name) return;
      if (o) offered = o;
      detail = d;
      connector = (all || []).find((c) => c.key === d.connector) || null;
      if (manages()) get<Integrations>("/api/integrations").then((m) => { if (who === name) market = m.entries.find((e) => e.key === d.connector); }, () => {});
    } catch (e) {
      error = (e as Error).message;
    }
    if (!answers().overview) refreshOverview().catch(() => {});
    ask("index", "/api/index").catch(() => {});
    ask("connections", "/api/connections").catch(() => {});
    ask("clients", "/api/clients").catch(() => {});
    ask("actions", "/api/actions").catch(() => {});
    if (manages() && !answers().health) ask("health", "/api/health").catch(() => {});
    get<TaskSummary[] | null>(`/api/tasks?system=${encodeURIComponent(who)}`).then((k) => (tasks = todo(k || [])), () => (tasks = []));
    get<SystemWatch[] | null>(`/api/connections/${encodeURIComponent(who)}/watches`).then((l) => { if (who === name) watches = l || []; }, () => {});
    if (keeps()) get<CheckUpSummary[] | null>("/api/check-ups").then((l) => (checkedUp = (l || []).find((c) => c.system === who)), () => {});
    if (manages()) readOwn(who);
    if (!manages()) advice = [];
    else get<{ items: Advice[] | null }>("/api/recommendations")
      // Advice that only leads back to this page says nothing the page doesn't already show.
      .then((r) => (advice = (r.items || []).filter((a) => a.subject === who && !a.dismissed && a.link !== to("connections", who))), () => (advice = []));
  }
  $effect(() => {
    void app.routeId;
    const who = name;
    detail = connector = null;
    offered = [];
    checkedUp = undefined;
    market = undefined;
    own = undefined;
    watches = [];
    untrack(() => load(who));
  });

  const oneButton = $derived(!!connector?.sign_in && canSignIn(connector));
  const card = $derived(cards(answers(), () => oneButton).find((c) => c.name === name));
  const list = $derived(answers().index?.systems?.find((s) => s.system === name));
  const actions = $derived(withoutTasks((answers().actions || []).filter((a) => a.system === name), tasks));
  const test = $derived(detail?.last_test);
  const reads = $derived((detail?.actions || []).filter((a) => a.kind === "read").length);
  const changes = $derived((detail?.actions || []).length - reads);
  const locked = $derived((detail?.actions || []).filter((a) => a.locked).length);
  const asks = $derived((detail?.actions || []).filter((a) => a.kind !== "read" && a.always_approve).length);
  const imported = $derived(detail?.import === "imported");

  /** An AI tool is connected, so what it sees and does here matters. */
  const ai = $derived(!!answers().overview?.ai_connected);
  const broken = $derived(failedChecks(test));
  const toFix = $derived((!!card?.fix && manages()) || broken.length > 0 || advice.length > 0);

  let busy = $state("");
  let failed = $state<Record<string, string>>({});
  async function run(key: string, work: () => Promise<void>) {
    busy = key;
    delete failed[key];
    try {
      await work();
    } catch (e) {
      if (!(e instanceof Stopped)) failed[key] = (e as Error).message;
    }
    busy = "";
  }

  // check tests the system again and keeps what the checks now say. The test may have filled in a
  // setting nobody chose, so the settings are read again.
  const check = () => run("check", async () => {
    const who = name;
    const r = await post<Result>(`/api/connections/${encodeURIComponent(who)}/test`, {});
    if (who !== name) return;
    if (detail) detail = { ...detail, last_test: r };
    const now = await get<ConnectionDetail>(`/api/connections/${encodeURIComponent(who)}`);
    if (who === name) detail = { ...now, last_test: r };
    if (manages()) keep({ health: await get<Health>("/api/health") });
  });

  // update puts the marketplace's version of the integration in place, then checks the system with it.
  const update = () => run("update", async () => {
    await updateIntegration(market!.key, market!.name);
    await load(name);
    await check();
  });

  let waiting = $state.raw<AbortController | null>(null);
  let form = $state<SystemForm>();
  let settings = $state<HTMLDetailsElement>();
  let details = $state<HTMLDetailsElement>();

  // fix does what the problem's button says: sign in again at once when the system can, or open
  // the sign-in details otherwise.
  function fix() {
    const f = card?.fix;
    if (!f) return;
    if (f.signIn) {
      const win = openWindow();
      run("fix", async () => {
        const stop = (waiting = new AbortController());
        const handle = await signIn(detail!.connector, name, {}, win, { signal: stop.signal }).finally(() => (waiting = null));
        await put(`/api/connections/${encodeURIComponent(name)}`, { set: {}, secrets: {}, unset: [], sign_in: handle });
        toast(t("Signed in to {name} again.", { name }));
        await check();
      });
    } else if (f.action && card?.item) {
      const item = card.item;
      run("fix", async () => {
        const health = await post<Health>("/api/health/fix", { action: f.action, subject: item.subject || "" });
        keep({ health });
        if (health.message) toast(health.message);
      });
    } else if (settings && details) {
      settings.open = details.open = true;
      details.scrollIntoView({ block: "start" });
    }
  }

  const save = () => run("save", async () => {
    if (!form?.validate()) return;
    const d = form.draft();
    detail = await put<ConnectionDetail>(`/api/connections/${encodeURIComponent(name)}`, d);
    toast(t("Saved."));
    await check();
  });

  const setOutside = (on: boolean) => run("outside", async () => {
    detail = await put<ConnectionDetail>(`/api/connections/${encodeURIComponent(name)}`, { outside_content: on });
  });

  // under puts the system under a client, or under none.
  const clients = $derived(answers().clients || []);
  const under = (id: string) => run("client", async () => {
    await put(`/api/connections/${encodeURIComponent(name)}`, { client: id });
    if (detail) detail = { ...detail, client: id };
    await Promise.all([ask("connections", "/api/connections"), ask("clients", "/api/clients")]);
    toast(t("Saved."));
  });

  const setList = (edit: { off?: boolean; limit?: number }) => run("list", async () => {
    keep({ index: await put<IndexView>(`/api/index/${encodeURIComponent(name)}`, edit) });
  });

  const setWatch = (key: string, on: boolean) => run("watch", async () => {
    watches = (await put<SystemWatch[] | null>(`/api/connections/${encodeURIComponent(name)}/watches/${encodeURIComponent(key)}`, { on })) || [];
  });

  let about = $state("");
  $effect(() => {
    about = detail?.description || "";
  });
  const describe = () => run("about", async () => {
    detail = await put<ConnectionDetail>(`/api/connections/${encodeURIComponent(name)}`, { description: about });
    toast(t("Saved."));
  });

  async function remove() {
    if (!(await sure(t("Remove {name}? incentru forgets its sign-in and stops looking after it. Nothing changes in {name} itself.", { name }), t("Remove")))) return;
    run("remove", async () => {
      await api("DELETE", `/api/connections/${encodeURIComponent(name)}`);
      refreshOverview().catch(() => {});
      toast(t("{name} is removed.", { name }));
      location.hash = "#systems";
    });
  }

  const LIMITS = [1_000, 10_000, 50_000, 200_000, 1_000_000];
</script>

<PageHeader title={name} line={connector?.description}>
  {#snippet picture()}<Mark url={detail?.logo || card?.logo} label={detail?.connector || name} />{/snippet}
  {#if card}<p class="state"><Dot state={card.dot} />{card.state}</p>{/if}
</PageHeader>

{#if error}<ErrorBox text={error} />{/if}

{#if detail}
  {#if manages()}<Suggestions bind:entries={offered} changed={() => load(name)} />{/if}
  <Section id="doing" title={t("How it's doing")}>
    <div class="tiles">
      <div class="tile">
        <span class="label">{t("Answering")}</span>
        <span class="value">{test ? (test.works ? t("Yes") : t("No")) : t("Not checked yet")}</span>
        {#if test?.tested}<span class="note">{t("Checked {when}", { when: when(test.tested) })}</span>{/if}
      </div>
      {#if test?.system_version}
        <div class="tile">
          <span class="label">{t("Version")}</span>
          <span class="value">{test.system_version}</span>
        </div>
      {/if}
    </div>
    {#if passed(test).length}
      <ul class="checks">
        {#each passed(test) as c, i (i)}
          <li><Dot state={c.ok ? "ok" : "none"} />
            <span>{c.title}{#if c.detail}<span class="note">{" · " + c.detail}</span>{/if}</span></li>
        {/each}
      </ul>
    {/if}
    {#if market?.why && !updatedNow(market.key)}<p class="note">{market.why}</p>{/if}
    {#if test && !test.works}<TestResult result={test} />{/if}
    {#if failed.check}<ErrorBox text={failed.check} />{/if}
    <div class="buttons">
      <Button disabled={!!busy} onclick={check}>{busy === "check" ? t("Checking…") : t("Check now")}</Button>
      <Wait on={busy === "check"} what={t("Checking that {system} answers", { system: name })} kinds={["test", "check"]} system={name} />
      {#if !toFix && keeps()}<Button href={newCheckUp(name)}>{t("See what to fix")}</Button>{/if}
    </div>
    {#if checkedUp}<p class="note">{t("Check-up")} {when(checkedUp.made)}: <a href={to("checkup", checkedUp.id)}>{checkedUp.words}</a>{#if checkedUp.change}{" · " + checkedUp.change}{/if}</p>{/if}
  </Section>

  {#if market?.update && !updatedNow(market.key)}
    <article class="problem offer">
      <p>{t("A newer version of the {name} integration is available. You have {version}.", { name: market.name, version: market.current || market.installed || market.bundled || "" })}</p>
      {#if market.withdrawn}<p>{t("Its maker withdrew it: {reason}", { reason: market.withdrawn })}</p>{/if}
      {#if failed.update}<ErrorBox text={failed.update} />{/if}
      <div class="buttons">
        <Button disabled={!!busy || updating()} onclick={update}>{busy === "update" ? t("Working…") : t("Update to {version}", { version: market.update })}</Button>
        <Wait on={busy === "update"} what={t("Updating the integration of {system}", { system: name })} kinds={["install", "integrations"]} />
      </div>
    </article>
  {:else if failed.update}<ErrorBox text={failed.update} />{/if}

  {#if toFix}
    <Section id="fix" title={t("What needs a fix")}>
    {#if card?.fix && manages()}
      <article class="problem">
        <p>{card.line}</p>
        {#if failed.fix}<ErrorBox text={failed.fix} />{/if}
        {#if waiting && connector}<SignInWait system={connector} onstop={() => waiting?.abort()} />{/if}
        <div class="buttons">
          <Button kind="primary" disabled={!!busy} onclick={fix}>{busy === "fix" ? t("Working…") : card.fix.label}</Button>
          <Wait on={busy === "fix"} what={t("Putting {system} right", { system: name })} kinds={["test", "list", "install"]} system={name} />
        </div>
      </article>
    {/if}
      {#if broken.length || advice.length}
        <ul class="tasks lines one">
          {#each broken as c, i (i)}
            <li class="item"><span><Dot state="bad" /> {c.title}{#if c.detail}<span class="note">{" · " + c.detail}</span>{/if}</span>{#if c.fix}<span class="note">{c.fix}</span>{/if}</li>
          {/each}
          {#each advice as a (a.id)}
            <li><a class="whole" href={a.link || "#"}><span>{a.message}</span>{#if a.action}<span class="note">{a.action}</span>{/if}</a></li>
          {/each}
        </ul>
      {/if}
      {#if keeps()}<div class="buttons"><Button href={newCheckUp(name)}>{t("See what to fix")}</Button></div>{/if}
    </Section>
  {/if}

  {#if tasks.length || actions.length || own?.can}
    <Section id="todo" title={t("What you can do")} more={tasks.length ? { label: t("All tasks"), href: to("tasks", name) } : undefined}>
      {#if tasks.length}
        <ul class="tasks lines one">
          {#each tasks as task (task.id)}
            {@const line = todoLine(task, tasks)}
            <li><a class="whole" href={to("task", task.id)}><span>{task.title}</span>{#if line}<span class="note">{line}</span>{/if}</a></li>
          {/each}
        </ul>
      {/if}
      {#if actions.length}
        <details class="fold">
          <summary>{t("Everything you can do here")}</summary>
          <div class="inner">{#key name}<ActionGroups {name} {actions} kinds={list?.kinds} />{/key}</div>
        </details>
      {/if}
      {#if own?.can}{#key name}<AddAction system={name} {own} changed={ownChanged} />{/key}{/if}
    </Section>
  {/if}

  {#if list?.kinds?.length}
    <Section id="here" title={t("What's here")}>
      <div class="tiles">
        {#each list.kinds as k (k.kind + k.label)}
          <button type="button" class="tile open" onclick={() => find(k.query || `${k.label} ${inSystem(name)}`)}>
            <span class="value">{k.count.toLocaleString()}</span>
            <span class="label">{k.label}</span>
          </button>
        {/each}
      </div>
      {#each list.notes || [] as note (note)}
        <p class="note">{note}</p>
      {/each}
    </Section>
  {/if}

  {#if manages()}
  <Section id="watch" title={t("What incentru watches here")} more={{ label: t("All routines"), href: "#routines" }}>
    <div class="rows lines">
      <div class="row">
        <div class="words">
          <span class="what">{t("What's here, and what changes")}</span>
          <span class="note">{t("Names and titles, encrypted on this computer, so Find answers at once and you see what changed.")}</span>
          {#each listed(list) as line}<span class="note">{line}</span>{/each}
          {#if list && list.state !== "idle" && list.state !== "off" && list.words}<span class="note">{list.words}</span>{/if}
        </div>
        <Switch label={t("What's here, and what changes")} on={!!list && list.state !== "off"} disabled={!list || !!busy}
          onchange={(on) => setList({ off: !on })} />
      </div>
      {#each watches as w (w.key)}
        <div class="row">
          <div class="words">
            <span class="what">{w.title}</span>
            {#if w.on || w.last}<span class="note">{w.last ? t("Looked {when}", { when: when(w.last) }) : t("Not looked yet")}</span>{/if}
          </div>
          <Switch label={w.title} on={w.on} disabled={!!busy} onchange={(on) => setWatch(w.key, on)} />
        </div>
      {/each}
    </div>
    {#if failed.list}<ErrorBox text={failed.list} />{/if}
    {#if failed.watch}<ErrorBox text={failed.watch} />{/if}
  </Section>

  <details class="fold" bind:this={settings}>
    <summary>{t("Settings")}</summary>
    <div class="inner">
      {#if clients.length}
        <label class="client">
          <span>{t("Client")}</span>
          <select class="in select" value={detail.client || ""} disabled={!!busy} onchange={(e) => under(e.currentTarget.value)}>
            <option value="">{t("No client")}</option>
            {#each clients as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
          </select>
          {#if detail.client}<a href={to("client", detail.client)}>{t("See the client")}</a>{/if}
        </label>
        {#if failed.client}<ErrorBox text={failed.client} />{/if}
      {/if}
      <div class="rows lines">
        {#if list && list.state !== "off"}
          <div class="row">
            <label class="words" for="keep-up-to">
              <span class="what">{t("How many to keep")}</span>
              <span class="note">{t("A very large system is listed only up to this many.")}</span>
            </label>
            <select id="keep-up-to" class="in select" value={list.limit} disabled={!!busy}
              onchange={(e) => setList({ limit: Number((e.currentTarget as HTMLSelectElement).value) })}>
              {#each [...new Set([...LIMITS, list.limit || 0])].filter(Boolean).sort((a, b) => a - b) as n (n)}
                <option value={n}>{t("Up to {n}", { n: n.toLocaleString() })}</option>
              {/each}
            </select>
          </div>
        {/if}
        <div class="row">
          <div class="words">
            <span class="what">{t("Text people outside can write here")}</span>
            <span class="note">{t("Such as tickets, comments or mail. Every change asked for after reading it waits for your OK.")}</span>
          </div>
          <Switch label={t("Text people outside can write here")} on={detail.outside_content} disabled={!!busy} onchange={setOutside} />
        </div>
        <div class="row">
          <div class="words">
            <span class="what">{changes ? t("incentru may look and change things.") : t("incentru may only look.")}</span>
            <span class="note">
              {!answers().overview || !changes ? ""
                : answers().overview?.approve_changes ? t("Every change waits for your OK.")
                : asks ? tn(asks, "{n} kind of change always waits for your OK.", "{n} kinds of change always wait for your OK.")
                  : t("Changes run without asking.")}
              {#if locked}{tn(locked, "{n} action is turned off.", "{n} actions are turned off.")}{/if}
            </span>
          </div>
          <Button href="#settings">{t("Change")}</Button>
        </div>
        {#if ai}
          <div class="row">
            <div class="words">
              <span class="what">{t("What your AI tool sees")}</span>
              <span class="note">{detail.privacy}</span>
            </div>
            <Button href={to("privacy", name)}>{t("Change")}</Button>
          </div>
        {/if}
        {#if ai}
          <div class="row">
            <label class="words" for="about">
              <span class="what">{t("What AI tools are told about it")}</span>
              <span class="note">{t("Left empty, they get the system's own description.")}</span>
            </label>
            <textarea id="about" class="in select area" bind:value={about} rows="3"></textarea>
            {#if failed.about}<ErrorBox text={failed.about} />{/if}
            <Button disabled={!!busy} onclick={describe}>{t("Save")}</Button>
          </div>
        {/if}
      </div>
      {#if failed.outside}<ErrorBox text={failed.outside} />{/if}
      <details class="fold small" bind:this={details}>
        <summary>{t("Sign-in details")}</summary>
        <div class="inner">
          {#if imported}<p class="note">{t("These came from another computer with the rest of your setup. Change them there, or add this system again here.")}</p>{/if}
          {#if connector}
            {#key detail.updated}<SystemForm bind:this={form} {connector} mode="edit" {detail} {name} disabled={imported} />{/key}
            <SetupSteps {connector} />
          {/if}
          {#if failed.save}<ErrorBox text={failed.save} />{/if}
          <div><Button kind="primary" disabled={!!busy || imported} onclick={save}>{busy === "save" ? t("Working…") : t("Save changes")}</Button></div>
          <Wait on={busy === "save"} what={t("Saving, and checking that {system} answers", { system: name })} kinds={["test"]} system={name} />
        </div>
      </details>
      {#if failed.remove}<ErrorBox text={failed.remove} />{/if}
      <div><Button kind="quiet" disabled={!!busy} onclick={remove}>{t("Remove this system")}</Button></div>
    </div>
  </details>
  {/if}
{/if}

<Wait on={!detail && !error} what={t("Reading how {system} is doing", { system: name })} />

<style>
  .tasks a > span:first-child,.item > span:first-child{flex:0 1 340px}
  .open:hover .value{color:var(--acl)}
  .state{display:flex;align-items:center;gap:7px;color:var(--t2)}
  .client{display:flex;flex-wrap:wrap;align-items:center;gap:8px;color:var(--t2)}
  .problem{display:flex;flex-direction:column;gap:9px;padding:12px 14px;border-radius:var(--r);background:var(--ba-w)}
  .offer{background:var(--btn)}
  .tiles{display:flex;flex-wrap:wrap;gap:8px 32px}
  .tile.open{min-height:var(--ctl);min-width:44px}
  .tile{display:flex;flex-direction:column;padding:0;border:0;background:none;text-align:left}
  .tile.open{cursor:pointer}
  .label{font-size:var(--f-2);color:var(--t3)}
  .label::first-letter{text-transform:uppercase}
  .value{font-size:var(--f-t);font-weight:500;overflow-wrap:anywhere}
  .note{font-size:var(--f-2);color:var(--t2)}
  .checks{display:flex;flex-direction:column;gap:5px}
  .checks li{display:flex;align-items:baseline;gap:7px}
  .row{justify-content:space-between}
  .words{flex:1 1 320px;display:flex;flex-direction:column}
  .what{font-weight:500}
  .select{width:auto;max-width:100%}
  .area{width:100%}
  .inner{display:flex;flex-direction:column;gap:14px;padding-top:6px}
</style>
