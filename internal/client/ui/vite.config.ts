// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

import { svelte } from "@sveltejs/vite-plugin-svelte";
import type { ProxyOptions } from "vite";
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

// The build is committed in ../web/app and embedded in incentru, so it has fixed names, one
// script, one stylesheet and no source maps, and two builds of the same sources are the same
// bytes.
export default defineConfig(({ mode, command }) => ({
  base: "/app/",
  plugins: [svelte({ configFile: false, compilerOptions: {
    runes: true,
    // The scope class occurs on thousands of elements. Keep its full hash with a short prefix.
    ...(command === "build" ? { cssHash: ({ hash, filename, css }) => "s-" + hash(filename || css) } : {}),
  } })],
  // Tests mount components, which needs Svelte's browser side.
  resolve: mode === "test" ? { conditions: ["browser"] } : undefined,
  build: {
    outDir: "../web/app",
    emptyOutDir: true,
    target: "safari16", // the app window is WebKit on macOS and Linux
    modulePreload: false,
    assetsInlineLimit: 0,
    reportCompressedSize: true,
    rolldownOptions: {
      output: {
        entryFileNames: "app.js",
        assetFileNames: "app[extname]",
        codeSplitting: false,
      },
    },
  },
  server: { proxy: Object.fromEntries(["/api", "/i18n", "/fonts"].map((path) => [path, client])) },
  test: { environment: "jsdom", include: ["test/**/*.test.ts"] },
}));
