<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  import type { Pointing } from "../lib/types";
  import Rows from "./Rows.svelte";
  import Section from "./Section.svelte";
  /** The things that point at the person or thing shown, by system and kind. */
  let { things, links = false, onall }: {
    things: Pointing[];
    /** Says how each group points here, such as "Requester". */
    links?: boolean;
    onall: () => void;
  } = $props();
  // The same kind can point here in two ways: then only the way tells the two groups apart.
  const twice = (g: Pointing) => things.filter((o) => o.system === g.system && o.kind === g.kind).length > 1;
</script>

{#each things as group, i (`${group.system}/${group.kind}/${group.link}`)}
  <Section id={`points-${i}`} title={t("{label} in {system}", { label: group.label, system: group.system })}
    note={links || twice(group) ? group.link : undefined}>
    <Rows items={group.items} count={group.count} {onall} />
  </Section>
{/each}
