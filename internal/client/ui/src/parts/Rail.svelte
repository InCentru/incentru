<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t, tn } from "../lib/i18n";
  import { SCREENS, type Place } from "../lib/router";
  import { app, overview, view } from "../lib/store.svelte";
  import { manages, onServer, viewing } from "../lib/target.svelte";
  import Dot from "./Dot.svelte";
  import Icon from "./Icon.svelte";
  import Logo from "./Logo.svelte";
  import type { IconName } from "./icons";

  const PLACES: { place: Place; icon: IconName }[] = [
    { place: "home", icon: "home" },
    { place: "find", icon: "find" },
    { place: "tasks", icon: "task" },
    { place: "activity", icon: "activity" },
    { place: "systems", icon: "plug" },
  ];
  const here = $derived(SCREENS[app.route.name].place);
  const waiting = $derived(overview()?.approvals_pending || 0);

  // The switch between this computer and the servers the app is paired with.
  function pick(id: string) {
    view(viewing.servers.find((s) => s.id === id) || null);
  }
</script>

{#snippet item(place: Place, icon: IconName)}
  {@const label = t(SCREENS[place].title)}
  {@const badge = place === "activity" ? waiting : 0}
  <a class="item" href={`#${place}`} aria-current={here === place ? "page" : undefined}
    aria-label={badge ? `${label}, ${tn(badge, "{n} change waits for your OK", "{n} changes wait for your OK")}` : undefined}>
    <span class="picture"><Icon name={icon} size={26} />{#if badge}<span class="badge">{badge > 99 ? "99+" : badge}</span>{/if}</span>
    <span class="label">{label}</span>
  </a>
{/snippet}

<nav class="rail" aria-label={t("Main")}>
  <a class="logo" href="#home" aria-label={t("incentru, home")}><Logo /></a>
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
    <a class="ai" href="#settings">
      <Dot state={overview()?.paused ? "warn" : "ok"} />{overview()?.paused ? t("AI paused") : t("AI on")}
    </a>
  {/if}
  {#if manages() || !onServer()}{@render item("settings", "settings")}{/if}
</nav>

<style>
  .rail{position:sticky;top:0;flex:none;display:flex;flex-direction:column;gap:6px;width:96px;height:100vh;padding:20px 8px;border-right:1px solid var(--surface-2);background:var(--rail);overflow-y:auto}
  .logo{display:grid;place-items:center;height:56px;margin-bottom:10px;border-radius:14px}
  .item{flex:none;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:6px;height:76px;border-radius:14px;color:var(--text-2);text-decoration:none}
  .item:hover{color:var(--text)}
  .item[aria-current]{background:var(--rail-on);color:var(--text)}
  .label{max-width:100%;font-size:13px;font-weight:500;line-height:1.2;text-align:center;overflow-wrap:anywhere}
  .picture{position:relative;display:grid}
  .badge{position:absolute;top:-7px;left:16px;display:grid;place-items:center;min-width:20px;height:20px;padding:0 6px;border-radius:10px;background:var(--primary);color:var(--on-primary);font-size:12px;font-weight:600}
  .where{position:relative;flex:none;display:flex;align-items:center;min-height:40px;margin-bottom:8px;padding:6px 14px 6px 7px;border:1px solid var(--border-strong);border-radius:10px;background:var(--surface)}
  .where::after{content:"";position:absolute;right:6px;top:50%;width:5px;height:5px;margin-top:-4px;border:solid var(--text-2);border-width:0 1.5px 1.5px 0;transform:rotate(45deg);pointer-events:none}
  .where:focus-within{border-color:var(--focus);outline:1px solid var(--focus)}
  .shown{min-width:0;font-size:12px;font-weight:500;line-height:1.25;overflow-wrap:break-word}
  select{position:absolute;inset:0;width:100%;height:100%;opacity:0;font:inherit;cursor:pointer}
  .space{flex:1}
  .ai{display:flex;align-items:center;justify-content:center;gap:6px;min-height:44px;border-radius:12px;color:var(--text-2);font-size:12px;line-height:1.3;text-align:center;text-decoration:none}
  .ai:hover{color:var(--text)}
  @media (max-height:700px) and (min-width:641px){
    .rail{padding:10px 8px;gap:2px}
    .logo{height:44px;margin-bottom:4px}
    .item{height:64px}
  }
  @media (max-width:640px){
    .rail{position:fixed;inset:auto 0 0;z-index:20;flex-direction:row;gap:0;width:auto;height:72px;padding:4px max(4px,env(safe-area-inset-right)) 4px max(4px,env(safe-area-inset-left));border-top:1px solid var(--border);border-right:0;overflow:visible}
    .logo,.where,.space,.ai{display:none}
    .item{flex:1 1 0;min-width:0;height:64px;gap:4px}
    .label{font-size:11px}
  }
</style>
