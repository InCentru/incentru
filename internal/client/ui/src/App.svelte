<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { followDoing } from "./lib/doing.svelte";
  import { t } from "./lib/i18n";
  import { loadAhead, pageOf, partOf, partsFor, type Part } from "./lib/parts.svelte";
  import { oversight, refreshOversight, shown } from "./lib/oversight.svelte";
  import { SCREENS } from "./lib/router";
  import { app, loadPage, refreshOverview, search, waitingNow, whileOpen } from "./lib/store.svelte";
  import { approvalsOnly, manages, mayOpen, onServer, serverApprovesOnly, viewing } from "./lib/target.svelte";
  import Dialog from "./parts/Dialog.svelte";
  import Gate from "./parts/Gate.svelte";
  import HereOnly from "./parts/HereOnly.svelte";
  import NotForYou from "./parts/NotForYou.svelte";
  import Opening from "./parts/Opening.svelte";
  import Rail from "./parts/Rail.svelte";
  import ServerBar from "./parts/ServerBar.svelte";
  import Side from "./parts/Side.svelte";
  import Toast from "./parts/Toast.svelte";
  import Person from "./places/Person.svelte";
  import OnServer from "./places/OnServer.svelte";
  import Tasks from "./places/Tasks.svelte";
  import Thing from "./places/Thing.svelte";

  const screen = $derived(SCREENS[app.route.name]);
  const waiting = $derived(approvalsOnly() ? 0 : waitingNow());
  const open = $derived(mayOpen(app.route.name));
  // The first start is a page of its own, without the menu and the box.
  const setup = $derived(app.route.name === "start" && !onServer() && open);
  const part = $derived(partOf(app.route));
  const Page = $derived(part && pageOf(part));
  const Find = $derived(app.over ? pageOf("find") : undefined);
  // The page under Find may still get its own title meanwhile.
  const title = $derived(app.over ? t(SCREENS.find.title) : app.title);
  let main = $state<HTMLElement>();

  // An AI tool or a routine can ask for a change while any screen is open, and the menu says so.
  $effect(() => {
    void viewing.server?.id;
    if (app.phase === "in" && !approvalsOnly()) untrack(() => refreshOverview().catch(() => {}));
  });
  $effect(() => {
    void viewing.server?.id;
    oversight.now = null;
    if (app.phase === "in" && !approvalsOnly()) untrack(() => refreshOversight().catch(() => {}));
  });
  // What incentru is doing is asked for by whoever manages the machine, and again for another machine.
  const follows = $derived(app.phase === "in" && !approvalsOnly() && manages() ? viewing.server?.id || "here" : "");
  $effect(() => (follows ? untrack(followDoing) : undefined));
  // The line about the record is on every page but these, so it is on screen once a page is.
  $effect(() => {
    const now = oversight.now;
    if (now && app.phase === "in" && !setup && !approvalsOnly() && document.visibilityState === "visible") untrack(() => shown(now).catch(() => {}));
  });
  onMount(() =>
    whileOpen(() => {
      if (approvalsOnly()) return;
      refreshOverview().catch(() => {});
      refreshOversight().catch(() => {});
    }),
  );

  // What the person may do can change while a page is shown, and open it.
  $effect(() => {
    if (app.phase === "in" && (app.over ? !Find : open && part && !Page)) untrack(loadPage);
  });
  // The other pages load while the window is idle, so opening one does not wait.
  const ahead = $derived(app.phase === "in" ? partsFor(approvalsOnly() ? (name) => name === "approvals" : mayOpen).join() : "");
  $effect(() => (ahead ? untrack(() => loadAhead(ahead.split(",") as Part[])) : undefined));

  function keys(e: KeyboardEvent) {
    if (app.phase !== "in" || approvalsOnly() || setup || e.key.toLowerCase() !== "k" || e.ctrlKey === e.metaKey || e.altKey || e.shiftKey) return;
    e.preventDefault();
    search();
  }
  // A script dropped anywhere in the window is started from, and a list is given to AI tools. A page with a place of its own for
  // files takes them first, and the page that starts from a script reads any file itself.
  const takes = (e: DragEvent) => app.phase === "in" && !setup && !approvalsOnly() && !onServer() && (mayOpen("script") || mayOpen("ai-tools"))
    && !(app.route.name === "script" && !app.route.arg) && !e.defaultPrevented && !!e.dataTransfer?.types.includes("Files");
  async function drop(e: DragEvent) {
    if (!takes(e)) return;
    e.preventDefault(); // or the browser opens the file in place of the app
    const file = e.dataTransfer?.files[0];
    if (file) await (await import("./lib/drop")).startFrom(file);
  }
  // The skip link moves the focus without changing the address, which picks the screen.
  function skip(e: MouseEvent) {
    e.preventDefault();
    main?.focus();
  }
