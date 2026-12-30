<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { groupsOf, type Source } from "../lib/edit";
  import type { Editing } from "../lib/editing.svelte";
  import { stepName } from "../lib/editwords";
  import { t } from "../lib/i18n";

  /** A choice of the values a step can use, by where they are from. */
  let { e, all: given, whole = false, value, label, id, empty, extra, onpick }: {
    e: Editing;
    all: Source[];
    /** Also whole things that were looked up, not only their fields. */
    whole?: boolean;
    value: string;
    label: string;
    id?: string;
    /** What stands there while nothing is chosen. */
    empty?: string;
    /** More to choose, after the values. */
    extra?: { value: string; label: string }[];
    onpick: (path: string) => void;
  } = $props();

  const all = $derived(whole ? given : given.filter((s) => !s.field.whole));
  const gone = $derived(!!value && !all.some((s) => s.path === value) && !extra?.some((x) => x.value === value));
</script>

<select class="in" {id} aria-label={id ? undefined : label} {value} onchange={(ev) => { const to = ev.currentTarget.value; if (!value) ev.currentTarget.value = ""; onpick(to); }}>
  {#if !value || gone}<option {value}>{gone ? value.split(".").slice(value.startsWith("steps.") ? 2 : 1).join(".") : empty || t("Choose…")}</option>{/if}
  {#each groupsOf(all) as g (g.from)}
    <optgroup label={g.from === "" ? t("From each one") : g.from === "?" ? t("Your answers") : t("From “{step}”", { step: stepName(e, g.from) })}>
      {#each g.list as s (s.path)}<option value={s.path}>{s.label}{s.field.hidden ? " · " + t("hidden from AI tools") : ""}</option>{/each}
    </optgroup>
  {/each}
  {#each extra || [] as x (x.value)}<option value={x.value}>{x.label}</option>{/each}
</select>
