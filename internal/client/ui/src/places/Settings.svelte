<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { api, get, post, put } from "../lib/api";
  import { languages, t } from "../lib/i18n";
  import { app, overview, refreshOverview, setPaused, toast } from "../lib/store.svelte";
  import { keysOf } from "../lib/shortcuts";
  import { viewing } from "../lib/target.svelte";
  import type { ShortcutsView } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Switch from "../parts/Switch.svelte";
  import { settingsRows, type SettingsAnswers, type SettingsRow } from "./settings";

  interface Machine {
    version: string;
    background?: boolean;
    background_problem?: string;
    desktop?: boolean;
    platform?: string;
    update_check?: boolean;
  }
  interface Locks {
    locks: { name: string; value: string; fixed?: string }[];
    mine: Record<string, unknown> & { read_only?: boolean; approve_changes?: boolean };
  }

  let machine = $state<Machine>();
  let locks = $state<Locks>();
  let tools = $state<SettingsAnswers["tools"]>();
  let reach = $state<SettingsAnswers["reach"]>();
  let data = $state<SettingsAnswers["data"]>();
  let shortcuts = $state.raw<ShortcutsView>();
  let changing = $state<"" | "safe" | "back">("");
  let language = $state("");
  let error = $state("");
  let busy = $state("");

  const quiet = <T,>(p: Promise<T>) => p.catch(() => undefined);

  onMount(async () => {
    void refreshOverview().catch(() => undefined);
    const [m, l, mcp, rc, d, me] = await Promise.all([
      get<Machine>("/api/machine").catch((e: Error) => {
        error = e.message;
        return undefined;
      }),
      quiet(get<Locks>("/api/locks")),
      quiet(get<{ tools: { name: string; configured?: boolean }[] }>("/api/mcp")),
      quiet(get<NonNullable<SettingsAnswers["reach"]>>("/api/settings/reach")),
      quiet(get<{ total: number }>("/api/data")),
      quiet(get<{ language: string }>("/api/me")),
    ]);
    machine = m;
    locks = l;
    tools = mcp?.tools || (mcp ? [] : undefined);
    reach = rc;
    data = d;
    language = me?.language || "";
    if (m?.desktop) await followShortcuts();
    if (app.route.arg === "update") void checkUpdate();
  });

  const names = languages.names as Record<string, string>;
  const groups = $derived(
    settingsRows({
      overview: overview() as SettingsAnswers["overview"],
      tools,
      locks,
      reach,
      machine,
      shortcuts,
      data,
      servers: viewing.servers.length,
      language: language ? names[language] : "",
      systemLanguage: names[languages.system()],
    }),
  );

  async function flip(row: SettingsRow, on: boolean) {
    busy = row.key;
    try {
      if (row.key === "pause") await setPaused(on);
      else if (row.key === "approve_changes" || row.key === "read_only") {
        if (!locks) return;
        locks = await put<Locks>("/api/locks", { ...locks.mine, [row.key]: on });
        void refreshOverview().catch(() => undefined);
      } else if (row.key === "background") {
        const r = await put<{ background: boolean; message?: string; closing?: boolean }>("/api/machine/background", { on });
        if (machine) machine.background = r.background;
        if (r.message) toast(r.message);
        if (r.closing && on) setTimeout(() => location.reload(), 5000);
      } else if (row.key === "update-check") {
        machine = await put<Machine>("/api/machine/update-check", { on });
      } else if (row.key === "shortcuts" && shortcuts) {
        await saveShortcuts({ on, safe: shortcuts.safe, back: shortcuts.back });
      }
    } catch (e) {
      toast((e as Error).message, true);
    } finally {
      busy = "";
    }
  }

  // The app asks the computer for the keys within a few seconds, and the desktop may ask the person
  // first: the row follows what came of it.
  let following: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(following));

  async function followShortcuts(tries = 130) {
    clearTimeout(following);
    shortcuts = (await quiet(get<ShortcutsView>("/api/machine/shortcuts"))) ?? shortcuts;
    if (shortcuts?.on && !shortcuts.state && tries > 0) following = setTimeout(() => void followShortcuts(tries - 1), 1000);
  }

  async function saveShortcuts(s: { on: boolean; safe: string; back: string }) {
    shortcuts = await put<ShortcutsView>("/api/machine/shortcuts", s);
    void followShortcuts();
  }

  async function changeKeys(e: KeyboardEvent) {
    if (!changing || !shortcuts || e.key === "Tab") return;
    e.preventDefault();
    if (e.key === "Escape") {
      changing = "";
      return;
    }
    const keys = keysOf(e);
    if (!keys) return;
    const next = { on: shortcuts.on, safe: shortcuts.safe, back: shortcuts.back, [changing]: keys };
    changing = "";
    try {
      await saveShortcuts(next);
    } catch (err) {
      toast((err as Error).message, true);
    }
  }

  async function chooseLanguage(e: Event) {
    const sel = e.currentTarget as HTMLSelectElement;
    sel.disabled = true;
    try {
      await put("/api/settings/language", { language: sel.value });
      languages.keep(sel.value);
      location.reload();
    } catch (err) {
      sel.disabled = false;
      toast((err as Error).message, true);
    }
  }

  // Updates: checked only when asked, then installed with one button.
  interface UpdateCheck {
    newer: boolean;
    latest: string;
    current: string;
    how?: string;
    can_apply?: boolean;
  }
  let update = $state<{ state: "checking" | "found" | "installing" | "restarting" | "installed" | "failed"; check?: UpdateCheck; text?: string } | null>(null);
  let updateBox = $state<HTMLElement>();

  async function checkUpdate() {
    update = { state: "checking" };
    updateBox?.scrollIntoView({ block: "nearest" });
    try {
      update = { state: "found", check: await post<UpdateCheck>("/api/machine/check-update") };
    } catch (e) {
      update = { state: "failed", text: (e as Error).message };
    }
  }

  async function installUpdate() {
    update = { ...update, state: "installing" };
    let r: { version: string; restarting?: boolean; note?: string };
    try {
      r = await post("/api/machine/update");
    } catch (e) {
      update = { state: "failed", text: (e as Error).message };
      return;
    }
    if (!r.restarting) {
      update = { state: "installed", text: r.note };
      return;
    }
    update = { state: "restarting", text: r.note };
    for (let i = 0; i < 60; i++) {
      await new Promise((done) => setTimeout(done, 1000));
      try {
        const m = await api<Machine>("GET", "/api/machine");
        if (m.version === r.version) {
          location.reload();
          return;
        }
      } catch {
        /* incentru is restarting */
      }
    }
    update = { state: "failed", text: t("incentru did not start again. Open it again from your apps.") };
  }
