<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { asked, type Filled, left, newAsk, newGive, type Problem, type UndoChoice } from "../lib/ownactions";
  import Button from "./Button.svelte";
  import Seg from "./Seg.svelte";

  /**
   * An action as a form: one request, what it asks for and what it gives. Each {name} in the address
   * or in what is sent is something the action asks for, and gets a row of its own.
   */
  let { form = $bindable(), problems, base, choices }: {
    form: Filled;
    problems: Problem[];
    /** The system's address, which the action's address comes after. */
    base: string;
    /** The actions that can take the change back. */
    choices: UndoChoice[];
  } = $props();

  const ADDRESS = { look: "/tickets?state={state}", change: "/tickets/{ticket}" };
  const VALUE = "{ticket}";
  const PLACE = "customer.name";
  const METHODS = ["POST", "PUT", "PATCH", "DELETE"];

  const names = $derived(asked(form));
  const open = $derived(form.changes ? left(form, choices) : []);
  // The rows sent leave the empty ones out, so a problem's number counts only the others.
  const given = $derived(form.gives.map((_, i) => form.gives.slice(0, i).filter((x) => x.name || x.at).length));
  const types = $derived([["text", t("Text")], ["number", t("Number")], ["yes_no", t("Yes or no")]]);

  $effect.pre(() => {
    for (const n of names) form.asks[n] ??= newAsk();
  });

  const at = (...fields: string[]) => problems.filter((p) => fields.includes(p.field));
  const bad = (...fields: string[]) => (at(...fields).length ? "true" : undefined);
</script>

