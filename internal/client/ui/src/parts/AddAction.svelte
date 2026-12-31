<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { tick } from "svelte";
  import { api, post } from "../lib/api";
  import { decide } from "../lib/approvals";
  import { copyText, saveFile } from "../lib/copies";
  import { t, tn } from "../lib/i18n";
  import { yours } from "../lib/own";
  import { blank, type Check, type Draft, type Filled, type Missing, type OwnActions, type Plain, type Problem, request, sending } from "../lib/ownactions";
  import type { CopyFile } from "../lib/types";
  import { to } from "../lib/router";
  import { toast } from "../lib/store.svelte";
  import { sure } from "../lib/sure.svelte";
  import { when } from "../lib/when";
  import ActionForm from "./ActionForm.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import TryAction from "./TryAction.svelte";
  import Wait from "./Wait.svelte";

  /**
   * What a person adds to the integration of a system: the actions they added, those an AI tool
   * proposes, what it was missing, and the way to a new one, by form or with an AI tool.
   */
  let { system, own, changed }: { system: string; own: OwnActions; /** Reads everything again. */ changed: () => void } = $props();

  type Step = "closed" | "ask" | "form" | "summary" | "save";
  let step = $state<Step>("closed");
  let need = $state("");
  let missing = $state("");
  let form = $state<Filled>();
  let problems = $state.raw<Problem[]>([]);
  let check = $state.raw<Check>();
  let added = $state.raw<{ id: string; title: string }>();

  // One try at a time: of the form's action ("form"), or of a draft by the change it waits in.
  let trying = $state("");
  let tries = $state(0);
  let tried = $state("");
  let values = $state<Record<string, unknown>>({});

  let busy = $state("");
  let failed = $state<Record<string, string>>({});
  let box = $state<HTMLElement>();

  const names = (list: string[] = []) => list.join(", ");

  async function doing(key: string, work: () => Promise<unknown>) {
    busy = key;
    failed = {};
    try {
      await work();
    } catch (e) {
      failed = { [key]: (e as Error).message };
    }
    busy = "";
  }

  /** go draws a step and takes the keyboard to its title, or to the first field with a problem. */
  async function go(next: Step) {
    step = next;
    failed = {};
    await tick();
    (box?.querySelector<HTMLElement>("[aria-invalid]") || box?.querySelector<HTMLElement>("h3"))?.focus();
  }

  function begin(from?: Missing) {
    added = undefined;
    if (from && from.id !== missing) {
      form = undefined;
      need = from.need;
      missing = from.id;
    }
    stop();
    void go("ask");
  }
  function fillIn() {
    form ??= blank();
    form.description ||= need.trim();
    void go("form");
  }
  const copyRequest = async () => toast((await copyText(request(system, need))) ? t("Copied") : t("Couldn't copy"), false);

  const see = () => doing("form", async () => {
    const answer = await post<Check>("/api/own-actions/check", { system, form: sending(form!, own.undo_with) });
    problems = answer.problems || [];
    checked = "";
    check = answer;
    stop();
    await go(problems.length || !answer.plain ? "form" : "summary");
  });
  // Once something had to be put right, the problems follow what is written.
  let checked = "";
  $effect(() => {
    if (step !== "form" || !form || !problems.length) return;
    const now = JSON.stringify({ system, form: sending(form, own.undo_with) });
    if (!checked) checked = now;
    if (now === checked) return;
    const wait = setTimeout(async () => {
      checked = now;
      const answer = await post<Check>("/api/own-actions/check", JSON.parse(now)).catch(() => undefined);
      if (answer && step === "form" && checked === now) problems = answer.problems || [];
    }, 400);
    return () => clearTimeout(wait);
  });
  const keepIt = () => doing("form", async () => {
    const { id } = await post<{ id: string }>("/api/own-actions", { system, form: sending(form!, own.undo_with), missing: missing || undefined });
    added = { id, title: check!.plain!.title };
    form = undefined;
    need = missing = "";
    stop();
    step = "closed";
    changed();
  });

  // Saving the added actions as an integration of their own.
  let title = $state("");
  let left = $state<string[]>([]);
  function beginSave() {
    title ||= system;
    left = [];
    saved = "";
    void go("save");
  }
  let saved = $state("");
  const picked = $derived(own.actions.filter((a) => !left.includes(a.key)).map((a) => a.key));
  const save = () => doing("save", async () => {
    const f = await post<CopyFile>("/api/own-actions/save", { system, name: title, actions: picked });
    saveFile(f);
    saved = f.name;
  });

  function start(what: string) {
    trying = what;
    tries++;
    values = {};
    tried = "";
  }
  function stop() {
    trying = tried = "";
  }

  const answer = (d: Draft, choice: "approve" | "reject") => doing(d.approval, async () => {
    await decide([d.approval], choice);
    if (trying === d.approval) stop();
    changed();
  });
  const forget = (m: Missing) => doing(m.id, async () => {
    await api("DELETE", `/api/own-actions/missing/${encodeURIComponent(m.id)}`);
    changed();
  });

  async function remove(key: string, title: string, used: string[] = [], same = "") {
    const say = [
      same ? t("Use “{same}” and remove yours, “{title}”?", { same, title }) : t("Remove “{title}”?", { title }),
      used.length ? t("These use it and stop working: {names}.", { names: names(used) }) : "",
      own.also?.length ? t("It goes from {names} too.", { names: names(own.also) }) : "",
    ];
    if (!(await sure(say.filter(Boolean).join(" "), same ? t("Use that one") : t("Remove")))) return;
    await doing(key, async () => {
      await api("DELETE", `/api/own-actions/${encodeURIComponent(own.integration)}/${encodeURIComponent(key)}`);
      toast(t("{name} is removed.", { name: title }));
      changed();
    });
  }
