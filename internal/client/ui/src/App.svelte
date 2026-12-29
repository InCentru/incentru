<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { t } from "./lib/i18n";
  import { PARTS, SCREENS } from "./lib/router";
  import { app, overview, refreshOverview, search, whileOpen } from "./lib/store.svelte";
  import { approvalsOnly, isTheirs, keeps, manages, mayUse, onServer, serverApprovesOnly } from "./lib/target.svelte";
  import Chip from "./parts/Chip.svelte";
  import Gate from "./parts/Gate.svelte";
  import HereOnly from "./parts/HereOnly.svelte";
  import NotForYou from "./parts/NotForYou.svelte";
  import PausedBar from "./parts/PausedBar.svelte";
  import Rail from "./parts/Rail.svelte";
  import ServerBar from "./parts/ServerBar.svelte";
  import Toast from "./parts/Toast.svelte";
  import Access from "./places/Access.svelte";
  import Activity from "./places/Activity.svelte";
  import AITools from "./places/AITools.svelte";
  import Clients from "./places/Clients.svelte";
  import Cloud from "./places/Cloud.svelte";
  import Data from "./places/Data.svelte";
  import FirstRun from "./places/FirstRun.svelte";
  import Help from "./places/Help.svelte";
  import Notifications from "./places/Notifications.svelte";
  import Privacy from "./places/Privacy.svelte";
  import Safety from "./places/Safety.svelte";
  import Settings from "./places/Settings.svelte";
  import AddSites from "./places/AddSites.svelte";
  import AddSystem from "./places/AddSystem.svelte";
  import Approval from "./places/Approval.svelte";
  import CopySafely from "./places/CopySafely.svelte";
  import Find from "./places/Find.svelte";
  import Home from "./places/Home.svelte";
  import Person from "./places/Person.svelte";
  import Server from "./places/Server.svelte";
  import SetUp from "./places/SetUp.svelte";
  import System from "./places/System.svelte";
  import Systems from "./places/Systems.svelte";
  import RoutineEditor from "./places/Routine.svelte";
  import CheckUp from "./places/CheckUp.svelte";
  import CheckUps from "./places/CheckUps.svelte";
  import Review from "./places/Review.svelte";
  import Reviews from "./places/Reviews.svelte";
  import Routines from "./places/Routines.svelte";
  import Run from "./places/Run.svelte";
  import Session from "./places/Session.svelte";
  import OneClient from "./places/OneClient.svelte";
  import OnServer from "./places/OnServer.svelte";
  import OpenTask from "./places/OpenTask.svelte";
  import OwnTask from "./places/OwnTask.svelte";
  import List from "./places/List.svelte";
  import TaskFlow from "./places/TaskFlow.svelte";
  import TaskList from "./places/TaskList.svelte";
  import Tasks from "./places/Tasks.svelte";
  import Thing from "./places/Thing.svelte";

  const screen = $derived(SCREENS[app.route.name]);
  const parts = $derived(approvalsOnly() ? undefined : PARTS[screen.place]);
  const waiting = $derived(approvalsOnly() ? 0 : overview()?.approvals_pending || 0);
  // What the rules about who may do what leave this person. The settings of this app stay theirs.
  const settings = $derived(app.route.name === "server" || app.route.name === "on" || (app.route.name === "settings" && !onServer()));
  const open = $derived(
    approvalsOnly() || settings || (mayUse() && (app.route.name === "settings" ? manages() : screen.needs === "manages" ? manages() : screen.needs === "keeps" ? keeps() : screen.needs === "theirs" ? isTheirs() : true)),
  );
  let main = $state<HTMLElement>();

  // An AI tool or a routine can ask for a change while any screen is open, and the menu says so.
  // Home asks for itself.
  onMount(() =>
    whileOpen(() => {
      if (app.route.name !== "home" && !approvalsOnly()) refreshOverview().catch(() => {});
    }),
  );

  // On a narrow screen the chips scroll sideways: the one for this screen must be in sight.
  let chips = $state<HTMLElement>();
  $effect(() => {
    void app.route.name;
    chips?.querySelector("[aria-current]")?.scrollIntoView({ block: "nearest", inline: "center" });
  });

  // The chip for routines says how many are on, as the tray does.
  const chip = (name: string, label: string) =>
    name === "routines" && app.routinesOn ? `${t(label)} · ${app.routinesOn}` : t(label);

  function keys(e: KeyboardEvent) {
    if (app.phase !== "in" || approvalsOnly() || e.key.toLowerCase() !== "k" || e.ctrlKey === e.metaKey || e.altKey || e.shiftKey) return;
    e.preventDefault();
    search();
  }
  // The skip link moves the focus without changing the address, which picks the screen.
  function skip(e: MouseEvent) {
    e.preventDefault();
    main?.focus();
  }
</script>

<svelte:head>
  <title>{(waiting ? `(${waiting}) ` : "") + (app.title && app.phase === "in" ? `${app.title} · ` : "") + "incentru"}</title>
</svelte:head>
<svelte:window onkeydown={keys} />

