<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import {
    FLOOR_PRESET, RULED, changed, className, levelRule, moveToEach, p, presetOf, presetTitle, presets, ruleLabel,
    type Preset,
  } from "../places/privacy.svelte";
  import Button from "./Button.svelte";

  const now = $derived(presetOf(""));
  const every = $derived({
    exc: p.exceptions.filter((e) => !e.connection),
    cls: p.classes.filter((c) => !c.connection),
  });
  const n = $derived(every.exc.length + every.cls.length + p.plain.length);
  let moving = $state(false);

  function choose(x: Preset) {
    p.level = x.key === "hide-everything" ? "layout" : x.key === "show-everything" ? "real" : "masked";
    p.classRules = p.classRules.filter((r) => r.connection);
    for (const c of RULED) if (x.rules[c] !== levelRule(c)) p.classRules.push({ class: c, rule: x.rules[c], connection: "" });
    changed();
  }

  async function move() {
    moving = true;
    try {
      await moveToEach();
      toast(t("Each system now has these settings as its own."));
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      moving = false;
    }
  }
</script>

<section class="panel" aria-labelledby="every-system">
  <h2 id="every-system">{t("For every system")}</h2>
  <div class="levels">
    {#each presets() as x (x.key)}
      <button type="button" class="level" aria-pressed={now[1] && now[0] === x.key} disabled={!x.allowed} onclick={() => choose(x)}>
        <span class="title">{x.title}{#if x.key === "hide-everything"}<span class="tag">{t("where you start")}</span>{/if}</span>
        <span class="help">{x.help}</span>
      </button>
    {/each}
  </div>
  {#if !now[1]}
    <p class="quiet">{t("Your settings for every system are your own mix, closest to “{preset}”. Choose one above to start from it again.", { preset: presetTitle(now[0]) })}</p>
  {/if}
  {#if p.m?.floor}
    <p class="quiet">{t("This computer allows nothing looser than “{preset}”: looser choices are turned off.", { preset: presetTitle(FLOOR_PRESET[p.m.floor]) })}</p>
  {/if}
  {#if p.m?.enrolled}
    <p class="quiet">{t("InCentru Cloud's settings take the place of these while incentru is running.")}</p>
  {/if}
  {#if n}
    <div class="every">
      <p>{tn(n, "{n} setting applies to every system. They keep applying, on top of each system’s own choices.", "{n} settings apply to every system. They keep applying, on top of each system’s own choices.")}</p>
      <ul>
        {#each every.exc as e}<li>{t("{field}: the AI gets “{rule}”", { field: e.field, rule: ruleLabel(e.rule) })}</li>{/each}
        {#each every.cls as c}<li>{t("{field}: marked as “{kind}”", { field: c.field, kind: className(c.class) })}</li>{/each}
        {#each p.plain as f}<li>{t("{field}: identifies nobody", { field: f })}</li>{/each}
      </ul>
      <div class="move">
        <Button disabled={moving || p.dirty || !p.systems.length} onclick={move}>{t("Move them into each system")}</Button>
        {#if p.dirty}<span class="quiet">{t("Save or undo your changes first")}</span>{/if}
      </div>
      <p class="quiet">{t("Each system gets the same choice; a field never goes out more openly. A system added afterwards starts from the settings for every system.")}</p>
    </div>
  {/if}
</section>

<style>
  .panel{display:flex;flex-direction:column;gap:16px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  h2{font-size:20px;font-weight:600}
  .levels{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:12px}
  .level{display:flex;flex-direction:column;align-items:flex-start;gap:6px;min-height:64px;padding:14px 18px;border:1px solid var(--border-strong);border-radius:12px;background:transparent;text-align:left;cursor:pointer}
  .level:hover:not(:disabled){background:var(--surface-2)}
  .level[aria-pressed="true"]{border-color:var(--primary);box-shadow:0 0 0 2px var(--primary)}
  .level:disabled{opacity:.5;cursor:default}
  .title{display:flex;flex-wrap:wrap;align-items:center;gap:8px;font-weight:600}
  .tag{padding:2px 8px;border:1px solid var(--border-strong);border-radius:8px;font-size:13px;font-weight:500;color:var(--text-2)}
  .help{color:var(--text-2);font-size:15px}
  .quiet{color:var(--text-2);font-size:15px}
  .every{display:flex;flex-direction:column;gap:12px;padding-top:12px;border-top:1px solid var(--border)}
  ul{padding-left:20px;list-style:disc}
  .move{display:flex;flex-wrap:wrap;align-items:center;gap:12px}
</style>
