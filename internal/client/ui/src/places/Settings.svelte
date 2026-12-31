<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import { get, put } from "../lib/api";
  import { languages, t } from "../lib/i18n";
  import { app, overview, refreshOverview, setPaused, toast } from "../lib/store.svelte";
  import { keysOf } from "../lib/shortcuts";
  import { keeps, manages, viewing } from "../lib/target.svelte";
  import { setTheme, theme, type Theme } from "../lib/theme.svelte";
  import { ask, install, update as shared } from "../lib/update.svelte";
  import type { ShortcutsView } from "../lib/types";
  import Button from "../parts/Button.svelte";
  import ErrorBox from "../parts/ErrorBox.svelte";
  import Icon from "../parts/Icon.svelte";
  import PageHeader from "../parts/PageHeader.svelte";
  import Switch from "../parts/Switch.svelte";
  import UpdateAll from "../parts/UpdateAll.svelte";
  import { lookForUpdates, updates } from "../lib/updateall.svelte";
  import { APP, settingsRows, type SettingsAnswers, type SettingsRow } from "./settings";
  import Wait from "../parts/Wait.svelte";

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
    if (!manages()) {
      const [me, s] = await Promise.all([quiet(get<{ language: string }>("/api/me")), keeps() ? quiet(get<ShortcutsView>("/api/machine/shortcuts")) : undefined]);
      language = me?.language || "";
      shortcuts = s;
      return;
    }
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
    if (app.route.arg === "update") void checkUpdate();
    else void lookForUpdates();
    if (m?.desktop) await followShortcuts();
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
      integrations: updates().offers.length,
      servers: viewing.servers.length,
      language: language ? names[language] : "",
      systemLanguage: names[languages.system()],
    }).map((g) => (manages() ? g : { ...g, rows: g.rows.filter((r) => APP.includes(r.key)) })).filter((g) => g.rows.length),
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
  let asked = $state(false);
  const update = $derived(asked ? shared.now : null);
  let updateBox = $state<HTMLElement>();

  async function checkUpdate() {
    asked = true;
    updateBox?.scrollIntoView({ block: "nearest" });
    await Promise.all([ask(), lookForUpdates(true)]);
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
          <Button kind="primary" onclick={install}>{t("Install the update")}</Button>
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
    {:else if update.state === "lost"}
      <ErrorBox text={t("incentru did not start again. Open it again from your apps.")} />
    {/if}
  </section>
{/if}

{#if asked || updates().run.state}
  {#if updates().problem}<p class="dim">{updates().problem}</p>{/if}
  <UpdateAll />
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
              <Icon name="chevron" />
            </a>
          {:else if row.key === "language"}
            <label class="row">
              <span class="words"><span class="name">{row.name}</span><span class="value">{t("Names and text from your systems stay as they are.")}</span></span>
              <select class="in" value={language} onchange={chooseLanguage}>
                <option value="">{t("Same as this computer ({language})", { language: names[languages.system()] })}</option>
                {#each Object.entries(names) as [code, name] (code)}<option value={code} lang={code}>{name}</option>{/each}
              </select>
            </label>
          {:else if row.key === "theme"}
            <label class="row">
              <span class="words"><span class="name">{row.name}</span><span class="value">{row.value}</span></span>
              <select class="in" value={theme.chosen} onchange={(e) => setTheme(e.currentTarget.value as Theme | "")}>
                <option value="">{t("Like this computer")}</option>
                <option value="dark">{t("Dark")}</option>
                <option value="light">{t("Light")}</option>
              </select>
            </label>
          {:else if row.keys}
            <div class="row">
              <span class="words">
                <span class="name">{row.name}</span>
                <span class="value" aria-live="polite">{changing === row.keys ? t("Hold two of the keys such as Ctrl, Alt and Shift, and press a letter or a digit.") : row.value}</span>
              </span>
              <button class="keys pickfile" onkeydown={changeKeys} onblur={() => (changing = "")} onclick={(e) => { changing = changing === row.keys ? "" : row.keys!; e.currentTarget.focus(); }}>{changing === row.keys ? t("Press the keys…") : t("Change the keys")}</button>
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

<Wait on={!machine && !error} what={t("Reading your settings")} />

<style>
  .keys{flex:none;border:0;color:var(--t1)}
  .groups{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(400px,100%),1fr));gap:24px 40px;align-items:start}
  section{display:flex;flex-direction:column;gap:4px}
  h2{color:var(--t3);font-size:var(--f-2);font-weight:400}
  .list{border-top:1px solid var(--ln)}
  .row{display:flex;align-items:center;gap:12px;min-height:var(--row);padding:6px 8px 6px 0;border-bottom:1px solid var(--ln);color:var(--t1);text-decoration:none;transition:background var(--fast)}
  a.row:hover{background:var(--hov)}
  a.row :global(svg){width:14px;height:14px;color:var(--t3)}
  .words{flex:1;min-width:0;display:flex;flex-direction:column}
  .name{font-weight:500}
  .value{font-size:var(--f-2);color:var(--t2)}
  select{width:auto;max-width:45%}
  .update{display:flex;flex-direction:column;align-items:flex-start;gap:7px;padding:12px 14px;border-radius:var(--r);background:var(--btn);animation:ic-in var(--in) var(--ease) both}
  .update h2{color:var(--t1);font-size:var(--f);font-weight:600}
  .dim{color:var(--t2)}
</style>
