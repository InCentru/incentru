<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { aiLine } from "../lib/aisees";
  import { t, tn } from "../lib/i18n";
  import { oversight } from "../lib/oversight.svelte";
  import { SCREENS, type Place } from "../lib/router";
  import { app, overview, search, view, waitingNow } from "../lib/store.svelte";
  import { manages, onServer, viewing } from "../lib/target.svelte";
  import { flipTheme, theme } from "../lib/theme.svelte";
  import DoingLine from "./DoingLine.svelte";
  import Dot from "./Dot.svelte";
  import Count from "./Count.svelte";
  import Logo from "./Logo.svelte";

  // Drawn at the size they show, 16 px, so their lines stay sharp.
  const DRAW = {
    find: "M7 12A5 5 0 1 0 7 2a5 5 0 0 0 0 10zM10.8 10.8 14 14",
    tasks: "M8 1.8 14 5 8 8.2 2 5zM2 8.3l6 3.2 6-3.2M2 11.4l6 3.2 6-3.2",
    waiting: "M8 8.4l6 3.1-6 3.1-6-3.1zM8 1.4v4.4M5.8 3.8 8 5.9l2.2-2.1",
    activity: "M2 3.5h1.6M6 3.5h8M2 8h1.6M6 8h6M2 12.5h1.6M6 12.5h7",
    systems: "M8 1.5l3.6 1.9L8 5.3 4.4 3.4zM4.4 9l3.6 1.9-3.6 1.9L.8 10.9zM11.6 9l3.6 1.9-3.6 1.9L8 10.9zM8 5.3v2.2",
    theme: "M8 13.5a5.5 5.5 0 1 0 0-11zM8 2.5a5.5 5.5 0 0 0 0 11z M8 2.5v11",
    settings: "M2 4.5h6.5M12.5 4.5H14M10.5 2.8v3.4M2 11.5h1.5M7.5 11.5H14M5.5 9.8v3.4",
  };
  const PLACES: { place: Exclude<Place, "settings">; href: string; name: string }[] = [
    { place: "tasks", href: "#tasks", name: "tasks" },
    { place: "waiting", href: "#approvals", name: "approvals" },
    { place: "activity", href: "#activity", name: "activity" },
    { place: "systems", href: "#systems", name: "systems" },
  ];
  const here = $derived(app.over ? undefined : SCREENS[app.route.name].place);
  const waiting = $derived(waitingNow());
  const ai = $derived(aiLine(overview()));
  const themeWord = $derived(theme.now === "dark" ? t("Dark") : t("Light"));

  const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K";

  // The switch between this computer and the servers the app is paired with.
  function pick(id: string) {
    view(viewing.servers.find((s) => s.id === id) || null);
  }
</script>

