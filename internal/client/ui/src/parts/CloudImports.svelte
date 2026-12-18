<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import { t } from "../lib/i18n";
  import { refreshOverview } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";

  interface Conn { name: string; connector: string; import?: string; import_problem?: string }
  /** Choosing which of this computer's systems the organisation's workflows may use. */
  let { importDefault, onsaved }: { importDefault: boolean; onsaved?: () => void } = $props();

  const OPEN = ["undecided", "declined", "refused"];
  let picks = $state<{ c: Conn; bring: boolean; personal: boolean }[]>([]);
  let loaded = $state(false);
  let saved = $state(false);
  let busy = $state(false);
  let error = $state("");

  onMount(async () => {
    try {
      const list = (await get<Conn[]>("/api/connections")) || [];
      picks = list.filter((c) => OPEN.includes(c.import || "")).map((c) => ({ c, bring: c.import === "undecided" ? importDefault : false, personal: true }));
    } catch (e) {
      error = (e as Error).message;
    }
    loaded = true;
  });

  async function save() {
    busy = true;
    error = "";
    try {
      await post("/api/imports", { choices: picks.map((p) => ({ name: p.c.name, import: p.bring, personal: p.personal })) });
      saved = true;
      onsaved?.();
      await refreshOverview();
    } catch (e) {
      error = (e as Error).message;
    }
    busy = false;
  }
</script>

<div class="imports">
  <h3>{t("Choose which systems to bring")}</h3>
  <p class="quiet">{t("Systems you bring can be used by your organisation’s workflows. Their passwords travel scrambled and InCentru never sees them. The rest stay on this computer only.")}</p>
  {#if !loaded}
    <p>{t("Loading…")}</p>
  {:else if saved}
    <p role="status">{t("Chosen. They are sent when this computer next connects to your organisation; the Systems page shows how each one stands.")}</p>
  {:else if !picks.length}
    <p class="quiet">{t("Your systems appear here once you have joined.")}</p>
  {:else}
    <ul>
      {#each picks as p (p.c.name)}
        <li>
          <div class="about">
            <strong>{p.c.name}</strong>
            {#if p.c.import === "refused"}
              <span class="bad">{t("Refused: {reason}", { reason: p.c.import_problem || "" })}</span>
            {:else}
              <span class="quiet">{p.c.connector}</span>
            {/if}
            {#if p.bring}
              <label class="check"><input type="checkbox" bind:checked={p.personal} />{t("Signs in with my own credentials")}</label>
            {/if}
          </div>
          <div class="seg" role="group" aria-label={p.c.name}>
            <button type="button" aria-pressed={p.bring} onclick={() => (p.bring = true)}>{t("Bring it")}</button>
            <button type="button" aria-pressed={!p.bring} onclick={() => (p.bring = false)}>{t("Keep here")}</button>
          </div>
        </li>
      {/each}
    </ul>
    <p class="quiet">{t("Administrators can replace personal credentials with a service account.")}</p>
    <div><Button kind="primary" onclick={save} disabled={busy}>{t("Save choices")}</Button></div>
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
</div>

<style>
  .imports{display:flex;flex-direction:column;gap:14px;align-items:flex-start}
  h3{font-size:18px;font-weight:600}
  p{margin:0;max-width:65ch}
  .quiet{color:var(--text-2);font-size:15px}
  .bad{color:var(--bad);font-size:15px}
  ul{width:100%;display:flex;flex-direction:column;border:1px solid var(--border);border-radius:12px}
  li{display:flex;flex-wrap:wrap;align-items:center;gap:12px 20px;padding:14px 18px}
  li + li{border-top:1px solid var(--border)}
  .about{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:4px;overflow-wrap:anywhere}
  .check{display:inline-flex;align-items:center;gap:8px;min-height:44px;font-size:15px}
  .check input{width:20px;height:20px}
  .seg{display:inline-flex;border:1px solid var(--border-strong);border-radius:12px;overflow:hidden}
  .seg button{min-height:44px;padding:0 18px;border:0;background:transparent;font:inherit;font-size:15px;cursor:pointer}
  .seg button[aria-pressed="true"]{background:var(--primary);color:var(--on-primary)}
</style>
