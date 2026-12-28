<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { N_, t, tn } from "../lib/i18n";
  import type { FieldSuggestion, SessionField, SessionFields, SystemFields } from "../lib/sessions";
  import { toast } from "../lib/store.svelte";
  import Button from "./Button.svelte";

  /**
   * What an AI session got of each field of each system, with corrections worth a look and a way
   * to change any field for the AI's next call. It shows nothing for a session that kept no
   * field counts.
   */
  let { id }: { id: string } = $props();

  const NOW: Record<string, string> = {
    shared: N_("Shared"),
    hidden: N_("Hidden"),
    hints: N_("Hidden, with hints"),
    "names-hidden": N_("Shared with names hidden"),
    summary: N_("A short summary"),
    never: N_("Never sent"),
  };

  // svelte-ignore state_referenced_locally
  const path = `/api/sessions/${encodeURIComponent(id)}/fields`;
  let v = $state.raw<SessionFields>();
  let saved = $state.raw<{ connection: string; field: string }>();
  let later = $state.raw(new Set<string>());
  let opened = $state.raw(new Set<string>());
  let menu = $state.raw<{ key: string; step: 1 | 2; doWhat?: "hide" | "share" }>();
  let box = $state(false);

  async function load() {
    try {
      v = await get<SessionFields>(path);
    } catch {
      v = undefined;
    }
  }
  onMount(load);

  const counts = (f: { shown: number; names_hidden: number; summarised: number; hidden: number; left_out: number }) =>
    [
      f.shown && t("{n} shared", { n: f.shown }),
      f.names_hidden && t("{n} shared with names hidden", { n: f.names_hidden }),
      f.summarised && t("{n} as a short summary", { n: f.summarised }),
      f.hidden && t("{n} hidden", { n: f.hidden }),
      f.left_out && t("{n} never sent", { n: f.left_out }),
    ]
      .filter(Boolean)
      .join(", ");

  const sum = (sys: SystemFields) => {
    const o = { shown: 0, names_hidden: 0, summarised: 0, hidden: 0, left_out: 0 };
    for (const f of sys.fields) for (const k of Object.keys(o) as (keyof typeof o)[]) o[k] += f[k];
    return o;
  };

  const looks = $derived((v?.suggestions || []).filter((s) => !later.has(s.connection + "\u0000" + s.field)));
  $effect(() => {
    if (looks.length || saved) box = true;
  });

  async function apply(body: { connection: string; field: string; do: string; everywhere?: boolean }) {
    try {
      await post("/api/masking/field", body);
    } catch (e) {
      toast((e as Error).message, true);
      return;
    }
    saved = { connection: body.everywhere ? "" : body.connection, field: body.field };
    menu = undefined;
    const sys = v?.systems.find((x) => x.connection === body.connection);
    if (sys) opened = new Set(opened).add(sys.connection);
    await load();
  }
  const suggest = (s: FieldSuggestion) => apply({ connection: s.connection, field: s.field, do: s.do });
  async function decline(s: FieldSuggestion) {
    if (s.do === "hide") return notNow(s);
    try {
      await post("/api/suggestions", { connection: s.connection, field: s.field, answer: "no" });
      notNow(s);
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  const notNow = (s: FieldSuggestion) => (later = new Set(later).add(s.connection + "\u0000" + s.field));
  const isSaved = (sys: SystemFields, f: SessionField) => !!saved && saved.field === f.field && (!saved.connection || saved.connection === sys.connection);
  const toggle = (sys: string, on: boolean) => {
    const n = new Set(opened);
    if (on) n.add(sys);
    else n.delete(sys);
    opened = n;
  };
  const hideWords = () => t("Always hide this");
  const shareWords = () => t("Fine to share");
</script>

{#if v && v.systems.length}
  {@const total = v.shown + v.hidden + v.left_out}
  <details class="seen" bind:open={box}>
    <summary>
      <span class="title">{t("What your AI saw")}</span>
      <span class="line">
        {t("Your AI saw {details} from {systems}.", { details: tn(total, "{n} detail", "{n} details"), systems: tn(v.systems.length, "{n} system", "{n} systems") })}
        {t("{hidden} hidden and {never} never sent.", { hidden: v.hidden, never: v.left_out })}
      </span>
    </summary>
    <div class="inner">
      {#if looks.length}
        <div class="stack">
          <h3>{t("Worth a look")}</h3>
          {#each looks as s (s.connection + s.field)}
            <div class="item">
              <div class="what">
                <span><span class="mono">{s.field}</span> <span class="quiet">{t("on {system}", { system: s.system })}</span></span>
                <span class="quiet small">{s.why}</span>
              </div>
              <Button onclick={() => suggest(s)}>{s.do === "hide" ? hideWords() : shareWords()}</Button>
              <Button kind="quiet" onclick={() => decline(s)}>{s.do === "hide" ? t("Not now") : t("No thanks")}</Button>
            </div>
          {/each}
        </div>
      {/if}

      {#each v.systems as sys (sys.connection)}
        <details class="sys" open={opened.has(sys.connection) || sys.fields.some((f) => isSaved(sys, f))} ontoggle={(e) => toggle(sys.connection, e.currentTarget.open)}>
          <summary>
            <span class="name">{sys.name}</span>
            <span class="quiet small">{tn(sys.fields.length, "{n} field", "{n} fields")} · {counts(sum(sys))}</span>
          </summary>
          {#each sys.fields as f (f.field)}
            {@const key = sys.connection + "\u0000" + f.field}
            <div class="field">
              <div class="item">
                <div class="what">
                  <span class="mono">{f.field}</span>
                  {#if f.description}<span class="quiet small">{f.description}</span>{/if}
                </div>
                <div class="what got">
                  <span>{t(NOW[f.now] || NOW.hidden!)}</span>
                  <span class="quiet small">{t("This session: {counts}", { counts: counts(f) })}</span>
                </div>
                <Button kind="quiet" onclick={() => (menu = menu?.key === key ? undefined : { key, step: 1 })}>{t("Change it")}</Button>
              </div>
              {#if menu?.key === key}
                <div class="menu">
                  {#if menu.step === 1}
                    {@const canShare = f.share.ok || f.share_everywhere.ok}
                    <div class="buttons">
                      <Button onclick={() => (menu = { key, step: 2, doWhat: "hide" })}>{hideWords()}</Button>
                      <Button disabled={!canShare} onclick={() => (menu = { key, step: 2, doWhat: "share" })}>{shareWords()}</Button>
                      <Button kind="quiet" onclick={() => (menu = undefined)}>{t("Cancel")}</Button>
                    </div>
                    {#if !canShare}<p class="quiet small">{f.share.why || f.share_everywhere.why}</p>{/if}
                  {:else}
                    {@const hide = menu.doWhat === "hide"}
                    {@const one = hide ? f.hide : f.share}
                    {@const every = hide ? f.hide_everywhere : f.share_everywhere}
                    <p class="small">{t("{choice}: where?", { choice: hide ? hideWords() : shareWords() })}</p>
                    <div class="buttons">
                      <Button disabled={!one.ok} onclick={() => apply({ connection: sys.connection, field: f.field, do: menu!.doWhat! })}>{t("Only on {system}", { system: sys.name })}</Button>
                      <Button disabled={!every.ok} onclick={() => apply({ connection: sys.connection, field: f.field, do: menu!.doWhat!, everywhere: true })}>{t("On every system")}</Button>
                      <Button kind="quiet" onclick={() => (menu = { key, step: 1 })}>{t("Back")}</Button>
                    </div>
                    {#if !one.ok}<p class="quiet small">{one.why}</p>{/if}
                    <p class="quiet small">{every.ok ? t("On every system replaces this field’s choices on each system.") : every.why}</p>
                  {/if}
                </div>
              {/if}
              {#if isSaved(sys, f)}
                <p class="small" role="status">
                  {t("Saved. Your AI gets this from its next call.")}
                  <a href={"#privacy" + (saved?.connection ? "/" + encodeURIComponent(saved.connection) : "")}>{t("See it in Privacy")}</a>
                </p>
              {/if}
            </div>
          {/each}
        </details>
      {/each}
      <p class="quiet small">{t("Hidden details reach your AI as stand-ins, such as [name 1], which only this computer can fill in. A change applies from your AI’s next call.")}</p>
    </div>
  </details>
{/if}

<style>
  .seen{border:1px solid var(--border);border-radius:14px;background:var(--surface)}
  .seen>summary{display:flex;flex-direction:column;gap:4px;padding:14px 18px;cursor:pointer}
  summary{list-style:none}
  summary::-webkit-details-marker{display:none}
  .title{font-size:18px;font-weight:600}
  .line{color:var(--text-2);font-size:15px}
  .inner{display:flex;flex-direction:column;gap:16px;padding:0 18px 18px}
  .stack{display:flex;flex-direction:column;gap:10px}
  h3{font-size:15px;font-weight:600}
  .item{display:flex;flex-wrap:wrap;align-items:center;gap:8px 14px}
  .what{display:flex;flex-direction:column;gap:2px;flex:1 1 200px;min-width:0}
  .got{flex:1 1 180px}
  .small{font-size:14px}
  .sys{border-top:1px solid var(--border);padding-top:10px}
  .sys>summary{display:flex;flex-wrap:wrap;align-items:baseline;gap:4px 12px;min-height:40px;cursor:pointer}
  .name{font-weight:600}
  .field{display:flex;flex-direction:column;gap:8px;padding:8px 0;border-top:1px solid var(--border)}
  .menu{display:flex;flex-direction:column;gap:8px;padding:10px 12px;border-radius:10px;background:var(--surface-2)}
  .buttons{display:flex;flex-wrap:wrap;gap:8px}
  .seen :global(.button){min-height:40px;padding:4px 14px;font-size:15px}
</style>
