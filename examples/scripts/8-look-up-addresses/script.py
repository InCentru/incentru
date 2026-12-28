# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

import subprocess
from pathlib import Path

import requests

headers = {"Authorization": "Bearer EXAMPLE-DEMO-ONLY"}
# Paste the addresses below the last line of addresses.txt.
for email in Path("addresses.txt").read_text().split():
    entry = subprocess.check_output([
        "ldapsearch", "-x", "-LLL", "-H", "ldap://ldap.example.org", "-D",
        "cn=admin,dc=example,dc=org", "-w", "EXAMPLE-DEMO-ONLY",
        "-b", "dc=example,dc=org", f"(mail={email})", "1.1",
    ], text=True)
    systems = ["directory"] if entry.strip() else []
    for system, url in [
        ("chat", "https://chat.example.org/api/users"),
        ("website", "https://website.example.org/api/users"),
    ]:
        if requests.get(url, params={"email": email}, headers=headers).json():
            systems.append(system)
    print(email, ", ".join(systems) or "not found")
