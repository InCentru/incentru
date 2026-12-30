// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { svelte } from "@sveltejs/vite-plugin-svelte";
import { createHash } from "node:crypto";
import type { Plugin, ProxyOptions } from "vite";
import { defineConfig } from "vitest/config";

// `npm run dev` draws the page with changes shown at once. It asks a Client that runs on this
// computer for everything else; INCENTRU_CLIENT is its address.
const client: ProxyOptions = {
  target: process.env.INCENTRU_CLIENT || "http://127.0.0.1:7437",
  changeOrigin: true,
  // The Client refuses requests that come from another website's page.
  configure: (proxy) =>
    proxy.on("proxyReq", (req) => {
      req.removeHeader("origin");
      req.removeHeader("sec-fetch-site");
    }),
};

// The parts of the app have fixed names, so a window that was open while incentru was updated could
// get a part of another build, whose names for what it takes from app.js mean something else. Each
// part is therefore asked for with the mark of its build, a hash of all its files. build.txt holds
// the mark, and incentru answers 404 to any other. app.js itself is asked for without it, by the
// page and by the parts alike, so that there is only one.
const mark: Plugin = {
  name: "mark",
  apply: "build",
  enforce: "post",
  generateBundle(_, bundle) {
    const files = Object.values(bundle).sort((a, b) => (a.fileName < b.fileName ? -1 : 1));
    const hash = createHash("sha256");
    for (const f of files) hash.update(f.fileName + "\0").update(f.type === "chunk" ? f.code : f.source).update("\0");
    const mark = hash.digest("hex").slice(0, 16);
    for (const f of files) {
      if (f.type !== "chunk") continue;
      f.code = f.code.replace(/(["'`])\.\/([a-z0-9-]+\.js)\1/g, (all, quote, name) =>
        name === "app.js" || !bundle[name] ? all : `${quote}./${name}?build=${mark}${quote}`);
    }
    this.emitFile({ type: "asset", fileName: "build.txt", source: mark + "\n" });
  },
};

// The build is committed in ../web/app and embedded in incentru, so it has fixed names, one
// stylesheet and no source maps, and two builds of the same sources are the same bytes. app.js is
// the first script; lib/parts.svelte.ts loads the others.
export default defineConfig(({ mode, command }) => ({
  base: "/app/",
  plugins: [svelte({ configFile: false, compilerOptions: {
    runes: true,
    // The scope class occurs on thousands of elements. Keep its full hash with a short prefix.
    ...(command === "build" ? { cssHash: ({ hash, filename, css }) => "s-" + hash(filename || css) } : {}),
  } }), mark],
  // Tests mount components, which needs Svelte's browser side.
  resolve: mode === "test" ? { conditions: ["browser"] } : undefined,
  build: {
    outDir: "../web/app",
    emptyOutDir: true,
    target: "safari16", // the app window is WebKit on macOS and Linux
    modulePreload: false,
    assetsInlineLimit: 0,
    cssCodeSplit: false,
    reportCompressedSize: true,
    rolldownOptions: {
      output: {
        entryFileNames: "app.js",
        assetFileNames: "app[extname]",
        chunkFileNames: (chunk) => chunk.name.toLowerCase().replace(/\.svelte$/, "") + ".js",
      },
    },
  },
  server: { proxy: Object.fromEntries(["/api", "/i18n", "/fonts"].map((path) => [path, client])) },
  test: { environment: "jsdom", include: ["test/**/*.test.ts"] },
}));
