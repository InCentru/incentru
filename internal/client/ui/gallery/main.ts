// Copyright 2026 The InCentru owners
// SPDX-License-Identifier: Apache-2.0

// Every part of src/parts on one page, to look at while changing them: `npm run dev`, then open
// /app/gallery/. It is not part of the build.
import { mount } from "svelte";
import "../src/app.css";
import Gallery from "./Gallery.svelte";

mount(Gallery, { target: document.body });
