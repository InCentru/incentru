<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { t } from "../lib/i18n";
  import { refreshOverview, toast } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  /** The organisation's settings that stay folded away: workflows, trust, recovery and leaving. */
  let { enrolled, name, onleft }: { enrolled: boolean; name: string; onleft: () => void } = $props();

  interface Workflows { set: boolean; url?: string; default_url?: string; username?: string; problem?: string }
  let wf = $state<Workflows | null>(null);
  let wfUrl = $state("");
  let wfToken = $state("");
  let wfLoaded = $state(false);

  let fingerprint = $state("");
  let kit = $state("");
  let typed = $state("");
  let busy = $state("");
  let errors = $state<Record<string, string>>({});
  let done = $state<Record<string, string>>({});

  function drawWorkflows(w: Workflows, problem = "") {
    wf = { ...w, problem: w.problem || problem };
    wfUrl = w.url || w.default_url || "";
  }

  // The workflows fold opens at once and fills in when InCentru Cloud has answered.
  onMount(() => {
    get<Workflows>("/api/workflows").then((w) => drawWorkflows(w), (e) => drawWorkflows({ set: false }, (e as Error).message)).finally(() => (wfLoaded = true));
  });

  async function run(key: string, fn: () => Promise<void>) {
    busy = key;
    errors[key] = "";
    done[key] = "";
    try {
      await fn();
    } catch (e) {
      errors[key] = (e as Error).message;
    }
    busy = "";
  }

  const saveWorkflows = () => run("workflows", async () => {
    const secret = wfToken.trim();
    wfToken = "";
    drawWorkflows(await put<Workflows>("/api/workflows", { url: wfUrl.trim(), token: secret }));
    toast(t("The AI tool can run the organisation’s workflows"));
  });

  const removeWorkflows = () => run("workflows", async () => {
    await api("DELETE", "/api/workflows");
    drawWorkflows({ set: false, default_url: wf?.default_url });
  });

  const pin = () => run("trust", async () => {
    const r = await post<{ code: string }>("/api/trust", { fingerprint });
    done.trust = t("Pinned, code {code}. Compare it with the code an administrator sees in the console.", { code: r.code });
  });

  const restore = () => run("recover", async () => {
    const text = kit.trim();
    kit = "";
    if (!text) throw new Error(t("Type the recovery kit."));
    if (!/^[\x20-\x7e]+$/.test(text)) throw new Error(t("A recovery kit is one line of letters, digits and dashes."));
    const r = await post<{ key_id: string }>("/api/recover", { kit: btoa(text) });
    done.recover = t("Restored the organisation key: this computer holds it and InCentru Cloud has its copy. Key id {id}.", { id: r.key_id });
  });

  const leave = () => run("leave", async () => {
    await post("/api/leave", { confirm: typed.trim() });
    toast(t("This computer has left the organisation."));
    await refreshOverview();
    onleft();
  });
</script>

