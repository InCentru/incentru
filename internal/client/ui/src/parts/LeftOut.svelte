<!-- What a check or a run did not go through: the end of a long list, and things a fact is not known about. -->
<script lang="ts">
  import Dot from "./Dot.svelte";

  let { of }: { of: { cut?: string[]; not_known?: string[] } } = $props();
</script>

{#each of.cut || [] as c, i (i)}<p class="problem"><Dot state="warn" />{c}</p>{/each}
{#each of.not_known || [] as c, i (i)}<p>{c}</p>{/each}
