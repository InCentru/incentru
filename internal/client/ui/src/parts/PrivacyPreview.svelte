<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { t } from "../lib/i18n";
  import {
    NOTES, RULE_HELP, TEXT_RULES, levelRule, loose, p, schedulePreview, setRule, shownRecord, type Sample,
  } from "../places/privacy.svelte";
  import Button from "./Button.svelte";
  import Caution from "./PrivacyCaution.svelte";
  import Model from "./PrivacyModel.svelte";
  import Seg from "./PrivacySeg.svelte";
  import Value from "./PrivacyValue.svelte";

  let reading = $state(false);
  const text = (v: unknown) => (typeof v === "string" ? v : JSON.stringify(v));
  const mine = $derived(p.sample && p.sample.system === p.sel ? p.sample : null);
  const texts = $derived(p.preview?.texts || []);

  const recordLabel = (r: Record<string, unknown>, i: number) => {
    for (const k of ["name", "displayName", "cn", "title", "subject", "email", "mail", "uid", "id", "dn"]) {
      if (typeof r[k] === "string" || typeof r[k] === "number") return String(r[k]);
    }
    return t("Record {n}", { n: i + 1 });
  };

  async function read(action: string) {
    reading = true;
    try {
      const res = await post<Sample>("/api/connections/" + encodeURIComponent(p.sel) + "/sample", { action });
      p.sample = Object.assign(res, { system: p.sel });
      // Start on the fullest record: it shows the most of what the AI would get.
      p.recordIdx = 0;
      p.sample.records.forEach((r, i) => {
        if (Object.keys(r).length > Object.keys(p.sample!.records[p.recordIdx]).length) p.recordIdx = i;
      });
    } catch (e) {
      p.sample = { system: p.sel, sources: [], records: [], problem: (e as Error).message };
    } finally {
      reading = false;
    }
    schedulePreview();
  }
  const useInvented = () => {
    p.sample = null;
    schedulePreview();
  };

  const sub = $derived(
    shownRecord()
      ? t("A record read from {system} just now. It stays in this page and is not stored.", { system: p.sel })
      : p.sel ? t("An invented example, not your data, as if it came from {system}", { system: p.sel }) : t("An invented example, not your data"),
  );
</script>

<section class="panel" aria-labelledby="preview">
  <div class="top"><h2 id="preview">{t("What your AI gets")}</h2><span class="quiet">{sub}</span></div>

  {#if p.sel}
    <div class="tools">
      <Button disabled={reading} onclick={() => read(mine ? mine.action || "" : "")}>{mine && mine.records.length ? t("Read again") : t("See it on one of your records")}</Button>
      {#if mine && mine.sources.length > 1}
        <select class="in" aria-label={t("Read records with")} value={mine.action || ""} onchange={(e) => read(e.currentTarget.value)}>
          {#each mine.sources as x}<option value={x.action}>{x.title}</option>{/each}
        </select>
      {/if}
      {#if mine && mine.records.length}
        <select class="in" aria-label={t("Record")} value={String(p.recordIdx)} onchange={(e) => { p.recordIdx = Number(e.currentTarget.value); schedulePreview(); }}>
          {#each mine.records as r, i}<option value={String(i)}>{recordLabel(r, i)}</option>{/each}
        </select>
        <Button kind="quiet" onclick={useInvented}>{t("Use the invented example")}</Button>
      {/if}
      {#if mine?.problem}<span class="quiet" role="note">{mine.problem}</span>{/if}
    </div>
  {/if}

  {#if p.previewError}
    <p class="error" role="alert">{p.previewError}</p>
  {:else if p.preview}
    <div class="rows" role="table" aria-label={t("Field, value on this computer, value the AI gets")}>
      <div class="row head" role="row">
        <span role="columnheader">{t("Field")}</span><span role="columnheader">{t("Stays on this computer")}</span><span></span><span role="columnheader">{t("Your AI gets")}</span>
      </div>
      {#each Object.entries(p.preview.example || {}) as [field, src] (field)}
        <div class="row" role="row">
          <span class="mono" role="cell">{field}</span>
          <span class="mono quiet" role="cell">{text(src)}</span>
          <span class="quiet" aria-hidden="true">→</span>
          <span role="cell"><Value out={(p.preview.masked || {})[field]} /></span>
        </div>
      {/each}
    </div>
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
</section>

<style>
  .panel{display:flex;flex-direction:column;gap:16px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  h2{font-size:20px;font-weight:600}
  h3{font-size:17px;font-weight:600}
  .top{display:flex;flex-wrap:wrap;align-items:baseline;gap:6px 16px}
  .quiet{color:var(--text-2);font-size:15px}
  .tools{display:flex;flex-wrap:wrap;align-items:center;gap:12px}
  .rows{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:12px}
  .row{display:grid;grid-template-columns:minmax(100px,1fr) minmax(140px,1.5fr) 24px minmax(160px,2fr);gap:12px;align-items:start;padding:12px 16px;overflow-wrap:anywhere}
  .row + .row{border-top:1px solid var(--border)}
  .head{color:var(--text-2);font-size:14px}
  .mono{font-family:var(--mono)}
  .error{padding:14px 18px;border:1px solid var(--bad);border-radius:12px;color:var(--bad)}
  .texts{display:flex;flex-direction:column;gap:12px;padding-top:16px;border-top:1px solid var(--border)}
  .text{display:flex;flex-direction:column;gap:8px}
  .text .head{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px;color:var(--text)}
  .choice{display:grid;grid-template-columns:minmax(120px,1fr) 3fr;gap:12px}
  .tag{padding:2px 8px;border:1px solid var(--border-strong);border-radius:8px;font-size:13px;color:var(--text-2)}
  @media (max-width:700px){.row,.choice{grid-template-columns:1fr}}
</style>
