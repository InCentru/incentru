<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount, tick } from "svelte";
  import { api, apiText, get, post, put } from "../lib/api";
  import { N_, t, tn, locale } from "../lib/i18n";
  import { app, clearCache, refreshOverview, toast } from "../lib/store.svelte";
  import { onServer } from "../lib/target.svelte";
  import type { ImportedRoutine } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import HereOnly from "../parts/HereOnly.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import ToSettings from "../parts/ToSettings.svelte";

  interface Part { size: number; count: number }
  interface View {
    state_dir: string;
    total: number;
    systems: Part;
    sessions: Part & { keep_hours: number; max_keep_hours: number };
    approvals: Part & { pending: number; expiry_minutes: number };
    activity: Part & { since?: string; max_size: number };
    refusals: Part;
    history: Part & { shown: boolean; keep_days: number; max_mb: number };
    downloads: Part;
    other: Part;
    enrolled: boolean;
    system_service: boolean;
  }
  interface Preview {
    created: string;
    systems_added?: string[] | null;
    systems_kept?: string[] | null;
    tasks_added?: string[] | null;
    tasks_kept?: string[] | null;
    routines_added?: ImportedRoutine[] | null;
    routines_kept?: string[] | null;
    settings?: boolean;
    integrations_added?: string[] | null;
    integrations_missing?: string[] | null;
  }

  const MIN_PASS = 12;
  const KEEP: [number, string][] = [[0, N_("Not kept")], [1, N_("1 hour")], [24, N_("1 day")], [168, N_("1 week")], [720, N_("30 days")]];

  let view = $state<View | null>(null);
  let error = $state("");
  let busy = $state("");

  async function load() {
    try {
      view = await get<View>("/api/data");
      error = "";
    } catch (e) {
      error = (e as Error).message;
    }
  }
  onMount(async () => {
    if (onServer()) return;
    await load();
    await tick();
    const at = { import: "import", save: "save", delete: "delete" }[app.route.arg as string];
    if (at) document.getElementById(at)?.scrollIntoView({ block: "start" });
  });

  /** Runs one action, showing its failure as a message. */
  async function run(name: string, fn: () => Promise<void>) {
    busy = name;
    try {
      await fn();
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = "";
    }
  }

  const date = (iso?: string) => {
    const d = new Date(iso || NaN);
    return isNaN(d.getTime()) ? "" : d.toLocaleDateString(locale(), { day: "numeric", month: "long", year: "numeric" });
  };

  /** Sizes in words. */
  function size(n: number): string {
    if (n >= 1 << 30) return t("{n} gigabytes", { n: (n / (1 << 30)).toFixed(1) });
    if (n >= 1 << 20) return t("{n} megabytes", { n: (n / (1 << 20)).toFixed(1) });
    if (n >= 1 << 10) return t("{n} kilobytes", { n: Math.round(n / (1 << 10)) });
    return n ? tn(n, "{n} byte", "{n} bytes") : t("nothing");
  }

  function save(text: string, name: string, type: string) {
    const url = URL.createObjectURL(new Blob([text], { type }));
    const a = document.createElement("a");
    a.href = url;
    a.download = name;
    document.body.append(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
  }

  const saveActivity = () => run("activity", async () => {
    save(await apiText("/api/data/activity"), "incentru-activity-" + new Date().toISOString().slice(0, 10) + ".log", "text/plain");
  });

  // What is kept.
  const keepOptions = $derived(view ? KEEP.filter(([h]) => h <= view!.sessions.max_keep_hours) : []);
  let days = $state(0);
  let megabytes = $state(1);
  $effect(() => {
    if (!view) return;
    days = view.history.keep_days;
    megabytes = view.history.max_mb;
  });

  const setKeep = (hours: number) => run("keep", async () => {
    await put("/api/reveal", { keep_hours: hours });
    const label = KEEP.find(([h]) => h === hours)?.[1];
    toast(hours ? t("AI sessions are kept for {time}", { time: (label ? t(label) : tn(hours, "{n} hour", "{n} hours")).toLowerCase() }) : t("AI sessions are no longer kept"));
    await load();
  });
  const deleteSessions = () => run("sessions", async () => {
    await api("DELETE", "/api/sessions");
    toast(t("AI sessions deleted"));
    await load();
  });
  const saveHistory = () => run("history", async () => {
    await put("/api/settings/history", { keep_days: Number(days), max_mb: Number(megabytes) });
    toast(t("Run history settings saved"));
    await load();
  });

  // Move to another computer.
  let pass = $state("");
  let again = $state("");
  let exportMsg = $state("");
  let exportError = $state("");
  const exportSetup = () => run("export", async () => {
    exportMsg = exportError = "";
    if (pass.length < MIN_PASS) { exportError = t("Use a passphrase of at least {n} characters.", { n: MIN_PASS }); return; }
    if (pass !== again) { exportError = t("The two passphrases are not the same."); return; }
    const f = await post<{ name: string; text: string }>("/api/data/export", { passphrase: pass });
    save(f.text, f.name, "application/json");
    pass = again = "";
    exportMsg = t("Saved as {name}. Copy it to the other computer, open incentru there and bring it in.", { name: f.name });
  });

  let files = $state<FileList | null>(null);
  let importPass = $state("");
  let importError = $state("");
  let importText = "";
  let previewed = $state<Preview | null>(null);
  let imported = $state(false);
  let routinesOn = $state(false);
  const check = () => run("check", async () => {
    importError = "";
    previewed = null;
    imported = routinesOn = false;
    const f = files?.[0];
    if (!f) { importError = t("Choose the setup file first."); return; }
    if (f.size > 4_000_000) { importError = t("That file is too large to be a setup file."); return; }
    importText = await f.text();
    try {
      previewed = await post<Preview>("/api/data/import", { file: importText, passphrase: importPass, preview: true });
    } catch (e) {
      importError = (e as Error).message;
    }
  });
  const bringIn = () => run("bring", async () => {
    previewed = await post<Preview>("/api/data/import", { file: importText, passphrase: importPass, preview: false, routines_on: routinesOn });
    imported = true;
    importPass = "";
    importText = "";
    refreshOverview().catch(() => {});
    await load();
  });

  // Delete everything.
  let understood = $state(false);
  let deleteError = $state("");
  const deleteAll = () => run("delete", async () => {
    deleteError = "";
    try {
      await post("/api/data/delete", { confirm: true });
    } catch (e) {
      deleteError = (e as Error).message;
      return;
    }
    clearCache();
    toast(t("Everything incentru kept here is deleted"));
    await refreshOverview();
    location.hash = "#start";
  });
</script>

<ToSettings />
<PageHeader title={t("Your data")} line={t("What incentru keeps on this computer, and how to move it or delete it.")} />

{#if onServer()}
  <HereOnly />
{:else if error}
  <ErrorBox text={error} />
{:else if !view}
  <p class="quiet">{t("Loading…")}</p>
{:else}
  {@const v = view}
  <section class="panel" aria-labelledby="kept">
    <div class="head"><h2 id="kept">{t("What’s kept here")}</h2><span class="quiet">{t("{size} in all", { size: size(v.total) })}</span></div>
    <p class="quiet">{t("Everything stays on this computer.")}</p>

    <div class="part">
      <div class="what"><strong>{t("Your systems and settings")}</strong>
        <span class="quiet">{tn(v.systems.count, "{n} system, with their passwords locked with a key that never leaves this computer. Kept until you remove them.", "{n} systems, with their passwords locked with a key that never leaves this computer. Kept until you remove them.")}</span></div>
      <span class="size">{size(v.systems.size)}</span>
    </div>

    <div class="part">
      <div class="what"><strong>{t("AI sessions")}</strong>
        <span class="quiet">{t("What your AI tool saw, so you can read its answers with the names and values filled in.")} {v.sessions.count ? tn(v.sessions.count, "{n} session kept now.", "{n} sessions kept now.") : t("None kept now.")}</span>
        <div class="buttons">
          <label>{t("Keep for")}
            <select class="in" disabled={!!busy} value={String(v.sessions.keep_hours)} onchange={(e) => setKeep(Number(e.currentTarget.value))}>
              {#if !KEEP.some(([h]) => h === v.sessions.keep_hours)}<option value={String(v.sessions.keep_hours)}>{tn(v.sessions.keep_hours, "{n} hour", "{n} hours")}</option>{/if}
              {#each keepOptions as [h, label]}<option value={String(h)}>{t(label)}</option>{/each}
            </select>
          </label>
          <Button disabled={!!busy || !v.sessions.count} onclick={deleteSessions}>{t("Delete them now")}</Button>
        </div>
      </div>
      <span class="size">{size(v.sessions.size)}</span>
    </div>

    <div class="part">
      <div class="what"><strong>{t("Changes to approve")}</strong>
        <span class="quiet">{t("Changes your AI tool or a routine asked for. Each one waits {minutes} for you; decided ones are kept a day.", { minutes: tn(v.approvals.expiry_minutes, "{n} minute", "{n} minutes") })}
          {v.approvals.pending ? tn(v.approvals.pending, "{n} change waiting now.", "{n} changes waiting now.") : ""}</span></div>
      <span class="size">{size(v.approvals.size)}</span>
    </div>

    <div class="part">
      <div class="what"><strong>{t("Activity record")}</strong>
        <span class="quiet">{t("Each request made here by you, a routine or your AI tool, never the values.")}
          {v.activity.count ? (v.activity.since ? tn(v.activity.count, "{n} entry since {date}.", "{n} entries since {date}.", { date: date(v.activity.since) }) : tn(v.activity.count, "{n} entry.", "{n} entries.")) : ""}
          {t("It keeps the latest {size} and can't be shortened or edited, so you can always check what happened.", { size: size(v.activity.max_size) })}</span>
        <div class="buttons"><Button disabled={!!busy || !v.activity.count} onclick={saveActivity}>{t("Save a copy")}</Button></div>
      </div>
      <span class="size">{size(v.activity.size)}</span>
    </div>

    <div class="part">
      <div class="what"><strong>{t("Refused by your safety rules")}</strong>
        <span class="quiet">{t("What your safety rules stopped, kept the same way as the activity record.")}</span></div>
      <span class="size">{size(v.refusals.size)}</span>
    </div>

    {#if v.history.shown}
      <div class="part">
        <div class="what"><strong>{t("Run history")}</strong>
          <span class="quiet">{t("What each task from your organisation did, locked with its key. 0 days keeps none.")}</span>
          <div class="buttons">
            <label>{t("Days")}<input class="in num" type="number" min="0" bind:value={days} aria-label={t("Days of run history")} /></label>
            <label>{t("At most, in MB")}<input class="in num" type="number" min="1" bind:value={megabytes} aria-label={t("Most megabytes of run history")} /></label>
            <Button disabled={!!busy} onclick={saveHistory}>{t("Save")}</Button>
          </div>
        </div>
        <span class="size">{size(v.history.size)}</span>
      </div>
    {/if}

    <div class="part">
      <div class="what"><strong>{t("Downloads")}</strong>
        <span class="quiet">{t("Updates and the list of integrations, kept so they aren't downloaded again.")}</span></div>
      <span class="size">{size(v.downloads.size)}</span>
    </div>
    {#if v.other.size}
      <div class="part">
        <div class="what"><strong>{t("Everything else")}</strong><span class="quiet">{t("Small files incentru needs to run.")}</span></div>
        <span class="size">{size(v.other.size)}</span>
      </div>
    {/if}
    <details><summary>{t("Details")}</summary><p class="quiet mono">{v.state_dir}</p></details>
  </section>

  <section class="panel" aria-labelledby="move">
    <h2 id="move">{t("Move to another computer")}</h2>

    <div class="block" id="save">
      <h3>{t("Save your setup to a file")}</h3>
      <p class="quiet">{t("The file holds your systems with their passwords, your privacy choices, your safety rules and the integrations you use. It doesn’t hold AI sessions, the activity record or approvals. Choose a passphrase to lock it.")}</p>
      <input class="in" type="password" autocomplete="new-password" aria-label={t("Passphrase")} placeholder={t("Passphrase")} bind:value={pass} />
      <input class="in" type="password" autocomplete="new-password" aria-label={t("The same passphrase again")} placeholder={t("The same passphrase again")} bind:value={again} />
      <p class="quiet">{t("Keep this passphrase: without it no one can open the file, not even you.")}</p>
      <div class="buttons"><Button kind="primary" size="large" disabled={!!busy} onclick={exportSetup}>{t("Save your setup")}</Button></div>
      {#if exportError}<ErrorBox text={exportError} />{/if}
      {#if exportMsg}<p role="status">{exportMsg}</p>{/if}
    </div>

    <div class="block" id="import">
      <h3>{t("Bring a setup in")}</h3>
      <p class="quiet">{t("Choose a setup file saved on another computer and type its passphrase. You see what changes before anything does.")}</p>
      <input type="file" accept=".incentru,application/json" aria-label={t("Setup file")} bind:files />
      <input class="in" type="password" autocomplete="new-password" aria-label={t("Passphrase")} placeholder={t("Passphrase")} bind:value={importPass} />
      <div class="buttons"><Button disabled={!!busy} onclick={check}>{t("Open the file")}</Button></div>
      {#if importError}<ErrorBox text={importError} />{/if}
      {#if previewed}
        {@const r = previewed}
        <div class="result" role="status">
          {#if date(r.created)}<p class="quiet">{t("Saved {date}.", { date: date(r.created) })}</p>{/if}
          {#each [[imported ? t("Added") : t("To add"), r.systems_added], [t("Already here, left as they are"), r.systems_kept], [imported ? t("Tasks added") : t("Tasks to add"), r.tasks_added], [t("Tasks already here, left as they are"), r.tasks_kept], [imported ? t("Routines added") : t("Routines to add"), (r.routines_added || []).map((x) => x.name)], [t("Routines already here, left as they are"), r.routines_kept], [imported ? t("Installed from the marketplace") : t("To install from the marketplace"), r.integrations_added]] as [title, list]}
            {#if list && list.length}<strong>{title}</strong><ul>{#each list as n}<li>{n}</li>{/each}</ul>{/if}
          {/each}
          {#if r.settings}<p>{imported ? t("Your privacy choices, safety rules and other settings were brought in too.") : t("Your privacy choices, safety rules and other settings come too, as this computer has no systems yet.")}</p>{/if}
          {#if r.integrations_missing?.length}<p>{t("Add {names} again.", { names: r.integrations_missing.join(", ") })} <a href="#connect">{t("Open Systems")}</a></p>{/if}
          {#if r.routines_added?.some((x) => x.was_on)}
            {#if !imported}
              <label class="check"><input type="checkbox" bind:checked={routinesOn} />{t("Turn its routines on here")}</label>
              <p class="quiet">{t("Leave this off if they still run on the other computer, so they don't run twice.")}</p>
            {:else if !routinesOn}
              <p>{t("Its routines are turned off here.")} <a href="#routines">{t("Open Routines")}</a></p>
            {/if}
          {/if}
          {#if imported}
            <p>{t("Done. Next:")} <a href="#ai-tools">{t("connect your AI tool")}</a></p>
          {:else}
            <div class="buttons"><Button kind="primary" size="large" disabled={!!busy} onclick={bringIn}>{t("Bring it in")}</Button></div>
          {/if}
        </div>
      {/if}
    </div>
  </section>

  <section class="panel danger" id="delete" aria-labelledby="del">
    <h2 id="del">{t("Delete everything")}</h2>
    <p class="quiet">{t("This deletes your systems and their passwords, your settings and safety rules, AI sessions, approvals, the activity record and everything else incentru keeps here. Your AI tools stay set up to use incentru, and this page stays open.")}</p>
    {#if v.enrolled}
      <p>{t("This computer is in an InCentru Cloud organisation, which keeps track of the activity record. Leave the organisation first, then come back here.")} <a href="#cloud">{t("Leave the organisation first")}</a></p>
    {:else if v.system_service}
      <p>{t("An administrator runs incentru on this computer for everyone, so only they can delete its data.")}</p>
    {:else}
      <p>{t("Before you do, save your setup above if you may want it again.")}</p>
      <div class="buttons"><Button disabled={!!busy || !v.activity.count} onclick={saveActivity}>{t("Save a copy of the activity record")}</Button></div>
      <label class="check"><input type="checkbox" bind:checked={understood} />{t("I understand this can’t be undone")}</label>
      <div class="buttons"><Button size="large" disabled={!!busy || !understood} onclick={deleteAll}>{t("Delete everything")}</Button></div>
      {#if deleteError}<ErrorBox text={deleteError} />{/if}
    {/if}
  </section>
{/if}

<style>
  .panel{display:flex;flex-direction:column;gap:16px;max-width:75ch;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .panel.danger{border-color:var(--bad)}
  h2{margin:0;font-size:20px}
  h3{margin:0;font-size:16px}
  .head{display:flex;align-items:baseline;justify-content:space-between;gap:12px}
  .part{display:flex;gap:16px;justify-content:space-between;padding-top:14px;border-top:1px solid var(--border)}
  .what{display:flex;flex-direction:column;gap:6px;min-width:0}
  .size{color:var(--text-2);white-space:nowrap}
  .block{display:flex;flex-direction:column;gap:12px}
  .block + .block{padding-top:16px;border-top:1px solid var(--border)}
  .quiet{margin:0;color:var(--text-2)}
  p{margin:0}
  .mono{font-family:var(--mono);overflow-wrap:anywhere}
  .buttons{display:flex;gap:12px;flex-wrap:wrap;align-items:center}
  label{display:inline-flex;align-items:center;gap:8px;color:var(--text-2);font-size:15px}
  .check{color:var(--text)}
  .in{min-height:44px;padding:0 12px;border:1px solid var(--border-strong);border-radius:10px;background:var(--surface-2);color:var(--text);font:inherit}
  .in.num{width:110px}
  ul{margin:0;padding-left:22px}
  a{color:var(--text)}
</style>
