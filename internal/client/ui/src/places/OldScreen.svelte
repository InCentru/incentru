<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { untrack } from "svelte";
  import { t } from "../lib/i18n";
  import { render, type OldHeader } from "../lib/old";
  import { SCREENS } from "../lib/router";
  import { app } from "../lib/store.svelte";
  import { ON_SERVER, onServer } from "../lib/target.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";

  let header = $state.raw<OldHeader>({});
  let error = $state("");
  let loading = $state(true);
  let box: HTMLElement;
  let buttons = $state<HTMLElement>();
  let shown = "";
  // These screens set up this computer itself: its AI tools, its data and its place in InCentru
  // Cloud. While a server is shown they say where to do it instead.
  const HERE_ONLY = new Set(["ai-tools", "data", "cloud", "start"]);
  let hereOnly = $state(false);

  async function draw(id: number) {
    const { name, arg, hash } = app.route;
    const screen = SCREENS[name];
    if (!screen.old) return;
    error = "";
    // The same screen drawn again keeps what it shows until the new one is there.
    if (shown !== hash) {
      loading = true;
      header = { title: t(screen.title) };
      box.replaceChildren();
    }
    shown = hash;
    hereOnly = onServer() && HERE_ONLY.has(screen.old);
    if (hereOnly) {
      box.replaceChildren();
      loading = false;
      return;
    }
    try {
      const node = await render(screen.old, arg, (h) => (header = h));
      if (node) box.replaceChildren(node);
    } catch (e) {
      if (id === app.routeId) {
        box.replaceChildren();
        error = (e as Error).message;
      }
    }
    if (id === app.routeId) loading = false;
  }
  $effect(() => {
    const id = app.routeId;
    untrack(() => draw(id));
  });
  $effect(() => {
    if (header.title) app.title = header.title;
    buttons?.replaceChildren(...(header.actions || []));
  });
</script>

<PageHeader title={header.title || ""} line={header.sub}>
  {#if header.actions?.length}<div class="old buttons" bind:this={buttons}></div>{/if}
</PageHeader>
{#if loading}<p class="loading" role="status">{t("Loading…")}</p>{/if}
{#if error}<ErrorBox text={error} />{/if}
{#if hereOnly}<p class="here-only">{t(ON_SERVER)}</p>{/if}
<div class="old" aria-busy={loading} bind:this={box}></div>

<style>
  .loading{color:var(--text-2)}
  .here-only{max-width:65ch;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .buttons{flex-direction:row;flex-wrap:wrap;align-items:center;gap:10px}
</style>
