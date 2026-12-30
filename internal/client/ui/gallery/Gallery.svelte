<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import Button from "../src/parts/Button.svelte";
  import Card from "../src/parts/Card.svelte";
  import Chip from "../src/parts/Chip.svelte";
  import Count from "../src/parts/Count.svelte";
  import Dialog from "../src/parts/Dialog.svelte";
  import Dot from "../src/parts/Dot.svelte";
  import Empty from "../src/parts/Empty.svelte";
  import ErrorBox from "../src/parts/ErrorBox.svelte";
  import IconBox from "../src/parts/IconBox.svelte";
  import Mark from "../src/parts/Mark.svelte";
  import Menu from "../src/parts/Menu.svelte";
  import PageHeader from "../src/parts/PageHeader.svelte";
  import SearchField from "../src/parts/SearchField.svelte";
  import Section from "../src/parts/Section.svelte";
  import Seg from "../src/parts/Seg.svelte";
  import Slab from "../src/parts/Slab.svelte";
  import Steps from "../src/parts/Steps.svelte";
  import Switch from "../src/parts/Switch.svelte";
  import Tile from "../src/parts/Tile.svelte";
  import Strip from "../src/parts/Strip.svelte";
  import Value from "../src/parts/Value.svelte";
  import { sure } from "../src/lib/sure.svelte";
  let chip = $state("all");
  let ai = $state(false);
  let n = $state(3);
  const people = [["Priya Nair", "[name 1]"], ["priya.nair@example.org", "[email 1]"], ["+40 721 555 014", "[phone 1]"]];
</script>

<main>
  <PageHeader title="Parts" line="Everything the screens are built from."><Button>A button here</Button></PageHeader>
  <SearchField onsearch={() => {}} />
  <Section id="buttons" title="Buttons">
    <div class="row">
      <Button kind="primary">Primary</Button><Button>Secondary</Button>
      <Button kind="quiet">Quiet</Button><Button disabled>Turned off</Button><Button size="small">Small</Button>
      <Menu label="More" items={[{ label: "Copy", run: () => {} }, { label: "Move", run: () => {}, disabled: true, note: "Nothing to move it to" }]} />
      <Button onclick={() => sure("Delete this? It can't be undone.", "Delete")}>Ask first</Button>
    </div>
  </Section>
  <Section id="chips" title="Chips and switches">
    <div class="row">
      {#each ["all", "people", "orders"] as c (c)}<Chip label={c} on={chip === c} onclick={() => (chip = c)} />{/each}
      <Seg label="Which" value={chip} options={["all", "people", "orders"].map((c) => ({ value: c, label: c }))} onpick={(c) => (chip = c)} />
      <Switch label="First" on /><Switch label="Second" /><Switch label="Third" disabled />
    </div>
  </Section>
  <Section id="steps" title="Steps"><Steps steps={["What you look after", "Sign in", "Your AI tool"]} now={1} /></Section>
  <Section id="signs" title="Signs">
    <div class="row">{#each ["dim", "run", "wait", "done"] as const as state (state)}<Slab {state} />{state}{/each}</div>
    <div class="row"><Count {n} /><Button size="small" onclick={() => n++}>One more</Button></div>
    <Strip>AI access is paused.{#snippet buttons()}<Button size="small">Resume</Button>{/snippet}</Strip>
  </Section>
  <Section id="values" title="A value and its stand-in">
    <Button onclick={() => (ai = !ai)}>{ai ? "Show the real values" : "Show what the AI saw"}</Button>
    <ul>{#each people as [real, standin], at (real)}<li><Value {real} standin={standin!} {ai} {at} /></li>{/each}</ul>
  </Section>
  <Section id="cards" title="Cards and tiles" more={{ label: "All of them", href: "#" }}>
    <Card title="The shop stopped answering">
      {#snippet dot()}<Dot state="bad" />{/snippet}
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
<Dialog />

<style>
  main{display:flex;flex-direction:column;gap:32px;max-width:1100px;margin:0 auto;padding:40px 48px}
  .row{display:flex;flex-wrap:wrap;align-items:center;gap:12px}
  .tiles{display:grid;grid-template-columns:repeat(auto-fill,minmax(300px,1fr));gap:12px}
</style>