{#if app.phase === "out"}
  <Gate />
{:else if app.phase === "in" && app.route.name === "start" && !onServer() && open}
  <FirstRun />
{:else if app.phase === "in"}
  <div class="app">
    <a class="skip" href="#main" onclick={skip}>{t("Skip to the main content")}</a>
    {#if !approvalsOnly()}<Rail />{/if}
    <main id="main" tabindex="-1" bind:this={main}>
      {#if serverApprovesOnly()}<ServerBar />{/if}
      {#if overview()?.paused && !approvalsOnly() && manages()}<PausedBar />{/if}
      {#if parts && mayUse()}
        <nav class="parts" bind:this={chips} aria-label={t(SCREENS[screen.place].title)}>
          {#each parts as part (part.name)}<Chip label={chip(part.name, part.label)} href={`#${part.name}`} on={part.name === app.route.name || (part.name === "tasks" && (app.route.name === "task" || app.route.name === "run" || app.route.name === "own-task" || app.route.name === "open-task" || app.route.name === "checkups" || app.route.name === "checkup")) || (part.name === "routines" && app.route.name === "routine") || (part.name === "find" && app.route.name === "thing") || (part.name === "people" && (app.route.name === "reviews" || app.route.name === "review"))} />{/each}
        </nav>
      {/if}
      {#if !open}<NotForYou title={t(screen.title)} />
      {:else if app.route.name === "home"}<Home />
      {:else if app.route.name === "find"}<Find />
      {:else if app.route.name === "people"}<Access />
      {:else if app.route.name === "reviews"}<Reviews />
      {:else if app.route.name === "review"}{#key app.route.arg}<Review />{/key}
      {:else if app.route.name === "person"}<Person />
      {:else if app.route.name === "thing"}<Thing />
      {:else if app.route.name === "copy"}<CopySafely />
      {:else if app.route.name === "tasks"}<Tasks />
      {:else if app.route.name === "checkups"}<CheckUps />
      {:else if app.route.name === "checkup"}{#key app.route.arg}<CheckUp />{/key}
      {:else if app.route.name === "task"}{#key app.route.arg}<TaskFlow />{/key}
      {:else if app.route.name === "task-list"}{#key app.route.arg}<TaskList />{/key}
      {:else if app.route.name === "list"}{#key app.route.arg}<List />{/key}
      {:else if app.route.name === "run"}{#key app.route.arg}<Run />{/key}
      {:else if app.route.name === "own-task"}{#key app.route.arg}<OwnTask />{/key}
      {:else if app.route.name === "open-task"}<OpenTask />
      {:else if app.route.name === "routines"}<Routines />
      {:else if app.route.name === "routine"}{#key app.route.arg}<RoutineEditor />{/key}
      {:else if app.route.name === "systems"}<Systems />
      {:else if app.route.name === "add-sites"}<AddSites />
      {:else if app.route.name === "client" && app.route.arg}{#key app.route.arg}<OneClient />{/key}
      {:else if app.route.name === "clients" || app.route.name === "client"}<Clients />
      {:else if app.route.name === "connections"}<System />
      {:else if app.route.name === "connect" && app.route.arg}<SetUp />
      {:else if app.route.name === "connect"}<AddSystem />
      {:else if app.route.name === "server"}<Server />
      {:else if app.route.name === "on"}{#key app.route.arg}<OnServer />{/key}
      {:else if (app.route.name === "approvals" || app.route.name === "sessions") && app.route.arg}{#key app.route.arg}{#if app.route.name === "approvals"}<Approval />{:else}<Session />{/if}{/key}
      {:else if ["activity", "approvals", "sessions"].includes(app.route.name)}{#key app.route.name}<Activity />{/key}
      {:else if app.route.name === "settings"}{#key app.route.arg}<Settings />{/key}
      {:else if app.route.name === "safety"}<Safety />
      {:else if app.route.name === "notifications"}<Notifications />
      {:else if app.route.name === "privacy"}{#key app.route.arg}<Privacy />{/key}
      {:else if app.route.name === "ai-tools"}<AITools />
      {:else if app.route.name === "data"}{#key app.route.arg}<Data />{/key}
      {:else if app.route.name === "cloud"}<Cloud />
      {:else if app.route.name === "health"}<Help />
      {:else if app.route.name === "start"}<HereOnly />{/if}
    </main>
  </div>
{/if}
<Toast />

<style>
  .app{display:flex;min-height:100vh}
  main{flex:1 1 0;min-width:0;display:flex;flex-direction:column;gap:32px;max-width:1280px;padding:40px 48px 56px}
  .skip{position:absolute;left:12px;top:-80px;z-index:30;padding:14px 20px;border-radius:12px;background:var(--primary);color:var(--on-primary);font-weight:600;text-decoration:none}
  .skip:focus{top:12px}
  .parts{display:flex;flex-wrap:wrap;gap:10px}
  @media (max-width:900px){main{padding:32px 28px 48px}}
  @media (max-width:640px){
    main{gap:26px;padding:24px 16px 104px}
    .parts{flex-wrap:nowrap;margin:0 -16px;padding:2px 16px;overflow-x:auto;scrollbar-width:none}
  }
  :global(body.phone) main{padding-bottom:32px}
</style>