</script>

<PageHeader title={t("Settings")} line={machine ? t("incentru {version} on this computer", { version: machine.version }) : undefined} />
{#if error}<ErrorBox text={error} />{/if}

{#if update}
  <section class="update" bind:this={updateBox} aria-live="polite">
    {#if update.state === "checking"}
      <p>{t("Checking for a newer version…")}</p>
    {:else if update.state === "found" && update.check}
      {#if update.check.newer}
        <h2>{t("A newer version is out: {version}", { version: update.check.latest })}</h2>
        {#if update.check.can_apply}
          <p>{t("It installs in a minute, and incentru starts again by itself.")}</p>
          <Button kind="primary" size="large" onclick={installUpdate}>{t("Install the update")}</Button>
        {:else if update.check.how}
          <p>{update.check.how}</p>
        {/if}
      {:else}
        <p>{t("You have the latest version.")}</p>
      {/if}
    {:else if update.state === "installing"}
      <p>{t("Downloading and checking the update…")}</p>
    {:else if update.state === "restarting"}
      <p>{t("Starting incentru again…")}</p>
    {:else if update.state === "installed"}
      <p>{t("The update is installed.")}</p>
      {#if update.text}<p class="dim">{update.text}</p>{/if}
    {:else if update.state === "failed"}
      <ErrorBox text={update.text || ""} />
    {/if}
  </section>
{/if}

<div class="groups">
  {#each groups as group (group.title)}
    <section aria-label={group.title}>
      <h2>{group.title}</h2>
      <div class="list">
        {#each group.rows as row (row.key)}
          {#if row.href}
            <a class="row" href={row.href} onclick={row.key === "update" ? (e) => { e.preventDefault(); history.replaceState(null, "", "#settings/update"); void checkUpdate(); } : undefined}>
              <span class="words"><span class="name">{row.name}</span>{#if row.value}<span class="value">{row.value}</span>{/if}</span>
              <Icon name="chevron" size={18} />
            </a>
          {:else if row.key === "language"}
            <label class="row">
              <span class="words"><span class="name">{row.name}</span><span class="value">{t("Names and text from your systems stay as they are.")}</span></span>
              <select value={language} onchange={chooseLanguage}>
                <option value="">{t("Same as this computer ({language})", { language: names[languages.system()] })}</option>
                {#each Object.entries(names) as [code, name] (code)}<option value={code} lang={code}>{name}</option>{/each}
              </select>
            </label>
          {:else if row.keys}
            <div class="row">
              <span class="words">
                <span class="name">{row.name}</span>
                <span class="value" aria-live="polite">{changing === row.keys ? t("Hold two of the keys such as Ctrl, Alt and Shift, and press a letter or a digit.") : row.value}</span>
              </span>
              <button class="keys" onkeydown={changeKeys} onblur={() => (changing = "")} onclick={(e) => { changing = changing === row.keys ? "" : row.keys!; e.currentTarget.focus(); }}>{changing === row.keys ? t("Press the keys…") : t("Change the keys")}</button>
            </div>
          {:else}
            <div class="row">
              <span class="words"><span class="name">{row.name}</span><span class="value">{row.fixed ? `${row.fixed}. ${row.value}` : row.value}</span></span>
              <Switch label={row.name} on={!!row.on} disabled={!!row.fixed || busy === row.key || (row.key !== "pause" && !locks && row.key !== "background" && row.key !== "update-check" && row.key !== "shortcuts")} onchange={(on) => flip(row, on)} />
            </div>
          {/if}
        {/each}
      </div>
    </section>
  {/each}
</div>

<style>
  .groups{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(440px,100%),1fr));gap:26px 20px;align-items:start}
  section{display:flex;flex-direction:column;gap:10px}
  h2{margin:0;font-size:15px;font-weight:600;color:var(--text-2);text-transform:uppercase;letter-spacing:.06em}
  .list{display:flex;flex-direction:column;border:1px solid var(--border);border-radius:16px;overflow:hidden}
  .row{display:flex;align-items:center;gap:16px;min-height:76px;padding:14px 20px;box-sizing:border-box;border-bottom:1px solid var(--border);background:var(--surface);color:var(--text);text-decoration:none}
  .row:last-child{border-bottom:0}
  a.row:hover{background:var(--tile-over)}
  a.row :global(svg){color:var(--text-2);flex:none}
  .words{flex:1;min-width:0;display:flex;flex-direction:column;gap:3px}
  .name{font-size:17px;font-weight:600}
  .value{font-size:14px;color:var(--text-2);line-height:1.4}
  .keys{flex:none;min-height:44px;padding:0 16px;border-radius:12px;border:1px solid var(--border-strong);background:var(--surface-2);color:var(--text);font:inherit;font-size:15px;cursor:pointer}
  select{max-width:45%;min-height:44px;padding:0 12px;border-radius:12px;border:1px solid var(--border-strong);background:var(--surface-2);color:var(--text);font:inherit;font-size:15px}
  .update{display:flex;flex-direction:column;align-items:flex-start;gap:12px;padding:20px 24px;border:1px solid var(--border);border-radius:16px;background:var(--surface)}
  .update h2{color:var(--text);text-transform:none;letter-spacing:0;font-size:19px}
  .update p{margin:0}
  .dim{color:var(--text-2)}
</style>
