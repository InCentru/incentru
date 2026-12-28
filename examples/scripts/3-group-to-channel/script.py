# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

import subprocess

import requests

chat = "https://chat.example.org/api"
headers = {"Authorization": "Bearer EXAMPLE-DEMO-ONLY"}
channel = "sales"
# channel = "engineering"
output = subprocess.check_output([
    "ldapsearch", "-x", "-LLL", "-H", "ldap://ldap.example.org",
    "-D", "cn=admin,dc=example,dc=org", "-w", "EXAMPLE-DEMO-ONLY",
    "-b", "dc=example,dc=org",
    "(memberOf=cn=engineering,ou=groups,dc=example,dc=org)", "mail",
], text=True)
count = 0
for line in output.splitlines():
    if line.startswith("mail: "):
        email = line[6:]
        user = requests.get(f"{chat}/users", params={"email": email}, headers=headers).json()
        requests.post(f"{chat}/channels/{channel}/members", json={"user_id": user["id"]}, headers=headers)
        count += 1
