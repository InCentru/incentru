#!/usr/bin/env python3
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
"""Checks the files `release listings` wrote against the published schemas of winget and of the MCP
registry. It downloads the schemas, and needs PyYAML and jsonschema.

    check.py <folder release listings wrote to>
"""
import hashlib
import json
import pathlib
import sys
import time
import urllib.request

import jsonschema
import yaml

WINGET = "https://raw.githubusercontent.com/microsoft/winget-cli/dafe5e7795c6b36e2a8cea86aa9fddec898df795/schemas/JSON/manifests/v1.28.0/"
# For each kind of file: its schema, and the schema's SHA-256.
SCHEMAS = {
    "version": (WINGET + "manifest.version.1.28.0.json",
                "5c9fa37ebe70dd410114157d31e4d9e84451b2bb8890e1c4345b4c690406ee1a"),
    "installer": (WINGET + "manifest.installer.1.28.0.json",
                  "2caa4cd3a630c284b5ef750522e2e5861f751f376180b89cd29873eb30504ef4"),
    "defaultLocale": (WINGET + "manifest.defaultLocale.1.28.0.json",
                      "734c069c82470e3436d274fb381bfbe03e22f8fbfae2d2dd50df7dc055a3e061"),
    "server.json": ("https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
                    "3fba09590c99f61735d234822279f4223fab9e300c0a81e81c91ab62a4114de0"),
}


def schema(kind):
    url, want = SCHEMAS[kind]
    for wait in (2, 5, 10, None):
        try:
            with urllib.request.urlopen(url, timeout=30) as r:
                body = r.read()
            break
        except OSError:  # the server is busy or can't be reached
            if wait is None:
                raise
            time.sleep(wait)
    got = hashlib.sha256(body).hexdigest()
    if got != want:
        sys.exit(f"{url} has changed: its SHA-256 is {got}")
    return json.loads(body)


out = pathlib.Path(sys.argv[1])
files = [(p, yaml.safe_load(p.read_text())) for p in sorted(out.glob("winget/**/*.yaml"))]
kinds = {doc["ManifestType"]: (p, doc) for p, doc in files}
kinds["server.json"] = (out / "server.json", json.loads((out / "server.json").read_text()))
if kinds.keys() != SCHEMAS.keys():
    sys.exit(f"expected {sorted(SCHEMAS)}, found {sorted(kinds)}")
for kind, (path, doc) in kinds.items():
    jsonschema.validate(doc, schema(kind), format_checker=jsonschema.FormatChecker())
    print("valid:", path)
