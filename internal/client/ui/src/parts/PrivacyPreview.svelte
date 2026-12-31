<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { locale, t } from "../lib/i18n";
  import { NOTES, RULE_HELP, TEXT_RULES, levelRule, loose, p, runPreview, setRule, type Sample } from "../places/privacy.svelte";
  import Button from "./Button.svelte";
  import Caution from "./PrivacyCaution.svelte";
  import Model from "./PrivacyModel.svelte";
  import Seg from "./Seg.svelte";
  import PrivacyRecord from "./PrivacyRecord.svelte";
  import Slab from "./Slab.svelte";
  import Value from "./PrivacyValue.svelte";

  /** The system that is being asked for a record. */
  let asked = $state("");
  const asking = $derived(!!p.sel && asked === p.sel);
  const mine = $derived(p.sample && p.sample.system === p.sel ? p.sample : null);
  const read = $derived(!!mine?.records.length);
  const people = $derived(!!p.systems.find((s) => s.name === p.sel)?.people);
  const texts = $derived(p.preview?.texts || []);
  const seconds = (ms: number) => Math.max(0.1, ms / 1000).toLocaleString(locale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 });

  /** Who the example is about and how it was read, or why it is still the invented one. */
  const say = $derived.by((): ["dim" | "run" | "ask" | "wait", string, string] => {
    const system = p.sel;
    if (asking) return ["run", people ? t("Asking {system} for one person", { system }) : t("Asking {system} for one record", { system }), people ? t("It answers in under a second, most of the time") : ""];
    if (mine?.problem) return ["wait", mine.problem, t("So this is still an invented person.") + (mine.advice ? " " + mine.advice : "")];
    if (mine && read) {
      return ["ask", t("Read from {system} in {seconds} s", { system, seconds: seconds(mine.took_ms) }),
        mine.people ? t("One of your people. Not kept, and not sent to any AI") : t("One of its records. Not kept, and not sent to any AI")];
    }
    return ["dim", t("An invented person"), system ? t("Until one of yours is read") : t("Not your data")];
  });

  async function ask() {
    const system = (asked = p.sel);
    let got: Sample;
    try {
      got = Object.assign(await post<Sample>("/api/connections/" + encodeURIComponent(system) + "/sample", {}), { system });
    } catch (e) {
      got = { system, people: false, took_ms: 0, records: [], problem: t("{system} could not be asked", { system }), details: (e as Error).message };
    }
    if (p.sel === system) {
      p.sample = got;
      p.recordIdx = 0;
      p.ai = false;
      await runPreview();
    }
    if (asked === system) asked = "";
  }
  function next() {
    p.recordIdx = (p.recordIdx + 1) % mine!.records.length;
    void runPreview();
  }
</script>

<div class="panel">
  <div class="say" role="status">
    <span class="sign"><Slab state={say[0]} /></span>
    <span><strong>{say[1]}</strong>{" "}<br /><span class="quiet">{say[2]}</span></span>
  </div>
  {#if mine?.problem && !asking}
    <div class="under">
      <Button onclick={ask}>{t("Ask again")}</Button>
      <Button kind="quiet" href={"#connections/" + encodeURIComponent(p.sel)}>{t("See what is wrong")}</Button>
      {#if mine.details}<details class="fold"><summary>{t("Details")}</summary><p class="mono">{mine.details}</p></details>{/if}
    </div>
  {/if}

  <Seg wide label={t("Who looks at it")} value={p.ai ? "ai" : "here"} onpick={(v) => (p.ai = v === "ai")}
    options={[{ value: "here", label: t("On this computer") }, { value: "ai", label: t("Your AI") }]} />

  {#if p.previewError}
    <p class="error" role="alert">{p.previewError}</p>
  {:else if p.preview}
    <PrivacyRecord example={p.preview.example || {}} masked={p.preview.masked || {}} ai={p.ai} />
    {#if p.sel && !mine?.problem && (!read || mine!.records.length > 1)}
      <div>
        {#if read && !asking}<Button onclick={next}>{mine!.people ? t("Somebody else") : t("Another one")}</Button>
        {:else}<Button disabled={asking} onclick={ask}>{t("See it on one of your records")}</Button>{/if}
      </div>
    {/if}
    <p class="quiet">{t(NOTES[p.level] || "")}</p>
  {/if}

  {#if texts.length}
    <div class="texts">
      <h3>{t("Free text")}</h3>
      {#each texts as tf (tf.field)}
        <div class="text">
          <div class="head"><span class="mono">{tf.field}</span>
            <Seg label={t("What the AI gets of {field}", { field: tf.field })} value={tf.in_force}
              options={TEXT_RULES.map(([rule, label]) => ({ value: rule, label: t(label), disabled: tf.choices[rule] === null || !p.sel }))}
              onpick={(rule) => setRule(tf.field, p.sel, rule, levelRule("text"))} />
          </div>
          {#each TEXT_RULES as [rule, label] (rule)}
            <div class="choice">
              <span>{t(label)}{#if tf.in_force === rule} <span class="tag">{t("in force")}</span>{/if}</span>
              {#if tf.choices[rule] === null}
                <span class="quiet">{t("Turned off by this computer’s minimum or a setting for every system")}</span>
              {:else}
                <span role="note" title={t(RULE_HELP[rule])}><Value out={tf.choices[rule]} />
                  {#if rule === "summary" && !p.lm.set}<span class="quiet"> {t("No local model on this computer: Summary sends the placeholder.")}</span>{/if}</span>
              {/if}
            </div>
          {/each}
          {#if loose(tf.in_force)}<Caution />{/if}
        </div>
      {/each}
      <p class="quiet">{t("Names replaced swaps the people this record holds (requester, assignee, the person’s own name) for placeholders; anyone else the text names is sent as written.")} {t("Summary: a model on this computer reads the text and the AI gets its short summary with values as placeholders; a summary can be wrong or leave things out.")}</p>
    </div>
  {/if}

  <Model />
  <p class="quiet">{t("Placeholders stay the same for a whole chat, so the AI can say “disable [name 1]” and incentru puts the person’s actual name back before it acts, on the system the person came from.")}</p>
</div>

<style>
  .panel{display:flex;flex-direction:column;gap:12px}
  .say{display:grid;grid-template-columns:24px minmax(0,1fr);gap:10px;align-items:start;min-height:44px}
  .sign{margin-top:3px}
  .under{display:flex;flex-wrap:wrap;align-items:center;gap:6px;margin-left:34px}
  .under details{flex-basis:100%}
  .error{color:var(--ba)}
  .texts{display:flex;flex-direction:column;gap:9px;padding-top:12px;border-top:1px solid var(--ln)}
  .text{display:flex;flex-direction:column;gap:6px}
  .text .head{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:6px}
  .choice{display:flex;flex-direction:column;gap:1px}
  .tag{color:var(--acl);font-size:var(--f-2)}
</style>