{#snippet wrong(fields: string[])}
  {#each at(...fields) as p, i (i)}<span class="bad" role="alert">{p.text}</span>{/each}
{/snippet}
{#snippet kinds()}
  {#each types as [value, label] (value)}<option {value}>{label}</option>{/each}
{/snippet}

<div class="form">
  <div class="field">
    <label for="own-title">{t("Name")}</label>
    <input id="own-title" class="in" maxlength="60" autocomplete="off" bind:value={form.title} aria-invalid={bad("title")} />
    {@render wrong(["title"])}
  </div>
  <div class="field">
    <label for="own-description">{t("What it does, in a sentence")}</label>
    <textarea id="own-description" class="in" rows="2" maxlength="300" bind:value={form.description} aria-invalid={bad("description")}></textarea>
    {@render wrong(["description"])}
  </div>
  <div class="field">
    <span class="name">{t("Does it change something?")}</span>
    <Seg label={t("Does it change something?")} value={form.changes ? "change" : "look"} onpick={(v) => (form.changes = v === "change")}
      options={[{ value: "look", label: t("Only looks") }, { value: "change", label: t("Changes something") }]} />
  </div>
  <div class="field">
    <label for="own-address">{t("Address")}</label>
    <div class="pair">
      {#if form.changes}
        <select class="in short" aria-label={t("Method")} bind:value={form.method} aria-invalid={bad("method")}>
          {#each METHODS as m (m)}<option value={m}>{m}</option>{/each}
        </select>
      {/if}
      <input id="own-address" class="in typed" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={form.address} aria-invalid={bad("address")} />
    </div>
    {@render wrong(["method", "address"])}
    <span class="note">{t("What comes after {base}. Put what differs each time in braces, such as {example}.", { base, example: form.changes ? ADDRESS.change : ADDRESS.look })}</span>
  </div>

  {#if form.changes}
    <fieldset>
      <legend>{t("What it sends")}</legend>
      {@render wrong(["sends", "sends_as"])}
      {#each form.sends as s, i (s)}
        <div class="line">
          <div class="cell"><label for={`own-send-${i}`}>{t("The system's field")}</label>
            <input id={`own-send-${i}`} class="in typed" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={s.field} aria-invalid={bad(`sends.${i}.field`)} /></div>
          <div class="cell"><label for={`own-value-${i}`}>{t("Value")}</label>
            {#if s.type === "yes_no" && !s.value.includes("{")}
              <select id={`own-value-${i}`} class="in" bind:value={s.value} aria-invalid={bad(`sends.${i}.value`)}>
                <option value="true">{t("Yes")}</option><option value="false">{t("No")}</option>
              </select>
            {:else}
              <input id={`own-value-${i}`} class="in" autocomplete="off" bind:value={s.value} aria-invalid={bad(`sends.${i}.value`)} />
            {/if}</div>
          <div class="cell small"><label for={`own-type-${i}`}>{t("Kind")}</label>
            <select id={`own-type-${i}`} class="in" value={s.type} onchange={(e) => { s.type = e.currentTarget.value; if (s.type === "yes_no" && !s.value.includes("{")) s.value = "true"; }}>{@render kinds()}</select></div>
          <Button kind="quiet" onclick={() => form.sends.splice(i, 1)}>{t("Remove")}</Button>
          {@render wrong([`sends.${i}.field`, `sends.${i}.value`, `sends.${i}.type`])}
        </div>
      {/each}
      {#if form.sends.length}<span class="note">{t("A value is the same each time, or a name in braces, such as {example}.", { example: VALUE })}</span>{/if}
      <div class="buttons">
        <Button onclick={() => form.sends.push({ field: "", type: "text", value: "" })}>{t("Add a field")}</Button>
        {#if form.sends.length}
          <select class="in auto" aria-label={t("How it is sent")} bind:value={form.sends_as}>
            <option value="json">{t("Sent as JSON")}</option><option value="form">{t("Sent as a web form")}</option>
          </select>
        {/if}
      </div>
    </fieldset>
  {/if}

  {#if names.length}
    <fieldset>
      <legend>{t("What it asks for")}</legend>
      {#each names as n, i (n)}
        {@const a = form.asks[n]}
        {#if a}
          <div class="line">
            <div class="cell"><label for={`own-ask-${i}`}><code>{n}</code> {t("is")}</label>
              <input id={`own-ask-${i}`} class="in" maxlength="300" placeholder={t("What to fill in here")} bind:value={a.help} aria-invalid={bad(`asks.${i}.help`, `asks.${i}.name`)} /></div>
            <div class="cell small"><label for={`own-ask-type-${i}`}>{t("Kind")}</label>
              <select id={`own-ask-type-${i}`} class="in" bind:value={a.type}>{@render kinds()}<option value="choice">{t("One of a few")}</option></select></div>
            <label class="tick"><input type="checkbox" bind:checked={a.optional} />{t("Can be left empty")}</label>
            {#if a.type === "choice"}
              <div class="cell wide"><label for={`own-options-${i}`}>{t("The choices, one on each line")}</label>
                <textarea id={`own-options-${i}`} class="in" rows="3" bind:value={a.options} aria-invalid={bad(`asks.${i}.options`)}></textarea></div>
            {/if}
            {@render wrong([`asks.${i}.name`, `asks.${i}.help`, `asks.${i}.options`, `asks.${i}.type`])}
          </div>
        {/if}
      {/each}
    </fieldset>
  {/if}

  <fieldset>
    <legend>{t("What it gives")}</legend>
    {@render wrong(["gives"])}
    {#if form.changes}<span class="note">{t("Leave this empty when the answer says nothing you need.")}</span>
    {:else}
      <label class="tick"><input type="checkbox" bind:checked={form.list} />{t("The system answers with a list")}</label>
      {#if form.list}
        <div class="field">
          <label for="own-list-at">{t("Where the list is in the answer")}</label>
          <input id="own-list-at" class="in typed" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={form.list_at} aria-invalid={bad("list_at")} />
          {@render wrong(["list_at"])}
          <span class="note">{t("Empty when the answer is the list itself. Only the first page of a long list is read.")}</span>
        </div>
      {/if}
    {/if}
    {#each form.gives as g, i (g)}
      <div class="line">
        <div class="cell"><label for={`own-give-${i}`}>{t("Name")}</label>
          <input id={`own-give-${i}`} class="in typed" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={g.name} aria-invalid={bad(`gives.${given[i]}.name`)} /></div>
        <div class="cell"><label for={`own-at-${i}`}>{t("Where it is in the answer")}</label>
          <input id={`own-at-${i}`} class="in typed" autocomplete="off" autocapitalize="off" spellcheck="false" placeholder={g.name || PLACE} bind:value={g.at} aria-invalid={bad(`gives.${given[i]}.at`)} /></div>
        <div class="cell small"><label for={`own-give-type-${i}`}>{t("Kind")}</label>
          <select id={`own-give-type-${i}`} class="in" bind:value={g.type}>{@render kinds()}</select></div>
        <div class="cell holds"><label for={`own-holds-${i}`}>{t("Holds")}</label>
          <select id={`own-holds-${i}`} class="in" bind:value={g.holds} aria-invalid={bad(`gives.${given[i]}.holds`)}>
            <option value="text">{t("Text or a number")}</option><option value="identifier">{t("An id")}</option><option value="personal">{t("Something about a person")}</option>
          </select></div>
        <Button kind="quiet" onclick={() => form.gives.splice(i, 1)}>{t("Remove")}</Button>
        {#if g.name || g.at}{@render wrong([`gives.${given[i]}.name`, `gives.${given[i]}.at`, `gives.${given[i]}.type`, `gives.${given[i]}.holds`])}{/if}
      </div>
    {/each}
    <div class="buttons"><Button onclick={() => form.gives.push(newGive())}>{t("Add a field")}</Button></div>
  </fieldset>

  {#if form.changes}
    <div class="field">
      <label for="own-undo">{t("What takes it back")}</label>
      <select id="own-undo" class="in" bind:value={form.undo} aria-invalid={bad("undo")}>
        <option value="">{t("Nothing does")}</option>
        {#each choices as c (c.key)}<option value={c.key}>{c.title}</option>{/each}
      </select>
      {@render wrong(["undo"])}
      {#each open as n (n)}
        <label for={`own-undo-${n}`}>{t("{name} there gets", { name: n })}</label>
        <select id={`own-undo-${n}`} class="in" value={form.undo_with[n] || ""} onchange={(e) => (form.undo_with[n] = e.currentTarget.value)}>
          <option value="">{t("Choose a value…")}</option>
          {#each names as x (x)}<option value={x}>{x}</option>{/each}
        </select>
      {/each}
      {#each problems.filter((p) => p.field.startsWith("undo_with")) as p, i (i)}<span class="bad" role="alert">{p.text}</span>{/each}
      <span class="note">{t("Add the action that takes it back first, if it is missing too.")}</span>
    </div>
  {/if}
  {@render wrong([""])}
</div>

<style>
  .form{display:flex;flex-direction:column;gap:16px}
  .field{display:flex;flex-direction:column;gap:4px;max-width:560px}
  .field > :global(.seg){align-self:flex-start}
  label,.name,legend{font-weight:500}
  fieldset{display:flex;flex-direction:column;gap:10px;min-width:0;margin:0;padding:0;border:0}
  legend{margin-bottom:6px;padding:0}
  .pair{display:flex;gap:6px}
  .short{flex:none;width:104px}
  .auto{width:auto}
  .typed,code{font-family:var(--mono)}
  .line{display:flex;flex-wrap:wrap;align-items:flex-end;gap:8px;padding-bottom:10px;border-bottom:1px solid var(--ln)}
  .cell{flex:1 1 170px;min-width:0;display:flex;flex-direction:column;gap:4px}
  .cell label{color:var(--t2);font-size:var(--f-2);font-weight:400}
  .cell.small{flex:0 1 150px}
  .cell.wide,.line .bad{flex-basis:100%}
  .cell.holds{flex:0 1 210px}
  .tick{display:flex;align-items:center;gap:8px;min-height:var(--ctl);font-weight:400;cursor:pointer}
  .note{font-size:var(--f-2);color:var(--t2);overflow-wrap:anywhere}
  .bad{color:var(--ba);font-size:var(--f-2)}
</style>
