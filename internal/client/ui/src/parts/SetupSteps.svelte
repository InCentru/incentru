<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { copyText } from "../lib/copies";
  import { t } from "../lib/i18n";
  import { parts } from "../lib/setupstep";
  import { canSignIn, makesPassword } from "../lib/signin";
  import type { ConnectorInfo } from "../lib/systemtypes";
  import Button from "./Button.svelte";
  /** The steps to take in the system before it can be added, in order. */
  let { connector }: { connector: ConnectorInfo } = $props();
  const steps = $derived(connector.setup ?? []);
  // With the button, the system makes the password and none of the steps are needed.
  const button = $derived(!!connector.sign_in && makesPassword(connector) && canSignIn(connector));

  let copied = $state("");
  async function copy(text: string) {
    if (await copyText(text)) {
      copied = text;
      setTimeout(() => (copied = ""), 1500);
    }
  }
</script>

{#if steps.length}
  <section>
    <h3>{button ? t("Only if you make the password yourself") : t("What to do in {system} first", { system: connector.name ?? connector.key })}</h3>
    <ol>
      {#each steps as step}
        <li>
          {#each parts(step) as p}{#if p.k === "text"}{p.text}{:else if p.k === "link"}<a href={p.text} target="_blank" rel="noopener noreferrer">{p.text}</a>{:else}<span class="copy"><code>{p.text}</code><Button onclick={() => copy(p.text)}>{copied === p.text ? t("Copied") : t("Copy")}</Button></span>{/if}{/each}
        </li>
      {/each}
    </ol>
  </section>
{/if}

<style>
  h3{margin:0 0 8px;font-size:16px;font-weight:600}
  ol{margin:0;padding-left:22px;list-style:decimal;display:grid;gap:6px;font-size:15px;line-height:1.5}
  li{min-width:0;overflow-wrap:anywhere}
  a{color:var(--text);text-underline-offset:3px}
  .copy{display:grid;gap:8px;justify-items:start;margin:8px 0 4px}
  code{box-sizing:border-box;width:100%;max-height:200px;overflow-y:auto;padding:10px 12px;border:1px solid var(--border);border-radius:10px;background:var(--surface-2);font-family:var(--mono);font-size:13.5px;overflow-wrap:anywhere}
</style>
