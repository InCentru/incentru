<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import { SCREENS, type Place } from "../lib/router";
  import { app, overview, search, view } from "../lib/store.svelte";
  import { manages, onServer, viewing } from "../lib/target.svelte";
  import Dot from "./Dot.svelte";
  import Count from "./Count.svelte";
  import Icon from "./Icon.svelte";
  import Logo from "./Logo.svelte";
  import type { IconName } from "./icons";

  const PLACES: { place: Place; icon: IconName }[] = [
    { place: "home", icon: "home" },
    { place: "tasks", icon: "task" },
    { place: "activity", icon: "activity" },
    { place: "systems", icon: "plug" },
  ];
  const here = $derived(SCREENS[app.route.name].place);
  const waiting = $derived(overview()?.approvals_pending || 0);

  const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K";

  // The switch between this computer and the servers the app is paired with.
  function pick(id: string) {
    view(viewing.servers.find((s) => s.id === id) || null);
  }
</script>

{#snippet item(place: Place, icon: IconName)}
  {@const label = t(SCREENS[place].title)}
  {@const badge = place === "activity" ? waiting : 0}
  <a class="item" href={`#${place}`} title={label} aria-current={here === place ? "page" : undefined}
    aria-label={badge ? `${label}, ${tn(badge, "{n} change waits for your OK", "{n} changes wait for your OK")}` : undefined}>
    <span class="picture"><Icon name={icon} /></span>
    <span class="label">{label}</span>{#if badge}<span class="badge">{#if badge > 99}99+{:else}<Count n={badge} />{/if}</span>{/if}
  </a>
{/snippet}

<nav class="rail" aria-label={t("Main")}>
  <a class="logo" href="#home" aria-label={t("incentru, home")}><Logo /><span class="label">{"incentru"}</span></a>
  <a class="item find" href="#find" title={t("Find")} aria-current={here === "find" ? "page" : undefined} aria-keyshortcuts="Control+K Meta+K"
    onclick={(e) => { if (e.ctrlKey || e.metaKey || e.shiftKey) return; e.preventDefault(); search(); }}>
    <span class="picture"><Icon name="find" /></span><span class="label">{t("Find")}</span><kbd aria-hidden="true">{shortcut}</kbd>
  </a>
  {#if viewing.servers.length}
    <!-- The name shown wraps in the narrow menu; the list itself is the browser's own, laid over it. -->
    <span class="where">
      <span class="shown" aria-hidden="true">{viewing.server?.name || t("This computer")}</span>
      <select aria-label={t("Which incentru you see")} value={viewing.server?.id || ""} onchange={(e) => pick(e.currentTarget.value)}>
        <option value="">{t("This computer")}</option>
        {#each viewing.servers as s (s.id)}<option value={s.id}>{s.name}</option>{/each}
      </select>
    </span>
  {/if}
  {#each PLACES as p (p.place)}{@render item(p.place, p.icon)}{/each}
  <div class="space"></div>
  {#if overview()?.ai_used}
    <a class="ai" href="#settings" title={overview()?.paused ? t("AI paused") : t("AI on")}>
      <Dot state={overview()?.paused ? "warn" : "ok"} /><span class="label">{overview()?.paused ? t("AI paused") : t("AI on")}</span>
    </a>
  {/if}
  {#if manages() || !onServer()}{@render item("settings", "settings")}{/if}
</nav>

<style>
  .rail{position:sticky;top:0;flex:none;display:flex;flex-direction:column;gap:2px;width:var(--menu);height:100vh;padding:12px 8px 10px;border-right:1px solid var(--ln);background:var(--side);overflow-y:auto;scrollbar-width:none}
  .logo{flex:none;display:flex;align-items:center;gap:8px;height:30px;margin-bottom:8px;padding:0 8px;border-radius:var(--r);font-size:14px;font-weight:600;text-decoration:none}
  .item,.ai{position:relative;flex:none;display:flex;align-items:center;gap:9px;min-height:var(--ctl);padding:0 8px;border-radius:var(--r);color:var(--t2);font-weight:500;text-decoration:none;transition:background var(--fast),color var(--fast)}
  .item:hover,.ai:hover{background:var(--hov);color:var(--t1)}
  .item[aria-current]{background:var(--btn);color:var(--t1)}
  .find{margin-bottom:10px;background:var(--btn);font-weight:400}
  .find:hover,.find[aria-current]{background:var(--btnh)}
  kbd{margin-left:auto;color:var(--t3);font-family:var(--mono);font-size:11px}
  .find:hover kbd,.find[aria-current] kbd{color:var(--t2)}
  .label{min-width:0;overflow-wrap:anywhere;line-height:1.3}
  .badge{margin-left:auto;color:var(--wa);font-size:var(--f-2);font-weight:500}
  .where{position:relative;flex:none;display:flex;align-items:center;min-height:var(--ctl);margin-bottom:8px;padding:4px 20px 4px 8px;border:1px solid var(--ln2);border-radius:var(--r);background:var(--bg)}
  .where::after{content:"";position:absolute;right:9px;top:50%;width:5px;height:5px;margin-top:-4px;border:solid var(--t3);border-width:0 1.35px 1.35px 0;transform:rotate(45deg);pointer-events:none}
  .where:focus-within{border-color:var(--ac);outline:1px solid var(--ac)}
  .shown{min-width:0;font-weight:500;line-height:1.25;overflow-wrap:break-word}
  select{position:absolute;inset:0;width:100%;height:100%;opacity:0;font:inherit;cursor:pointer}
  .space{flex:1}
  .ai{padding-left:12px}
  @media (max-width:1140px) and (min-width:641px){
    .item .label,.logo .label,.ai .label,kbd{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}
    .item,.logo{padding:0 9.5px}
    .logo{padding:0 7px}
    .ai{padding-left:14px}
    .badge{position:absolute;right:2px;top:0;font-size:11px}
    .where{padding:4px 3px}
    .where::after{display:none}
    .shown{font-size:9px;overflow-wrap:anywhere}
  }
  @media (max-width:640px){
    .rail{position:fixed;inset:auto 0 0;z-index:20;flex-direction:row;gap:0;width:auto;height:56px;padding:4px max(4px,env(safe-area-inset-right)) 4px max(4px,env(safe-area-inset-left));border-top:1px solid var(--ln);border-right:0;overflow:visible}
    .logo,.where,.space,.ai,kbd{display:none}
    .item{flex:1 1 0;min-width:0;flex-direction:column;justify-content:center;gap:3px;min-height:48px;margin:0;padding:0 2px;background:none}
    .item[aria-current]{background:var(--btn)}
    .label{font-size:11px;text-align:center}
    .badge{position:absolute;left:50%;top:2px;margin-left:12px}
  }
</style>
