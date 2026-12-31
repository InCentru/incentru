<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import { itemsOf } from "../lib/picked";
  import type { TaskInput } from "../lib/types";
  import { clock } from "../lib/when";
  import Dot from "./Dot.svelte";
  import Pick from "./Pick.svelte";
  import Switch from "./Switch.svelte";

  /**
   * One thing a task asks for, drawn for its type. A picked person or thing is kept as Find gave it.
   * An input nobody touched shows its default. A yes or no without a known default is a choice, so
   * leaving it alone never looks like a no.
   */
  let { input, value = $bindable(), id, system, note, task, place, onchange }: {
    input: TaskInput;
    value?: unknown;
    id: string;
    /** The one system a thing is picked from; without it, all of them. For a person, the input says it. */
    system?: string;
    /** Something to say about what is filled in, such as that it is already in use. */
    note?: { text: string; state: "ok" | "warn" };
    /** The task the form is of, and what is filled in for the input that holds this one's thing. */
    task?: string;
    place?: unknown;
    /** Called for what the person does, once value has it. */
    onchange?: () => void;
  } = $props();

  function set(v: unknown) {
    value = v;
    onchange?.();
  }

  const shown = $derived(value === undefined && !input.pick ? input.default : value);
  const asks = $derived(input.type === "yes_no" && typeof input.default !== "boolean");
  /** A list with choices to tick, rather than one to write. */
  const several = $derived(input.type === "list" && !!input.options?.length);
  const ticked = $derived(itemsOf(shown));
  const str = (v: unknown) => (v === undefined || v === null ? "" : Array.isArray(v) ? v.join("\n") : String(v));

  /** Ticked choices are kept in the order they are offered. */
  function tick(option: string, on: boolean) {
    set((input.options || []).map((o) => o.value).filter((v) => (v === option ? on : ticked.includes(v))));
  }
</script>

<div class="field">
  {#if input.type !== "yes_no" || asks}
    {#snippet name()}{input.label}{#if !input.required}<span class="tag">{"\u00a0· "}{t("optional")}</span>{/if}{/snippet}
    {#if several}<span class="label" id={id + "-name"}>{@render name()}</span>
    {:else}<label for={id}>{@render name()}</label>{/if}
  {/if}
  {#if input.pick}
    <Pick {id} {input} system={input.pick === "person" ? input.system : system} {task} {place} {onchange} bind:value />
  {:else if asks}
    <select class="in" {id} value={str(shown)} onchange={(e) => set(e.currentTarget.value === "" ? undefined : e.currentTarget.value === "true")}>
      <option value="">{t("Choose…")}</option>
      <option value="true">{t("Yes")}</option>
      <option value="false">{t("No")}</option>
    </select>
  {:else if input.type === "yes_no"}
    <div class="switch"><Switch label={input.label} on={shown === true} onchange={set} /><span>{input.label}</span></div>
  {:else if input.type === "choice" || input.type === "period"}
    <select class="in" {id} value={str(shown)} onchange={(e) => set(e.currentTarget.value)}>
      {#if !input.required || !shown}<option value="">{t("Choose…")}</option>{/if}
      {#each input.options || [] as o (o.value)}<option value={o.value}>{o.label || o.value}</option>{/each}
    </select>
  {:else if several}
    <div class="ticks" role="group" {id} tabindex="-1" aria-labelledby={id + "-name"}>
      {#each input.options || [] as o (o.value)}
        <label class="tick"><input type="checkbox" checked={ticked.includes(o.value)} onchange={(e) => tick(o.value, e.currentTarget.checked)} />{o.label || o.value}</label>
      {/each}
    </div>
  {:else if input.type === "long_text" || input.type === "list"}
    <textarea class="in" {id} value={str(shown)} oninput={(e) => set(e.currentTarget.value)}></textarea>
    {#if input.type === "list"}<span class="help">{t("One on each line.")}</span>{/if}
  {:else}
    <input class="in" {id} autocomplete="off" value={input.type === "datetime" ? clock(str(shown)) : str(shown)} oninput={(e) => set(e.currentTarget.value)}
      type={input.type === "number" ? "number" : input.type === "date" ? "date" : input.type === "datetime" ? "datetime-local" : input.type === "password" ? "password" : "text"} />
  {/if}
  {#if note}<span class="note" role="status"><Dot state={note.state} />{note.text}</span>
  {:else if input.help}<span class="help">{input.help}</span>{/if}
</div>

<style>
  .field{display:flex;flex-direction:column;gap:4px;align-items:flex-start;max-width:460px}
  label,.label{font-weight:500}
  .ticks{display:flex;flex-direction:column;gap:2px}
  .tick{display:flex;align-items:center;gap:8px;min-height:var(--ctl-s);font-weight:400;cursor:pointer}
  .tag{color:var(--t2);font-weight:400}
  .help{font-size:var(--f-2);color:var(--t2)}
  .note{display:flex;align-items:center;gap:7px;font-size:var(--f-2);color:var(--t2)}
  .switch{display:flex;align-items:center;gap:8px}
</style>