<details class="fold">
  <summary>{t("Workflows from your AI tool")}</summary>
  <div class="inner">
    {#if !wfLoaded}
      <p class="quiet" role="status">{t("Checking with InCentru Cloud…")}</p>
    {:else if wf}
      <p>{t("Lets the AI tool list and run the organisation’s workflows as you. Where the organisation encrypts what a run needs, it is encrypted before it leaves this computer, and results are opened here and hidden from the AI like any other answer.")}</p>
      {#if wf.set}
        {#if wf.username}<p>{t("Runs start as {name}.", { name: wf.username })}</p>{/if}
      {:else}
        <p class="quiet">{t("Not set: the AI tool sees only the systems on this computer.")}</p>
      {/if}
      {#if wf.problem}<p class="bad">{wf.problem}</p>{/if}
      <label class="field"><span>{t("InCentru Cloud")}</span>
        <input class="in mono" bind:value={wfUrl} autocomplete="off" spellcheck="false" placeholder={t("InCentru Cloud’s address")} /></label>
      <label class="field"><span>{t("API key")}</span>
        <input class="in mono" type="password" bind:value={wfToken} autocomplete="off" spellcheck="false" data-lpignore="true" data-1p-ignore="true"
          placeholder={wf.set ? t("Leave empty to keep the saved key") : "inc_pat_…"} />
        <span class="quiet">{t("Create one on the console’s API tokens page.")}</span></label>
      <div class="buttons">
        <Button onclick={saveWorkflows} disabled={!!busy}>{t("Save")}</Button>
        {#if wf.set}<Button kind="quiet" onclick={removeWorkflows} disabled={!!busy}>{t("Remove")}</Button>{/if}
      </div>
      {#if errors.workflows}<ErrorBox text={errors.workflows} />{/if}
    {/if}
  </div>
</details>

{#if enrolled}
  <details class="fold">
    <summary>{t("Pin the administrators’ keys")}</summary>
    <div class="inner">
      <p>{t("Until it is pinned, this computer can't share private data with any member's device. The fingerprint is in the console under Organisation → Security → Member approvals. A pin only moves forward.")}</p>
      <label class="field"><span>{t("Fingerprint")}</span>
        <input class="in" bind:value={fingerprint} autocomplete="off" spellcheck="false" placeholder={t("32 letters and digits")} />
        <span class="quiet">{t("incentru must be running in the background.")}</span></label>
      <div><Button onclick={pin} disabled={!!busy}>{t("Pin")}</Button></div>
      {#if done.trust}<p role="status">{done.trust}</p>{/if}
      {#if errors.trust}<ErrorBox text={errors.trust} />{/if}
    </div>
  </details>
{/if}

<details class="fold">
  <summary>{t("Restore the organisation key")}</summary>
  <div class="inner">
    <p>{t("Only when every computer that held the key is gone. Type the recovery kit here; it never goes to disk or to InCentru.")}</p>
    <label class="field"><span>{t("Recovery kit")}</span>
      <input class="in" type="text" name="recovery-kit" bind:value={kit} autocomplete="off" spellcheck="false" autocapitalize="off"
        data-lpignore="true" data-1p-ignore="true" placeholder={t("Type the recovery kit")} />
      <span class="quiet">{t("incentru must be running in the background.")}</span></label>
    <div><Button onclick={restore} disabled={!!busy}>{busy === "recover" ? t("Restoring…") : t("Restore")}</Button></div>
    {#if done.recover}<p role="status">{done.recover}</p>{/if}
    {#if errors.recover}<ErrorBox text={errors.recover} />{/if}
  </div>
</details>

{#if enrolled}
  <details class="fold">
    <summary>{t("Leave the organisation")}</summary>
    <div class="inner">
      <p>{t("Stops incentru up and deletes what joining wrote on this computer: its identity, the administrators’ keys, the organisation’s safety rules and privacy settings, and the encrypted run history. Your connections and settings stay, on this computer only.")}</p>
      <p>{t("The organisation still lists this computer until an administrator removes it. If no other machine holds the organisation’s key, keep its recovery kit: without it the key is lost.")}</p>
      <label class="field"><span>{t("Type {name} to confirm", { name })}</span>
        <input class="in" bind:value={typed} autocomplete="off" spellcheck="false" placeholder={name} /></label>
      <div><Button onclick={leave} disabled={typed.trim() !== name || !!busy}>{t("Leave the organisation")}</Button></div>
      {#if errors.leave}<ErrorBox text={errors.leave} />{/if}
    </div>
  </details>
{/if}

<style>
  .fold{max-width:760px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .fold > summary{cursor:pointer;padding:18px 24px;font-size:18px;font-weight:600}
  .inner{display:flex;flex-direction:column;align-items:flex-start;gap:16px;padding:0 24px 22px}
  .inner p{margin:0;max-width:65ch}
  .quiet{color:var(--text-2);font-size:15px}
  .bad{color:var(--bad)}
  .field{display:flex;flex-direction:column;gap:8px;width:100%;max-width:480px;font-weight:500}
  .field .quiet{font-weight:400}
  .buttons{display:flex;flex-wrap:wrap;gap:12px}
</style>
