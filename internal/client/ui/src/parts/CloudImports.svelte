<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { onMount } from "svelte";
  import { get, post } from "../lib/api";
  import Seg from "./Seg.svelte";
  import { t } from "../lib/i18n";
  import { refreshOverview } from "../lib/store.svelte";
  import Button from "./Button.svelte";
  import ErrorBox from "./ErrorBox.svelte";
  import Wait from "./Wait.svelte";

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
    <Wait what={t("Reading what your organisation shares")} />
  {:else if saved}
    <p role="status">{t("Chosen. They are sent when this computer next connects to your organisation; the Systems page shows how each one stands.")}</p>
  {:else if !picks.length}
    <p class="quiet">{t("Your systems appear here once you have joined.")}</p>
  {:else}
    <ul class="lines">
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
          <Seg label={p.c.name} value={p.bring ? "bring" : "keep"} options={[{ value: "bring", label: t("Bring it") }, { value: "keep", label: t("Keep here") }]} onpick={(v) => (p.bring = v === "bring")} />
        </li>
      {/each}
    </ul>
    <p class="quiet">{t("Administrators can replace personal credentials with a service account.")}</p>
    <div><Button kind="primary" onclick={save} disabled={busy}>{t("Save choices")}</Button></div>
  {/if}
  {#if error}<ErrorBox text={error} />{/if}
</div>

<style>
  .imports{display:flex;flex-direction:column;gap:9px;align-items:flex-start}
  p{max-width:75ch}
  .bad{color:var(--ba)}
  ul{width:100%}
  .about{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;overflow-wrap:anywhere}
  .check{display:inline-flex;align-items:center;gap:7px;min-height:var(--ctl-s)}
</style>
