<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { get, post } from "../lib/api";
  import { need, pageOf } from "../lib/parts.svelte";
  import { t, tn } from "../lib/i18n";
  import { setPicked } from "../lib/picked";
  import { to } from "../lib/router";
  import { answers, app, ask, finding } from "../lib/store.svelte";
  import type { Account, FindItem, PersonView, TaskRun } from "../lib/types";
  import { names, when } from "../lib/when";
  import { keeps } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import Card from "../parts/Card.svelte";
  import Dot from "../parts/Dot.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Facts from "../parts/Facts.svelte";
  import Gone from "../parts/Gone.svelte";
  import Initials from "../parts/Initials.svelte";
  import Lately from "../parts/Lately.svelte";
  import Mark from "../parts/Mark.svelte";
  import OpenIn from "../parts/OpenIn.svelte";
  import MoreActions from "../parts/MoreActions.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Points from "../parts/Points.svelte";
  import SaveCopy from "../parts/SaveCopy.svelte";
  import Section from "../parts/Section.svelte";
  import SideHead from "../parts/SideHead.svelte";
  import TaskButtons from "../parts/TaskButtons.svelte";
  import { actionsFor, fitting, forAccount, runsAbout, states } from "./fits";
  import { single } from "./tasks";
  import Wait from "../parts/Wait.svelte";

  /** pane: it stands beside another page, whose address stays. */
  let { id, pane = false }: { id: string; pane?: boolean } = $props();
  need("differences", () => app.route.name === "person");
  const Differences = $derived(pageOf("differences"));

  let person = $state.raw<PersonView | null>(null);
  let error = $state("");
  let failed = $state("");
  let busy = $state(false);
  const systems = $derived(new Set(person?.accounts.map((a) => a.system)).size);

  async function load(want: string, items = 0) {
    if (!want) {
      location.hash = "#find";
      return;
    }
    if (person?.id !== want) person = null;
    error = failed = "";
    try {
      const got = await get<PersonView>(`/api/people/${encodeURIComponent(want)}${items ? `?items=${items}` : ""}`);
      if (id === want) person = got;
    } catch (e) {
      if (id !== want) return;
      person = null;
      error = (e as Error).message;
    }
  }
  $effect(() => {
    void app.routeId;
    const want = id;
    untrack(() => load(want));
  });
  let runs = $state.raw<TaskRun[]>([]);
  onMount(() => {
    if (!answers().connections) ask("connections", "/api/connections").catch(() => {});
    ask("tasks", "/api/tasks").catch(() => {});
    ask("actions", "/api/actions").catch(() => {});
    get<TaskRun[] | null>("/api/runs").then((r) => (runs = r || []), () => {});
  });

  const all = $derived(answers().tasks || []);
  const tasks = $derived(single(all));
  /** The tasks for this person; one that fits the state of an account comes first. */
  const fits = $derived.by(() => {
    if (!person) return [];
    const found = fitting(all, "person", person.accounts.map((a) => a.system), person.accounts.flatMap(states));
    const urgent = person.accounts
      .flatMap((a) => { const k = forAccount(tasks, a); return k ? [k.id, k.every] : []; })
      .find((id) => id && found.some((f) => f.id === id));
    return urgent ? [...found.filter((f) => f.id === urgent), ...found.filter((f) => f.id !== urgent)] : found;
  });
  const more = $derived(person ? actionsFor(answers().actions || [], answers().tasks || [], "person", "", person.accounts.map((a) => a.system)) : []);
  const done = $derived(person ? runsAbout(runs, (a) => a.kind === "person" && a.id === person?.id) : []);

  /** decide saves an answer about who is who. The person's id can change with it. */
  async function decide(path: string, body?: object) {
    busy = true;
    failed = "";
    const from = id;
    try {
      const got = await post<PersonView>(`/api/people/${encodeURIComponent(from)}/${path}`, body);
      finding.asked = ""; // what was found names the people as they were
      if (id === from) {
        person = got;
        if (pane) {
          if (app.side?.id === from) app.side = { kind: "person", id: got.id, title: got.name };
          return void (busy = false);
        }
        const hash = to("person", got.id);
        history.replaceState(null, "", location.pathname + hash);
        app.route = { name: "person", arg: got.id, hash };
      }
    } catch (e) {
      failed = (e as Error).message;
    }
    busy = false;
  }

  const same = (a = "", b = "") => a.trim().toLowerCase() === b.trim().toLowerCase();
  const under = $derived(person && !same(person.email, person.name) ? person.email : undefined);
  const FEW = 5;
  const some = (list: string[]) =>
    list.length > FEW
      ? tn(list.length - FEW, "{names} and {n} more", "{names} and {n} more", { names: list.slice(0, FEW).join(", ") })
      : list.join(", ");

  function facts(who: PersonView, a: Account) {
    const out: { label: string; value: string; dot?: "ok" | "warn" }[] = [];
    const add = (label: string, value?: string, dot?: "ok" | "warn") => value && out.push({ label, value, dot });
    if (!same(a.name, who.name)) add(t("Name"), a.name);
    if (!same(a.email, who.email)) add(t("Email"), a.email);
    if (!same(a.login, a.email)) add(t("Login"), a.login);
    if (typeof a.two_step === "boolean") add(t("2-step sign-in"), a.two_step ? t("On") : t("Off"), a.two_step ? "ok" : "warn");
    add(t("Last sign-in"), when(a.last_sign_in));
    if (a.admin) add(t("Administrator"), t("Yes"));
    add(t("Groups"), some(a.groups));
    add(t("Roles"), some(a.roles));
    for (const f of a.facts) if (!out.some((o) => same(o.label, f.label))) add(f.label, f.value);
    // Things name a system, not an account: they count once, on the first account there.
    if (who.accounts.find((o) => o.system === a.system) === a) {
      const here = who.things.filter((g) => g.system === a.system);
      for (const g of here) {
        const label = here.filter((o) => o.kind === g.kind).length > 1 ? `${g.label} · ${g.link}` : g.label;
        add(label, g.open ? tn(g.open, "{count}, {n} open", "{count}, {n} open", { count: g.count }) : String(g.count));
      }
    }
    const unknown = [
      typeof a.two_step !== "boolean" && t("second step"),
      !a.last_sign_in && t("last sign-in"),
      a.admin !== false && !a.admin && t("administrator"),
    ].filter(Boolean);
    if (unknown.length) add(t("Not known"), unknown.join(", "));
    return out;
  }
  const logoOf = (a: Account) => answers().connections?.find((c) => c.name === a.system)?.logo;
  const about = (m: FindItem) => [m.detail, names(m.systems || [])].filter(Boolean).join(" · ");
