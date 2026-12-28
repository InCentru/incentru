<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get } from "../lib/api";
  import { t } from "../lib/i18n";
  import {
    RULED, RULE_HELP, RULE_RANK, changed, className, classRuleOn, floorRule, loose, p, presetOf, presetTitle, presets, reviewCount,
    ruleLabel, schedulePreview, visibility, type Control,
  } from "../places/privacy.svelte";
  import Caution from "./PrivacyCaution.svelte";
  import Fields from "./PrivacyFields.svelte";
  import PrivacySeg from "./PrivacySeg.svelte";

  let { arg, field }: { arg: string; field?: string } = $props();

  const SEG: Record<string, string[]> = { text: ["standin", "summary", "record", "real"], personal: ["standin", "hints", "real"], identifier: ["standin", "hints", "real"] };
  let fieldsOpen = $state(false);
  let guides = $state<{ key: string; title: string; url: string }[]>([]);
  onMount(() => {
    get<{ key: string; title: string; url: string }[] | null>("/api/guides").then((g) => (guides = (g || []).filter((x) => x.key === "choose-what-your-ai-sees")), () => {});
  });
  $effect(() => {
    if (reviewCount(p.sel) > 0 || p.sel === arg) fieldsOpen = true;
  });

  const sys = $derived(p.systems.find((c) => c.name === p.sel));
  const who = $derived(sys ? sys.connector_name || sys.connector : "");
  const rec = $derived(sys?.recommended);
  const own = $derived(p.classRules.some((r) => r.connection === p.sel));
  const now = $derived(presetOf(p.sel));
  const every = $derived(presetOf(""));
  const inForce = $derived(
    !!rec && RULED.every((c) => classRuleOn(c, p.sel) === rec.rules[c]) &&
      rec.exceptions.every((e) => p.exceptions.some((x) => x.connection === p.sel && x.field === e.field && x.rule === e.rule)),
  );
  const picked = $derived(!own ? "" : now[1] ? now[0] : "mix");
  const credential = $derived(p.m?.class_info?.find((i) => i.class === "credential") || { title: t("Passwords and keys"), why: t("Never sent, whatever you choose.") });

  function pick(system: string) {
    p.sel = system;
    history.replaceState(null, "", location.pathname + "#privacy/" + encodeURIComponent(system));
    schedulePreview();
  }

  function usePreset(key: string) {
    p.classRules = p.classRules.filter((r) => r.connection !== p.sel);
    const x = presets().find((y) => y.key === key);
    if (x) for (const c of RULED) p.classRules.push({ class: c, rule: x.rules[c], connection: p.sel });
    changed();
  }

  function useRecommended() {
    if (!rec) return;
    p.classRules = p.classRules.filter((r) => r.connection !== p.sel).concat(rec.class_rules.map((r) => ({ class: r.class, rule: r.rule, connection: p.sel })));
    const fields = new Set(rec.exceptions.map((e) => e.field));
    p.exceptions = p.exceptions.filter((e) => e.connection !== p.sel || !fields.has(e.field)).concat(rec.exceptions.map((e) => ({ field: e.field, rule: e.rule, connection: p.sel })));
    changed();
  }

  function setClass(cls: string, rule: string) {
    p.classRules = p.classRules.filter((x) => x.class !== cls || x.connection !== p.sel);
    p.classRules.push({ class: cls, rule, connection: p.sel });
    changed();
  }

  function why(cls: string, rule: string, info: string): string {
    const mine = p.classRules.find((r) => r.class === cls && r.connection === p.sel);
    const recommended = mine && rec && rec.rules[cls] === rule;
    if (recommended && rec.why?.[cls]) return t("{reason} Recommended for {system}.", { reason: rec.why[cls], system: who });
    if (mine && !recommended && !now[1]) return t("You changed this for {system}.", { system: p.sel });
    return info;
  }

  const options = (cls: string, rule: string) => {
    const opts = (SEG[cls] || ["standin", "real"]).slice();
    if (!opts.includes(rule)) opts.unshift(rule);
    return opts.map((r) => ({
      value: r, label: ruleLabel(r), disabled: RULE_RANK[r] > RULE_RANK[floorRule(cls)],
      title: t(RULE_HELP[r]) + (r === "summary" && !p.lm.set ? " " + t("There is no local model on this computer yet: until there is, the AI gets the placeholder.") : ""),
    }));
  };

  // A connector's control sets one rule for a group of the system's fields at once.
  function controlNow(ctl: Control): string {
    const set = ctl.fields.map((f) => p.exceptions.find((e) => e.field === f && e.connection === p.sel));
    return set.every((e) => !e) ? "each" : set.every((e) => e && e.rule === set[0]!.rule) ? set[0]!.rule : "mixed";
  }
  function setControl(ctl: Control, rule: string) {
    p.exceptions = p.exceptions.filter((e) => e.connection !== p.sel || !ctl.fields.includes(e.field));
    if (rule !== "each") for (const field of ctl.fields) p.exceptions.push({ field, rule, connection: p.sel });
    changed();
  }
</script>