</script>

{#snippet about(p: Plain)}
  <dl>
    <div><dt>{t("What it does")}</dt><dd>{p.description}</dd></div>
    <div><dt>{t("Calls")}</dt><dd>{#each p.calls as c (c)}<code>{c}</code>{/each}</dd></div>
    <div><dt>{t("Asks for")}</dt><dd>{names(p.asks) || t("Nothing")}</dd></div>
    <div><dt>{t("Gives")}</dt><dd>{names(p.gives) || t("Nothing")}</dd></div>
    {#if p.changes}<div><dt>{t("Undo")}</dt><dd>{p.undo || t("Nothing takes it back")}</dd></div>{/if}
  </dl>
  {#if own.also?.length}<p class="note">{t("It is added to {names} too.", { names: names(own.also) })}</p>{/if}
{/snippet}

{#snippet attempt(id: string, what: object)}
  {#if trying === id}
    <div class="attempt">{#key tries}<TryAction {what} {system} bind:values ontried={() => (tried = id)} onagain={() => tries++} />{/key}</div>
  {/if}
{/snippet}

<div class="own" bind:this={box}>
  {#each own.drafts || [] as d (d.approval)}
    <article class="card panel">
      <h3>{d.plain.title}</h3>
      <p class="note">{d.tool ? t("{tool} wrote this action. It is not kept until you say so.", { tool: d.tool }) : t("Your AI tool wrote this action. It is not kept until you say so.")}</p>
      {@render about(d.plain)}
      {@render attempt(d.approval, { system, approval: d.approval })}
      {#if failed[d.approval]}<ErrorBox text={failed[d.approval]} />{/if}
      <div class="buttons">
        {#if trying !== d.approval}<Button kind="primary" disabled={!!busy} onclick={() => start(d.approval)}>{t("Try it")}</Button>{/if}
        <Button kind={tried === d.approval ? "primary" : "secondary"} disabled={!!busy} onclick={() => answer(d, "approve")}>{t("Keep it")}</Button>
        <Button kind="quiet" disabled={!!busy} onclick={() => answer(d, "reject")}>{t("No thanks")}</Button>
      </div>
    </article>
  {/each}

  {#if own.actions.length || own.broken?.length}
    <div>
      <h3>{t("Added by you")}</h3>
      <p class="note">{yours()}</p>
      <ul class="lines">
        {#each own.actions as a (a.key)}
          <li>
            <span class="what"><span>{a.plain.title}</span>
              <span class="note">{[a.plain.changes ? t("Changes something: waits for your OK") : t("Only looks"), a.used_by?.length ? t("Used by {names}", { names: names(a.used_by) }) : ""].filter(Boolean).join(" · ")}</span>
              {#if a.same}<span class="note">{t("The integration can do this itself now: “{same}”.", { same: a.same })}</span>{/if}</span>
            {#if a.same}<Button size="small" disabled={!!busy} label={t("Use “{same}” instead of yours", { same: a.same })} onclick={() => remove(a.key, a.plain.title, a.used_by, a.same)}>{t("Use that one")}</Button>{/if}
            <Button kind="quiet" size="small" disabled={!!busy} label={t("Remove {name}", { name: a.plain.title })} onclick={() => remove(a.key, a.plain.title, a.used_by)}>{t("Remove")}</Button>
            {#if failed[a.key]}<ErrorBox text={failed[a.key]} />{/if}
          </li>
        {/each}
        {#each own.broken || [] as b (b.key)}
          <li>
            <span class="what"><span>{b.key}</span><span class="note">{t("Left out: {why}", { why: b.why })}</span></span>
            <Button kind="quiet" size="small" disabled={!!busy} label={t("Remove {name}", { name: b.key })} onclick={() => remove(b.key, b.key)}>{t("Remove")}</Button>
            {#if failed[b.key]}<ErrorBox text={failed[b.key]} />{/if}
          </li>
        {/each}
      </ul>
    </div>
  {/if}

  {#if own.missing?.length && step === "closed"}
    <div>
      <h3>{t("What your AI tool was missing here")}</h3>
      <ul class="lines">
        {#each own.missing as m (m.id)}
          <li>
            <span class="what"><span>{m.need}</span>
              <span class="note">{[m.why, tn(m.times, "Asked for {n} time", "Asked for {n} times"), when(m.last), m.tool].filter(Boolean).join(" · ")}</span></span>
            <Button size="small" disabled={!!busy} label={t("Add an action for: {need}", { need: m.need })} onclick={() => begin(m)}>{t("Add it")}</Button>
            <Button kind="quiet" size="small" disabled={!!busy} label={t("Remove {name}", { name: m.need })} onclick={() => forget(m)}>{t("Remove")}</Button>
            {#if failed[m.id]}<ErrorBox text={failed[m.id]} />{/if}
          </li>
        {/each}
      </ul>
    </div>
  {/if}

  {#if step === "closed"}
    {#if added}<p role="status">{t("{name} is added.", { name: added.title })} <a href={to("task", added.id)}>{t("Use it")}</a></p>{/if}
    <div class="buttons"><Button onclick={() => begin()}>{t("Something missing? Add it")}</Button>
      {#if own.can_save && own.actions.length}<Button kind="quiet" onclick={beginSave}>{t("Save as an integration")}</Button>{/if}</div>
  {:else}
    <div class="card panel">
      {#if step === "ask"}
        <h3 tabindex="-1" id="own-need-title">{t("What should it do?")}</h3>
        <textarea class="in need" rows="2" maxlength="300" aria-labelledby="own-need-title" bind:value={need}></textarea>
        <p class="note">{t("Your AI tool can write the action from this sentence, and it then waits here for you. Or fill in the request yourself, from the system's API documentation.")}</p>
        <div class="buttons">
          <Button kind="primary" onclick={copyRequest}>{t("Copy the request for your AI tool")}</Button>
          <Button onclick={fillIn}>{t("Fill in a form")}</Button>
          <Button kind="quiet" onclick={() => (step = "closed")}>{t("Not now")}</Button>
        </div>
      {:else if step === "form" && form}
        <h3 tabindex="-1">{t("A new action for {system}", { system })}</h3>
        <ActionForm bind:form {problems} base={own.base || system} choices={own.undo_with} />
        {#if failed.form}<ErrorBox text={failed.form} />{/if}
        <div class="buttons">
          <Button kind="primary" disabled={!!busy} onclick={see}>{busy ? t("Working…") : t("See what it does")}</Button>
          <Button onclick={() => go("ask")}>{t("Back")}</Button>
          <Button kind="quiet" onclick={() => (step = "closed")}>{t("Not now")}</Button>
        </div>
        <Wait on={!!busy} what={t("Reading what this action does")} />
      {:else if step === "save"}
        <h3 tabindex="-1">{t("Save as an integration")}</h3>
        <p class="note">{t("You get a .zip with an integration for this system, to use on another computer or to share. It asks for the address and the sign-in, so nothing of {system} is in it.", { system })}
          {#if own.key_header}{t("Only the name of its API key header is.")}{/if}</p>
        <label class="name"><span>{t("Name of the integration")}</span><input class="in" maxlength="60" bind:value={title} /></label>
        <fieldset>
          <legend>{t("Actions to save")}</legend>
          {#each own.actions as a (a.key)}
            <label class="tick"><input type="checkbox" checked={!left.includes(a.key)} onchange={(e) => (left = e.currentTarget.checked ? left.filter((k) => k !== a.key) : [...left, a.key])} />{a.plain.title}</label>
          {/each}
        </fieldset>
        {#if failed.save}<ErrorBox text={failed.save} />{/if}
        {#if saved}<p role="status">{t("{name} is in your downloads. Unpack it, then install the folder with:", { name: saved })} <code>{`incentru integrations install --dev ${saved.replace(/\.zip$/, "")}`}</code></p>{/if}
        <div class="buttons">
          <Button kind="primary" disabled={!!busy || !picked.length || !title.trim()} onclick={save}>{busy ? t("Working…") : t("Save the .zip")}</Button>
          <Button kind="quiet" onclick={() => (step = "closed")}>{saved ? t("Close") : t("Not now")}</Button>
        </div>
        <Wait on={!!busy} what={t("Making the file")} />
      {:else if check?.plain && form}
        <h3 tabindex="-1">{check.plain.title}</h3>
        {@render about(check.plain)}
        {@render attempt("form", { system, form: sending(form, own.undo_with) })}
        {#if failed.form}<ErrorBox text={failed.form} />{/if}
        <div class="buttons">
          {#if trying !== "form"}<Button kind="primary" disabled={!!busy} onclick={() => start("form")}>{t("Try it")}</Button>{/if}
          <Button kind={tried === "form" ? "primary" : "secondary"} disabled={!!busy} onclick={keepIt}>{t("Keep it")}</Button>
          <Button disabled={!!busy} onclick={() => { stop(); void go("form"); }}>{t("Change it")}</Button>
          <Button kind="quiet" disabled={!!busy} onclick={() => { stop(); step = "closed"; }}>{t("Not now")}</Button>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .own{display:flex;flex-direction:column;gap:16px}
  .card{display:flex;flex-direction:column;gap:12px;padding:14px;border:1px solid var(--ln2);border-radius:var(--r)}
  h3{font-weight:500}
  h3:focus{outline:none}
  .need{max-width:560px}
  dl{margin:0;display:flex;flex-direction:column;gap:7px}
  dl div{display:grid;grid-template-columns:minmax(0,130px) minmax(0,1fr);gap:10px}
  dt{color:var(--t3)}
  dd{margin:0;display:flex;flex-direction:column;min-width:0;overflow-wrap:anywhere}
  code{font-family:var(--mono)}
  .name{display:flex;flex-direction:column;gap:5px;max-width:360px}
  fieldset{margin:0;padding:0;border:0;display:flex;flex-direction:column}
  legend{padding:0;margin-bottom:4px}
  .tick{display:flex;align-items:center;gap:9px;min-height:32px;overflow-wrap:anywhere}
  .attempt{padding:12px 0;border-block:1px solid var(--ln)}
  .what{flex:1 1 220px;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  .note{font-size:var(--f-2);color:var(--t2)}
  .own div > .note + ul,.own div > h3 + ul{margin-top:8px}
  a{color:var(--acl);font-weight:500}
</style>