</script>

{#if error}
  <Gone title={t("Person")} {error} {pane} />
{:else if pane}
  <SideHead title={person?.name || t("Person")} line={under} href={to("person", id)}>
    {#snippet picture()}{#if person}<Initials name={person.name} large />{/if}{/snippet}
  </SideHead>
{:else}
  <PageHeader title={person?.name || t("Person")} line={under}>
    {#snippet picture()}{#if person}<Initials name={person.name} large />{/if}{/snippet}
  </PageHeader>
{/if}

{#if person}
  {@const who = person}
  {@const me: FindItem = { kind: "person", id: who.id, title: who.name, detail: who.email }}
  {#key who.id}
    {#if failed}<ErrorBox text={failed} />{/if}
    <TaskButtons {fits} item={me} />
    <MoreActions actions={more} item={me} />

    {#if Differences}<Differences person={who.id} accounts={who.accounts.length} />{/if}

    <Section id="accounts" title={tn(systems, "Accounts in {n} system", "Accounts in {n} systems")}>
      <div class="accounts">
        {#each who.accounts as a (`${a.system}/${a.id}`)}
          {@const fix = forAccount(tasks, a)}
          <article>
            <div class="top">
              <Mark url={logoOf(a)} label={a.system} />
              <h3>{a.system}</h3>
              <span class="state"><Dot state={a.on ? "ok" : "none"} />{a.on ? t("Active") : a.on === false ? t("Turned off") : t("On or off: not known")}</span>
            </div>
            <Facts facts={facts(who, a)} />
            {#if fix}
              <div class="fix"><Button href={to("task", fix.id)} onclick={() => setPicked(fix.id, me)}>{fix.title}</Button></div>
            {/if}
            <OpenIn url={a.url} system={a.system} />
          </article>
        {/each}
      </div>
      {#if who.joined}
        <div class="joined">
          <p>{t("You said these accounts belong to one person.")}</p>
          <Button disabled={busy} onclick={() => decide("split")}>{t("They are different people")}</Button>
        </div>
      {/if}
    </Section>

    {#if who.maybe.length}
      <Section id="maybe" title={t("Maybe the same person")}>
        <p class="note">{t("They have the same name, which is not enough to be sure. Your answer stays on this computer.")}</p>
        {#each who.maybe as m (m.id)}
          <Card title={m.title}>
            {#snippet dot()}<Initials name={m.title} />{/snippet}
            <p>{about(m)}</p>
            <p><a href={to("person", m.id)}>{t("See their page")}</a></p>
            {#snippet buttons()}
              <Button disabled={busy} onclick={() => decide("same", { other: m.id, same: true })}>{t("Same person")}</Button>
              <Button disabled={busy} onclick={() => decide("same", { other: m.id, same: false })}>{t("Someone else")}</Button>
            {/snippet}
          </Card>
        {/each}
      </Section>
    {/if}

    <Points things={who.things} links onall={() => load(who.id, 200)} />
    <Lately noticed={who.noticed} runs={done} />
    {#if keeps()}<Section id="copy" title={t("Send it to someone")}>
      <SaveCopy source={{ person: who.id }} label={t("Save a copy without names")} line={t("Need to send this to someone? Save a copy with names, email addresses and other details replaced. Only this computer can put them back.")} />
    </Section>{/if}
  {/key}
{/if}

<Wait on={!person && !error} what={t("Reading what your systems have on this person")} />

<style>
  .accounts{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(340px,100%),1fr));gap:0 32px}
  article{display:flex;flex-direction:column;gap:9px;min-width:0;padding:12px 0;border-top:1px solid var(--ln)}
  .top{display:flex;align-items:center;gap:8px}
  .fix{display:flex}
  h3{flex:1;min-width:0;font-weight:600;overflow-wrap:anywhere}
  .state{display:flex;align-items:center;gap:6px;color:var(--t2);font-size:var(--f-2)}
  .joined{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px 14px}
  .joined p{flex:1 1 280px}
  .joined p,.note{color:var(--t2)}
</style>
