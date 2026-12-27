<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { approvalsOnly } from "../lib/target.svelte";
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { decide, forWhom, minutesLeft, sentence, who } from "../lib/approvals";
  import type { ApprovalDetail } from "../lib/approvals";
  import { t, tn } from "../lib/i18n";
  import { to } from "../lib/router";
  import { app, toast } from "../lib/store.svelte";
  import type { Preview } from "../lib/types";
  import { when } from "../lib/when";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import TaskLook from "../parts/TaskLook.svelte";

  const id = app.route.arg || "";
  let d = $state.raw<ApprovalDetail>();
  let error = $state("");
  let busy = $state(false);
  let declining = $state(false);
  let reason = $state("");

  async function load() {
    try {
      d = await get<ApprovalDetail>("/api/approvals/" + encodeURIComponent(id));
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(() => {
    app.title = t("Change");
    load();
  });

  async function choose(choice: "approve" | "reject") {
    busy = true;
    try {
      await decide([id], choice, choice === "reject" ? reason : "");
      declining = false;
      await load();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = false;
    }
  }

  const stateWords: Record<string, string> = {
    pending: t("waiting for you"),
    approved: t("approved"),
    rejected: t("declined"),
    used: t("approved and done"),
  };

  function left(expires: string): string {
    const min = minutesLeft(expires);
    if (!min) return t("expired");
    if (min > 90) return tn(Math.round(min / 60), "{n} hour left", "{n} hours left");
    return tn(min, "{n} minute left", "{n} minutes left");
  }

  function indent(text: string): string {
    try {
      return JSON.stringify(JSON.parse(text), null, 2);
    } catch {
      return text;
    }
  }

  function outcome(c: ApprovalDetail): string {
    switch (c.state) {
      case "approved":
        return c.routine ? t("Approved. The routine goes ahead now.") : t("Approved. Your AI tool can now go ahead once: ask it to try again with the same change.");
      case "rejected":
        return c.reason ? t("You declined this: “{reason}”. Nothing was changed.", { reason: c.reason }) : t("Declined. Nothing was changed.");
      case "used":
        return c.routine ? t("Approved, and the routine made the change.") : t("Approved, and your AI tool made the change.");
      default:
        return "";
    }
  }

  const touches = (c: ApprovalDetail, p: Preview) =>
    [p.target, c.connection ? (p.target ? t("in {system}", { system: c.connection }) : c.connection) : ""].filter(Boolean).join(" ");
</script>

{#snippet changes(p: Preview)}
  {@const rows = p.rows || []}
  {@const hasBefore = rows.some((r) => r.has_before)}
  {#if rows.length}
    <div class="wrap">
      <table>
        <thead>
          <tr>
            <th scope="col">{t("What")}</th>
            {#if hasBefore}<th scope="col">{t("Now")}</th>{/if}
            <th scope="col">{t("After")}</th>
          </tr>
        </thead>
        <tbody>
          {#each rows as r, i (i)}
            <tr>
              <th scope="row">{r.field}</th>
              {#if hasBefore}<td>{#if r.has_before}{#if r.before}{r.before}{:else}<span class="quiet">{t("nothing")}</span>{/if}{:else}<span class="quiet">—</span>{/if}</td>{/if}
              <td>{#if r.after}{r.after}{:else}<span class="quiet">{t("nothing")}</span>{/if}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
{/snippet}

{#snippet undoLine(p: Preview)}
  {#if p.undo === "yes"}
    <p><strong>{t("Can be undone.")}</strong> {p.undo_how || ""}</p>
  {:else if p.undo === "no"}
    <p class="bad"><strong>{t("Can’t be undone.")}</strong> {p.undo_how || ""}</p>
  {:else}
    <p class="quiet">{p.undo_how || t("incentru can’t tell whether this can be undone.")}</p>
  {/if}
{/snippet}

<a class="back" href={approvalsOnly() ? "#approvals" : "#activity"}><Icon name="back" size={18} />{approvalsOnly() ? t("Waiting for you") : t("All activity")}</a>

{#if d}
  {@const c = d}
  <PageHeader title={sentence(c)} line={(forWhom(c) && forWhom(c) + " · ") + (c.connection ? t("Asked by {tool} · {system}", { tool: who(c), system: c.connection }) : t("Asked by {tool}", { tool: who(c) }))} />

  <dl class="facts">
    <div><dt>{t("Asked by")}</dt><dd>{who(c)}</dd></div>
    {#if c.connection}<div><dt>{t("System")}</dt><dd>{c.connection}</dd></div>{/if}
    <div><dt>{t("Asked")}</dt><dd>{when(c.requested)}</dd></div>
    {#if c.state === "pending"}<div><dt>{t("Time left to decide")}</dt><dd>{left(c.expires)}</dd></div>{/if}
    {#if c.state === "approved" && !c.routine}<div><dt>{t("Time left for your AI tool")}</dt><dd>{left(c.expires)}</dd></div>{/if}
    <div><dt>{t("State")}</dt><dd>{stateWords[c.state] || c.state}</dd></div>
    {#if c.decided_by}<div><dt>{t("Decided from")}</dt><dd>{c.decided_by}</dd></div>{/if}
  </dl>

  {#if c.why}
    <section class="panel">
      <h2>{t("Why your AI tool asked")}</h2>
      <p class="why">{c.why}</p>
    </section>
  {:else if c.routine}
    <p class="quiet">{t("The routine {name} asked", { name: c.routine })}</p>
  {/if}

  {#if c.written}
    <section class="panel">
      <h2>{t("What your AI tool wrote")}</h2>
      <p class="quiet">{t("This is the whole job: incentru runs these steps and nothing else.")}</p>
      <TaskLook look={c.written.look} />
      {#if !approvalsOnly()}
        <div class="buttons">
          {#if c.written.saved}<Button href={to("task", "own:" + c.written.saved)}>{t("Open your saved task")}</Button>
          {:else}<Button href={to("own-task", "written:" + c.written.id)}>{t("Save it as your task")}</Button>{/if}
        </div>
      {/if}
    </section>
  {/if}

  {#if c.steps && c.steps.length}
    <section class="panel">
      <h2>{c.task ? t("Steps of the task") : tn(c.steps.length, "{n} change", "{n} changes")}</h2>
      {#if c.task}<p class="quiet">{c.task}</p>{/if}
      <ol>
        {#each c.steps as p, i (i)}
          <li>
            <p><strong>{p.summary || ""}</strong></p>
            {@render changes(p)}
            {#if p.read_failed}<p class="quiet">{t("incentru couldn’t read the current values, so only the new ones are shown.")}</p>{/if}
            {@render undoLine(p)}
          </li>
        {/each}
      </ol>
    </section>
  {:else if c.preview}
    {@const p = c.preview}
    <section class="panel">
      <h2>{t("What changes")}</h2>
      {#if p.rows?.length}{@render changes(p)}{:else}<p class="quiet">{t("This change sets nothing that can be listed.")}</p>{/if}
      {#if p.read_failed}<p class="quiet">{t("incentru couldn’t read the current values, so only the new ones are shown.")}</p>{/if}
      {#if touches(c, p)}<p><span class="quiet">{t("Touches:")}</span> {touches(c, p)}</p>{/if}
      {@render undoLine(p)}
    </section>
  {/if}

  {#if c.read && c.read.length}
    <section class="panel warn">
      <h2>{t("Waits because this conversation read text from outside")}</h2>
      <p class="quiet">{t("People outside the conversation can write text in these systems. Check that this is a change you asked for.")}</p>
      <ul class="reads">
        {#each c.read as r, i (i)}
          <li><span>{r.connection}</span><span class="quiet">{when(r.time)}</span></li>
        {/each}
      </ul>
      {#if c.read_more}<p class="quiet">{tn(c.read_more, "And {n} earlier read.", "And {n} earlier reads.")}</p>{/if}
    </section>
  {/if}

  {#if c.state === "pending"}
    {#if declining}
      <section class="panel">
        <label for="decline-reason">{t("Tell your AI tool why (optional)")}</label>
        <textarea id="decline-reason" class="area" rows="3" maxlength="500" placeholder={t("For example: not this person, the other Priya.")} bind:value={reason}></textarea>
        <p class="quiet">{t("Your AI tool reads this. If you name someone it only knows by a stand-in, it reads the stand-in, not the name.")}</p>
        <div class="buttons">
          <Button disabled={busy} onclick={() => choose("reject")}>{t("Decline")}</Button>
          <Button kind="quiet" disabled={busy} onclick={() => (declining = false)}>{t("Cancel")}</Button>
        </div>
      </section>
    {:else}
      <div class="buttons">
        <Button kind="primary" disabled={busy} onclick={() => choose("approve")}>{t("Approve")}</Button>
        <Button disabled={busy} onclick={() => (declining = true)}>{t("Decline…")}</Button>
      </div>
    {/if}
  {:else if outcome(c)}
    <p>{outcome(c)}</p>
  {/if}

  <details class="panel">
    <summary>{t("The request in full")}</summary>
    <div class="parts">
      <h3>{t("What your AI tool sent")}</h3>
      <pre>{indent(c.input_ai || "{}")}</pre>
      {#if c.values_kept}
        <h3>{t("With the actual names and details")}</h3>
        <pre>{c.input || "{}"}</pre>
      {/if}
    </div>
  </details>
  <p class="quiet">
    {c.values_kept
      ? t("Shown with the actual names and details. Only you see them; your AI tool doesn’t.")
      : t("This computer keeps no names or details for changes, so stand-ins are shown.")}
  </p>
  {#if c.session && !approvalsOnly()}
    <p><a href={"#sessions/" + c.session + "/" + (c.n ?? 0)}>{t("See the conversation")}</a></p>
  {/if}
  <p class="quiet">{t("Opening a change notes in the activity log that you saw its details (how many, never which).")} {t("An approval holds for this exact change only.")}</p>
{:else if error}
  <PageHeader title={t("Change")} />
  <ErrorBox text={error} />
{/if}

<style>
  .back{align-self:flex-start;display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px;text-decoration:none}
  .back:hover{color:var(--text)}
  .facts{display:grid;gap:10px 32px;grid-template-columns:repeat(auto-fill,minmax(min(220px,100%),1fr));margin:0}
  .facts div{display:flex;flex-direction:column;gap:2px}
  dt{color:var(--text-2);font-size:14px}
  dd{margin:0}
  h2{font-size:17px;font-weight:600}
  h3{font-size:14px;font-weight:600;color:var(--text-2)}
  .panel{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border);border-radius:14px}
  .warn{border-color:var(--border-strong);background:var(--surface-2)}
  .why{white-space:pre-wrap;overflow-wrap:anywhere}
  ol{display:flex;flex-direction:column;gap:18px;padding-left:20px}
  li{display:flex;flex-direction:column;gap:8px}
  .reads{display:flex;flex-direction:column;gap:6px}
  .reads li{flex-direction:row;justify-content:space-between;gap:12px}
  .wrap{overflow-x:auto}
  table{border-collapse:collapse;width:100%;font-size:15px}
  th,td{padding:8px 12px;border-bottom:1px solid var(--border);text-align:left;vertical-align:top;overflow-wrap:anywhere}
  thead th{color:var(--text-2);font-weight:500;font-size:14px}
  tbody th{font-weight:500}
  .quiet{color:var(--text-2)}
  .bad{color:var(--bad, var(--text))}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
  .area{width:100%;padding:12px;border:1px solid var(--border-strong);border-radius:12px;background:var(--surface-2);color:var(--text);font:inherit;resize:vertical}
  summary{cursor:pointer;font-weight:500}
  .parts{display:flex;flex-direction:column;gap:8px;margin-top:12px}
  pre{margin:0;padding:12px;border-radius:10px;background:var(--surface-2);font-size:13px;white-space:pre-wrap;overflow-wrap:anywhere}
</style>
