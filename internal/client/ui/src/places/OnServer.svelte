<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  // A link to a page of a paired server, such as a change that waits there: shows that server at
  // that page. A link to a server this app isn't paired with says so and changes nothing.
  import { onMount, tick } from "svelte";
  import { t } from "../lib/i18n";
  import { HERE, onPage, to } from "../lib/router";
  import { app, loadServers, replace, view } from "../lib/store.svelte";
  import { viewing, type Chosen } from "../lib/target.svelte";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import PageHeader from "../parts/PageHeader.svelte";

  const link = onPage(app.route.arg);
  let result = $state<"looking" | "unknown" | "failed">("looking");
  let error = $state("");
  let left = false;

  function show(server: Chosen, page: string) {
    if (viewing.server?.id === server?.id) replace(page);
    else view(server, page);
  }

  async function follow() {
    if (!link) return;
    if (link.server === HERE) return show(null, link.page);
    const paired = () => viewing.servers.find((s) => s.id === link.server);
    try {
      if (!paired()) await loadServers();
    } catch (e) {
      error = (e as Error).message;
      result = "failed";
      return;
    }
    if (left) return;
    const server = paired();
    if (server) show(server, link.page);
    else {
      result = "unknown";
      await tick();
      document.getElementById("title")?.focus({ preventScroll: true });
    }
  }

  onMount(() => {
    void follow();
    return () => (left = true);
  });
</script>

{#if result === "unknown"}
  <PageHeader title={t("This link is for a server your app isn't paired with")} />
  <p>{t("It opens only in an app that is paired with that server. On the server, run sudo incentru server pair, then connect to it here.")}</p>
  <div class="buttons"><Button kind="primary" size="large" href={to("server", "connect")}>{t("Connect to a server")}</Button></div>
{:else if result === "failed"}
  <PageHeader title={t("On a server")} />
  <ErrorBox text={error} />
{:else}
  <p role="status">{t("Loading…")}</p>
{/if}

<style>
  p{max-width:65ch;margin:0}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
</style>