{#snippet picture(d: string)}<svg class="i" viewBox="0 0 16 16" aria-hidden="true"><path {d} /></svg>{/snippet}

{#snippet item(place: Place, href: string, name: string)}
  {@const label = t(SCREENS[name].title)}
  {@const badge = place === "waiting" ? waiting : 0}
  <a class="item" {href} title={label} aria-current={here === place ? "page" : undefined}
    aria-label={badge ? `${label}, ${tn(badge, "{n} thing", "{n} things")}` : undefined}>
    {@render picture(DRAW[place])}
    <span class="label">{label}</span>{#if badge}<span class="badge">{#if badge > 99}99+{:else}<Count n={badge} />{/if}</span>{/if}
  </a>
{/snippet}

{#snippet aiWords()}
  {#if ai}
    <Dot state={ai.dot} /><span class="label"><span class="tool">{ai.name}</span>{#if ai.words}<span class="sees">{ai.words}</span>{/if}</span>
  {/if}
{/snippet}

<nav class="rail" aria-label={t("Main")}>
  <a class="logo" href="#tasks" aria-label={t("incentru, tasks")}><Logo /><span class="label">{"incentru"}</span></a>
  <button type="button" class="item find" title={t("Find or do")} aria-current={app.over ? "page" : undefined} aria-keyshortcuts="Control+K Meta+K" onclick={search}>
    {@render picture(DRAW.find)}<span class="label">{t("Find or do")}</span><kbd aria-hidden="true">{shortcut}</kbd>
  </button>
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
  {#each PLACES as p (p.place)}{@render item(p.place, p.href, p.name)}{/each}
  <div class="space"></div>
  <DoingLine />
  {#if oversight.now}<a class="ai kept" href="#sessions">{t("{org} keeps a record of your AI sessions", { org: oversight.now.org })}</a>{/if}
  {#if ai && manages()}
    <a class="ai" href={ai.href} title={[ai.name, ai.words].filter(Boolean).join(", ")}>{@render aiWords()}</a>
  {:else if ai}
    <span class="ai" title={[ai.name, ai.words].filter(Boolean).join(", ")}>{@render aiWords()}</span>
  {/if}
  <button type="button" class="item foot" title={t("Change between dark and light")} aria-label={t("{theme}. Change between dark and light", { theme: themeWord })} onclick={flipTheme}>
    {@render picture(DRAW.theme)}<span class="label">{themeWord}</span>
  </button>
  {#if manages() || !onServer()}<span class="foot">{@render item("settings", "#settings", "settings")}</span>{/if}
</nav>

<style>
  .rail{position:sticky;top:0;flex:none;display:flex;flex-direction:column;gap:2px;width:var(--menu);height:100vh;padding:12px 8px 10px;border-right:1px solid var(--ln);background:var(--side);overflow-y:auto;scrollbar-width:none}
  .logo{flex:none;display:flex;align-items:center;gap:8px;height:30px;margin-bottom:8px;padding:0 8px;border-radius:var(--r);font-size:14px;font-weight:600;text-decoration:none}
  .i{flex:none;display:block;width:16px;height:16px;fill:none;stroke:currentColor;stroke-width:1.35;stroke-linecap:round;stroke-linejoin:round}
  .item,.ai{position:relative;flex:none;display:flex;align-items:center;gap:9px;min-height:var(--ctl);padding:0 8px;border-radius:var(--r);color:var(--t2);font-weight:500;text-decoration:none;transition:background var(--fast),color var(--fast)}
  button.item{width:100%;border:0;background:none;text-align:left;cursor:pointer}
  .item:hover,a.ai:hover{background:var(--hov);color:var(--t1)}
  .item[aria-current]{background:var(--btn);color:var(--t1)}
  button.find{margin-bottom:10px;background:var(--btn);font-weight:400}
  button.find[aria-current]{background:var(--sel);color:var(--t1)}
  button.find:hover{background:var(--btnh)}
  kbd{margin-left:auto;color:var(--t3);font-family:var(--mono);font-size:11px}
  .find:hover kbd{color:var(--t2)}
  .label{min-width:0;overflow-wrap:anywhere;line-height:1.3}
  .badge{margin-left:auto;color:var(--wa);font-size:var(--f-2);font-weight:500}
  .where{position:relative;flex:none;display:flex;align-items:center;min-height:var(--ctl);margin-bottom:8px;padding:4px 20px 4px 8px;border:1px solid var(--ln2);border-radius:var(--r);background:var(--bg)}
  .where::after{content:"";position:absolute;right:9px;top:50%;width:5px;height:5px;margin-top:-4px;border:solid var(--t3);border-width:0 1.35px 1.35px 0;transform:rotate(45deg);pointer-events:none}
  .where:focus-within{border-color:var(--ac);outline:1px solid var(--ac)}
  .shown{min-width:0;font-weight:500;line-height:1.25;overflow-wrap:break-word}
  select{position:absolute;inset:0;width:100%;height:100%;opacity:0;font:inherit;cursor:pointer}
  .space{flex:1}
  .ai{align-items:baseline;gap:7px;margin-bottom:6px;padding-block:3px;font-size:var(--f-2)}
  .kept{line-height:1.3;overflow-wrap:anywhere}
  .tool,.sees{display:block}
  .tool{color:var(--t1)}
  .sees{margin-left:-14px;color:var(--t3);font-weight:400}
  @media (max-width:1140px) and (min-width:641px){
    .item .label,.logo .label,.ai .label,kbd{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%);white-space:nowrap}
    .item,.logo{padding:0 9.5px}
    .logo{padding:0 7px}
    .ai{align-items:center;padding-left:14px}
    .kept{display:none}
    .badge{position:absolute;right:2px;top:0;font-size:11px}
    .where{padding:4px 3px}
    .where::after{display:none}
    .shown{font-size:9px;overflow-wrap:anywhere}
  }
  @media (max-width:640px){
    .rail{position:fixed;inset:auto 0 0;z-index:20;flex-direction:row;gap:0;width:auto;height:56px;padding:4px max(4px,env(safe-area-inset-right)) 4px max(4px,env(safe-area-inset-left));border-top:1px solid var(--ln);border-right:0;overflow:visible}
    .logo,.where,.space,.ai,.foot,kbd{display:none}
    button.find{order:1;margin:0;background:none}
    .item{flex:1 1 0;min-width:0;flex-direction:column;justify-content:center;gap:3px;min-height:48px;margin:0;padding:0 2px;background:none}
    .item[aria-current]{background:var(--btn)}
    .label{font-size:11px;text-align:center}
    .badge{position:absolute;left:50%;top:2px;margin-left:12px}
  }
</style>
