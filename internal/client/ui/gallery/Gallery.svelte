<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import Button from "../src/parts/Button.svelte";
  import Card from "../src/parts/Card.svelte";
  import Chip from "../src/parts/Chip.svelte";
  import Dot from "../src/parts/Dot.svelte";
  import Empty from "../src/parts/Empty.svelte";
  import ErrorBox from "../src/parts/ErrorBox.svelte";
  import IconBox from "../src/parts/IconBox.svelte";
  import Mark from "../src/parts/Mark.svelte";
  import PageHeader from "../src/parts/PageHeader.svelte";
  import SearchField from "../src/parts/SearchField.svelte";
  import Section from "../src/parts/Section.svelte";
  import Steps from "../src/parts/Steps.svelte";
  import Switch from "../src/parts/Switch.svelte";
  import Tile from "../src/parts/Tile.svelte";
  let chip = $state("all");
</script>

<main>
  <PageHeader title="Parts" line="Everything the screens are built from."><Button>A button here</Button></PageHeader>
  <SearchField onsearch={() => {}} />
  <Section id="buttons" title="Buttons">
    <div class="row">
      <Button kind="primary" size="large">Primary, large</Button><Button kind="primary">Primary</Button><Button>Secondary</Button>
      <Button kind="quiet">Quiet</Button><Button disabled>Turned off</Button>
    </div>
  </Section>
  <Section id="chips" title="Chips and switches">
    <div class="row">
      {#each ["all", "people", "orders"] as c (c)}<Chip label={c} on={chip === c} onclick={() => (chip = c)} />{/each}
      <Switch label="First" on /><Switch label="Second" /><Switch label="Third" disabled />
    </div>
  </Section>
  <Section id="steps" title="Steps"><Steps steps={["What you look after", "Sign in", "Your AI tool"]} now={1} /></Section>
  <Section id="cards" title="Cards and tiles" more={{ label: "All of them", href: "#" }}>
    <Card title="The shop stopped answering">
      {#snippet dot()}<Dot state="bad" size={12} />{/snippet}
      Since yesterday at 17:40.
      {#snippet buttons()}<Button kind="primary">Try again</Button><Button>Change the address</Button>{/snippet}
    </Card>
    <div class="tiles">
      <Tile href="#" title="Find a person or thing">{#snippet picture()}<IconBox name="find" />{/snippet}{#snippet line()}In all your systems at once{/snippet}</Tile>
      <Tile href="#" small title="Example Desk">{#snippet picture()}<Mark label="example desk" />{/snippet}{#snippet line()}<Dot state="ok" />Working · 214 people{/snippet}</Tile>
    </div>
  </Section>
  <Section id="rest" title="Nothing yet, and errors">
    <Empty icon="task" title="Nothing here yet">What will be here, and the way to get it.{#snippet buttons()}<Button kind="primary">Add one</Button>{/snippet}</Empty>
    <ErrorBox text="Something went wrong. Try again." />
  </Section>
</main>

<style>
  main{display:flex;flex-direction:column;gap:32px;max-width:1100px;margin:0 auto;padding:40px 48px}
  .row{display:flex;flex-wrap:wrap;align-items:center;gap:12px}
  .tiles{display:grid;grid-template-columns:repeat(auto-fill,minmax(300px,1fr));gap:12px}
</style>