<section class="panel" aria-labelledby="systems">
  <h2 id="systems">{t("Systems")}</h2>
  {#if !p.systems.length}
    <p class="quiet">{t("Add a system to choose what the AI gets of its fields.")}</p>
    {#each guides as g}<a href={g.url} target="_blank" rel="noopener noreferrer">{g.title}</a>{/each}
  {:else}
    <p class="quiet">{t("Choose what the AI may see from each system. Passwords and keys are never sent, and neither are values shaped like keys, access codes or webhook addresses, whatever field holds them.")}</p>
    <div class="pick" role="group" aria-label={t("System")}>
      {#each p.systems as c (c.name)}
        {@const n = reviewCount(c.name)}
        <button type="button" aria-pressed={c.name === p.sel} title={c.connector_name || c.connector} onclick={() => pick(c.name)}>
          {c.name} · {visibility(c.name)}{#if n}<span class="tag">{t("{n} to review", { n })}</span>{/if}
        </button>
      {/each}
    </div>

    <div class="block">
      <h3>{t("What the AI may see from {system}", { system: p.sel })}</h3>
      <select class="in" aria-label={t("What the AI may see from {system}", { system: p.sel })} value={picked} onchange={(e) => usePreset(e.currentTarget.value === "mix" ? "" : e.currentTarget.value)}>
        <option value="">{t("Same as every system ({preset})", { preset: every[1] ? presetTitle(every[0]) : t("your own mix") })}</option>
        {#each presets() as x (x.key)}
          <option value={x.key} disabled={!x.allowed}>{rec && rec.preset === x.key ? t("{preset} · recommended for {system}", { preset: x.title, system: who }) : x.title}</option>
        {/each}
        {#if own && !now[1]}<option value="mix">{t("Your own mix, closest to {preset}", { preset: presetTitle(now[0]) })}</option>{/if}
      </select>
      {#if rec}
        <div class="line">
          <span class="quiet">
            {#if inForce}{t("These are the settings recommended for {system}.", { system: who })}
            {:else if Object.keys(rec.why || {}).length}{t("Recommended for {system}: {preset}, with changes for this kind of system.", { system: who, preset: presetTitle(rec.preset) })}
            {:else}{t("Recommended for {system}: {preset}.", { system: who, preset: presetTitle(rec.preset) })}{/if}
          </span>
          {#if !inForce}<button type="button" class="small" onclick={useRecommended}>{t("Use the recommended settings")}</button>{/if}
        </div>
      {/if}
      {#each RULED as cls (cls)}
        {@const info = p.m?.class_info?.find((i) => i.class === cls) || { title: className(cls), why: "" }}
        {@const rule = classRuleOn(cls, p.sel)}
        <div class="rule">
          <div class="who"><span>{info.title}</span><span class="quiet">{why(cls, rule, info.why)}</span></div>
          <PrivacySeg options={options(cls, rule)} value={rule} label={t("{kind} on {system}", { kind: info.title, system: p.sel })} onpick={(r) => setClass(cls, r)} />
        </div>
        {#if cls === "text" && loose(rule)}<Caution />{/if}
      {/each}
      <div class="rule">
        <div class="who"><span>{credential.title}</span><span class="quiet">{credential.why}</span></div>
        <span class="never">{t("Never sent")}</span>
      </div>
    </div>

    {#if sys?.controls?.length}
      <div class="block">
        <h3>{t("From the {connector} connector", { connector: who })}</h3>
        {#each sys.controls as ctl (ctl.title)}
          {@const cur = controlNow(ctl)}
          <div class="rule">
            <div class="who">
              <span>{ctl.title}</span>
              <span class="quiet">{ctl.help || ctl.fields.join(", ")}</span>
              {#if ctl.default}<span class="quiet">{t("Recommended: {rule}.", { rule: ruleLabel(ctl.default).toLowerCase() })}</span>{/if}
            </div>
            <PrivacySeg
              options={[...ctl.rules.map((r) => ({ value: r, label: ruleLabel(r) })), { value: "each", label: t("Each field") }]}
              value={cur} label={ctl.title} onpick={(r) => setControl(ctl, r)} />
          </div>
          {#if cur === "mixed"}<span class="quiet">{t("Its fields have different rules: see the table.")}</span>{/if}
          {#if loose(cur)}<Caution />{/if}
        {/each}
      </div>
    {/if}

    <Fields bind:open={fieldsOpen} focus={arg === p.sel ? field : ""} />
  {/if}
</section>

<style>
  .panel{display:flex;flex-direction:column;gap:16px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  h2{font-size:20px;font-weight:600}
  h3{font-size:17px;font-weight:600}
  .quiet{color:var(--text-2);font-size:15px}
  .pick{display:flex;flex-direction:column;gap:8px}
  .pick button{display:inline-flex;align-items:center;gap:8px;min-height:44px;padding:6px 16px;border:1px solid var(--border-strong);border-radius:12px;background:transparent;font-size:15px;cursor:pointer}
  .pick button[aria-pressed="true"]{background:var(--primary);color:var(--on-primary);font-weight:600}
  .tag{padding:2px 8px;border:1px solid currentColor;border-radius:8px;font-size:13px}
  .block{display:flex;flex-direction:column;align-items:flex-start;gap:12px;padding-top:16px;border-top:1px solid var(--border)}
  .rule{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px 20px;width:100%}
  .who{display:flex;flex-direction:column;gap:4px;flex:1 1 260px;min-width:0}
  .line{display:flex;flex-wrap:wrap;align-items:center;gap:8px 16px}
  .small{min-height:44px;padding:4px 14px;border:1px solid var(--border-strong);border-radius:10px;background:transparent;font-size:15px;cursor:pointer}
  .small:hover{background:var(--surface-2)}
  .never{color:var(--text-2)}
</style>