</script>

<svelte:head>
  <title>{(waiting ? `(${waiting}) ` : "") + (title && app.phase === "in" ? `${title} · ` : "") + "incentru"}</title>
</svelte:head>
<svelte:window onkeydown={keys} ondragover={(e) => { if (takes(e)) e.preventDefault(); }} ondrop={drop} />

{#if app.phase === "out"}
  <Gate />
{:else if app.phase === "in" && setup}
  {#if Page}<Page />{:else if part}<main class="setup"><Opening {part} title={t(screen.title)} bare /></main>{/if}
{:else if app.phase === "in"}
  <div class="app">
    <a class="skip" href="#main" onclick={skip}>{t("Skip to the main content")}</a>
    {#if !approvalsOnly()}<Rail />{/if}
    <main id="main" tabindex="-1" bind:this={main}>
      {#if serverApprovesOnly()}<ServerBar />{/if}
      <!-- Where the menu is too narrow for the words, they stand here. -->
      {#if oversight.now && !approvalsOnly()}<a class="kept" href="#sessions">{t("{org} keeps a record of your AI sessions", { org: oversight.now.org })}</a>{/if}
      {#if app.over}{#if !mayOpen("find")}<NotForYou title={t("Find")} />{:else if Find}<Find />{:else}<Opening part="find" title={t("Find")} />{/if}{/if}
      <!-- The page under Find keeps what was typed and opened in it. -->
      <div class="page" hidden={app.over}>
      {#if !open}<NotForYou title={t(screen.title)} />
      {:else if ["tasks", "routines", "by-hand"].includes(app.route.name)}<Tasks />
      {:else if app.route.name === "person"}<Person id={app.route.arg || ""} />
      {:else if app.route.name === "thing"}<Thing id={app.route.arg || ""} />
      {:else if app.route.name === "on"}{#key app.route.arg}<OnServer />{/key}
      {:else if app.route.name === "start"}<HereOnly />
      {:else if Page}<Page />
      {:else if part}<Opening {part} title={t(screen.title)} />{/if}
      </div>
    </main>
    {#if !approvalsOnly()}<Side />{/if}
  </div>
{/if}
<Dialog />
<Toast />

<style>
  .app{display:flex;min-height:100vh}
  main{--gap:20px;flex:1 1 0;min-width:0;display:flex;flex-direction:column;gap:var(--gap);padding:0 var(--gut) 40px}
  main.setup{padding-top:var(--gap)}
  .page{display:contents}
  .kept{display:none;padding:10px 0 0;color:var(--t2);font-size:var(--f-2);overflow-wrap:anywhere}
  @media (max-width:1140px){.kept{display:block}}
  .skip{position:absolute;left:12px;top:-80px;z-index:30;padding:8px 12px;border-radius:var(--r);background:var(--ac);color:var(--acx);font-weight:500;text-decoration:none}
  .skip:focus{top:12px}
  /* --under is how much of the window the menu at the bottom takes. */
  @media (max-width:640px){main{--under:calc(56px + var(--doing));padding-bottom:calc(84px + var(--doing))}}
  :global(body.phone) main{--under:0px;padding-bottom:28px}
</style>
