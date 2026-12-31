<!-- What a check or a run did not go through: the end of a long list, things a fact is not known about, and how much a model was asked. -->
<script lang="ts">
  import Dot from "./Dot.svelte";

  let { of }: { of: { cut?: string[]; not_known?: string[]; questions?: string } } = $props();
</script>

{#each of.cut || [] as c, i (i)}<p class="problem"><Dot state="warn" />{c}</p>{/each}
{#each of.not_known || [] as c, i (i)}<p>{c}</p>{/each}
{#if of.questions}<p class="quiet">{of.questions}</p>{/if}
