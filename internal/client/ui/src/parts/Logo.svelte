<!--
  Copyright 2026 The InCentru owners
  SPDX-License-Identifier: Apache-2.0
-->
<script lang="ts">
  let { size = 36 }: { size?: number } = $props();
</script>

<svg width={size} height={size} viewBox="9 18 182 182" aria-hidden="true"><g class="left"><path d="M48.6 155.8L18.9 138.7L18.9 150.4L48.6 167.5Z" /><path d="M151.4 155.8L121.8 138.7L121.8 150.4L151.4 167.5Z" /><path d="M22.1 64L100 109L100 123.4L22.1 78.4ZM100 43.8L131.2 61.8L131.2 76.2L100 58.1Z" /><path d="M100 73L84.4 64L84.4 78.4L100 87.4Z" /></g><g class="right"><path d="M78.2 138.7L48.6 155.8L48.6 167.5L78.2 150.4Z" /><path d="M181.1 138.7L151.4 155.8L151.4 167.5L181.1 150.4Z" /><path d="M100 109L152.6 78.6L152.6 93L100 123.4ZM64.9 64L100 43.8L100 58.1L64.9 78.4ZM131.2 61.8L152.6 49.4L152.6 63.8L131.2 76.2Z" /><path d="M115.6 64L100 73L100 87.4L115.6 78.4Z" /></g><path d="M100 186.4L70.4 169.3L70.4 181L100 198.1Z" fill="#3168D8" /><path d="M129.6 169.3L100 186.4L100 198.1L129.6 181Z" fill="#1F4594" /><path d="M100 152.2L129.6 169.3L100 186.4L70.4 169.3Z" fill="#4C8DFF" /><g class="top"><path d="M48.6 121.6L78.2 138.7L48.6 155.8L18.9 138.7Z" /><path d="M151.4 121.6L181.1 138.7L151.4 155.8L121.8 138.7Z" /><path d="M100 55L115.6 64L100 73L84.4 64Z" /><path d="M152.6 49.4L100 19L22.1 64L100 109L152.6 78.6L131.2 66.2L100 84.2L64.9 64L100 43.8L131.2 61.8Z" /></g></svg>

<style>
  .top{fill:var(--cube-top)}
  .left{fill:var(--cube-left)}
  .right{fill:var(--cube-right)}
</style>
