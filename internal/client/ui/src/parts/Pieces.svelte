<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  import { t } from "../lib/i18n";
  /**
   * The mark in pieces: one for each answer of the first start. A piece is an outline until its
   * question comes, lifts while something is looked at, and is solid once answered. join brings
   * them together, and fly takes the whole mark to its place in the menu.
   */
  export interface Piece {
    look: "dim" | "now" | "run" | "set" | "blue";
    title: string;
    line: string;
  }
  let { pieces, join = false, fly = false }: { pieces: [Piece, Piece, Piece]; join?: boolean; fly?: boolean } = $props();
</script>

<aside class={{ join, fly }} aria-label={t("What is set up so far")}>
  <div class="box">
    <svg viewBox="0 0 480 600" aria-hidden="true">
      <path class="axis dots" d="M67 214V297M201 214V365M134 253V438" />
      <path class="axis" d="M209 173H252M112 322H252M246 390H252M179 463H252" />
      <g class="mark">
        <g class={["piece", "third", pieces[2].look]}><g class="lift"><path class="l" d="M100 186.4L70.4 169.3L70.4 181L100 198.1Z" /><path class="r" d="M129.6 169.3L100 186.4L100 198.1L129.6 181Z" /><path d="M100 152.2L129.6 169.3L100 186.4L70.4 169.3Z" /></g></g>
        <g class={["piece", "first", pieces[0].look]}><g class="lift"><path class="l" d="M48.6 155.8L18.9 138.7L18.9 150.4L48.6 167.5Z" /><path class="r" d="M78.2 138.7L48.6 155.8L48.6 167.5L78.2 150.4Z" /><path d="M48.6 121.6L78.2 138.7L48.6 155.8L18.9 138.7Z" /></g></g>
        <g class={["piece", "second", pieces[1].look]}><g class="lift"><path class="l" d="M151.4 155.8L121.8 138.7L121.8 150.4L151.4 167.5Z" /><path class="r" d="M181.1 138.7L151.4 155.8L151.4 167.5L181.1 150.4Z" /><path d="M151.4 121.6L181.1 138.7L151.4 155.8L121.8 138.7Z" /></g></g>
        <g class="piece"><path class="l" d="M22.1 64L100 109L100 123.4L22.1 78.4ZM100 43.8L131.2 61.8L131.2 76.2L100 58.1Z" /><path class="r" d="M100 109L152.6 78.6L152.6 93L100 123.4ZM64.9 64L100 43.8L100 58.1L64.9 78.4ZM131.2 61.8L152.6 49.4L152.6 63.8L131.2 76.2Z" /><path class="l" d="M100 73L84.4 64L84.4 78.4L100 87.4Z" /><path class="r" d="M115.6 64L100 73L100 87.4L115.6 78.4Z" /><path d="M100 55L115.6 64L100 73L84.4 64Z" /><path d="M152.6 49.4L100 19L22.1 64L100 109L152.6 78.6L131.2 66.2L100 84.2L64.9 64L100 43.8L131.2 61.8Z" /></g>
      </g>
    </svg>
    <div class="label at0 on"><span class="name">{"incentru"}</span><span class="line">{t("on this computer")}</span></div>
    {#each pieces as p, i (i)}
      <div class={["label", `at${i + 1}`, p.look !== "dim" && "on"]}><span class="name">{p.title}</span><span class="line">{p.line}</span></div>
    {/each}
  </div>
</aside>

<style>
  aside{flex:0 0 480px;display:flex;align-items:center;justify-content:center;overflow:hidden;border-left:1px solid var(--ln);background:var(--pane)}
  .box{position:relative;flex:none;width:480px;height:600px}
  svg{position:absolute;inset:0;width:480px;height:600px;overflow:visible}
  .axis{fill:none;stroke:var(--ln2);stroke-width:1;transition:opacity .2s}
  .dots{stroke-dasharray:2 5;stroke-linecap:round}
  .mark{transform:translate(4px,90px) scale(1.3);transition:transform .42s cubic-bezier(.5,0,.2,1)}
  .piece{--top:var(--mark-t);--left:var(--mark-l);--right:var(--mark-r);--edge:transparent;transition:transform .36s cubic-bezier(.35,1.25,.45,1)}
  .piece path{fill:var(--top);stroke:var(--edge);stroke-width:.8;stroke-linejoin:round;transition:fill .3s,stroke .3s}
  .piece .l{fill:var(--left)}
  .piece .r{fill:var(--right)}
  .first{transform:translate(0,40px)}
  .second{transform:translate(0,92px)}
  .third{transform:translate(0,118px)}
  .dim{--top:transparent;--left:transparent;--right:transparent;--edge:var(--ln2)}
  .now{--top:var(--sel);--left:var(--sel);--right:var(--sel);--edge:var(--ac)}
  .run,.blue{--top:var(--run-t);--left:var(--run-l);--right:var(--run-r)}
  .run .lift{animation:ic-lift .5s cubic-bezier(.4,0,.4,1) infinite alternate}
  .set .lift,.blue .lift{animation:ic-set .42s cubic-bezier(.3,1.5,.5,1) both}
  .label{position:absolute;left:262px;right:20px;display:flex;flex-direction:column;transform:translateY(-10px);transition:opacity .2s;overflow-wrap:anywhere}
  .name{color:var(--t3);font-weight:500;transition:color .2s}
  .on .name{color:var(--t1)}
  .line{color:var(--t3);font-size:var(--f-2)}
  .at0{top:173px}
  .at1{top:322px}
  .at2{top:390px}
  .at3{top:463px}
  .join{flex-basis:100%;border-color:transparent;background:var(--bg)}
  .join .mark{transform:translate(90px,136px) scale(1.5)}
  .join .first,.join .second,.join .third{transform:none}
  .join .second{transition-delay:.03s}
  .join .third{transition-delay:.06s}
  .join .axis,.join .label{opacity:0}
  .box{transition:transform .42s cubic-bezier(.55,0,.15,1)}
  .fly .box{transform:translate(calc(27px - 50vw),calc(27px - 50vh)) scale(.0806)}
  @media (max-width:1140px){
    aside{flex-basis:392px}
    .box{margin-left:-20px;margin-right:-68px}
    .label{right:88px}
    .join .box{margin:0}
  }
  @media (max-width:1000px){aside{display:none}}
  @media (prefers-reduced-motion:reduce){.run .lift,.set .lift,.blue .lift{animation:none}.mark,.piece,.box{transition:none}}
</style>
