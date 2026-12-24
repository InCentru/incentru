<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { post } from "../lib/api";
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { toast } from "../lib/store.svelte";
  import type { TaskPassword, TaskRun } from "../lib/types";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  /**
   * The first passwords a run made. They come from the Client once, when the person asks, and are
   * gone when this page closes.
   */
  let { run }: { run: Pick<TaskRun, "id" | "passwords"> } = $props();

  let made = $state.raw<TaskPassword[]>();
  let busy = $state(false);
  let error = $state("");

  async function show() {
    busy = true;
    error = "";
    try {
      made = await post<TaskPassword[]>(`/api/runs/${encodeURIComponent(run.id)}/passwords`);
    } catch (e) {
      error = (e as Error).message;
    } finally {
      busy = false;
    }
  }
  async function copy(p: TaskPassword) {
    const copied = await copyText(p.password);
    toast(copied ? t("Copied") : t("Select the text and copy it yourself."), !copied);
  }
</script>

<section class="made" aria-label={t("First passwords")}>
  <h3>{t("First passwords")}</h3>
  {#if error}<ErrorBox text={error} />{/if}
  {#if made?.length}
    <p class="quiet">{t("Give them in person or by phone. You won't see them again once you leave this page.")}</p>
    <ul>
      {#each made as p (p.system)}
        <li>
          <div class="what">
            <span class="system">{p.system}</span>
            <span class="login">{p.login}</span>
            <code>{p.password}</code>
            <span class="note">{p.change ? t("The system asks for a new one at the first sign-in.") : t("Ask them to choose their own after the first sign-in.")}</span>
          </div>
          <Button onclick={() => copy(p)}><span aria-hidden="true">{t("Copy")}</span><span class="only-read">{t("Copy the password for {system}", { system: p.system })}</span></Button>
        </li>
      {/each}
    </ul>
  {:else if made || run.passwords === "gone"}
    <p class="quiet">{t("incentru no longer has them. Set a new password in each system for the new person.")}</p>
  {:else if run.passwords === "shown"}
    <p class="quiet">{t("They were shown once and are not kept. If they are lost, set a new password.")}</p>
  {:else}
    <p class="quiet">{t("incentru made a password for each new account. It shows them once and does not keep them, so have a pen ready or the person on the phone.")}</p>
    <div class="buttons"><Button kind="primary" disabled={busy} onclick={show}>{t("Show the passwords")}</Button></div>
  {/if}
</section>

<style>
  .made{display:flex;flex-direction:column;gap:12px;padding:18px 20px;border:1px solid var(--border-strong);border-radius:14px}
  h3{font-size:17px;font-weight:600}
  ul{display:flex;flex-direction:column}
  li{display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px 20px;padding:14px 0;border-top:1px solid var(--border)}
  .what{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:4px;overflow-wrap:anywhere}
  .system{font-weight:600}
  .login,.note{color:var(--text-2);font-size:14px}
  code{font-family:var(--mono);font-size:20px;letter-spacing:.04em;user-select:all}
  .only-read{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}
</style>
