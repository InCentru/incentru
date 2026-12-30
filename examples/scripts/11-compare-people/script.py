# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

import subprocess
import requests

listing = subprocess.check_output([
    "ldapsearch", "-LLL", "-x", "-H", "ldap://ldap.example.org",
    "-b", "ou=people,dc=example,dc=org", "(objectClass=inetOrgPerson)", "mail"
], text=True)
directory = {line[6:].lower() for line in listing.splitlines() if line.startswith("mail: ")}
users = requests.get("https://www.example.org/wp-json/wp/v2/users?context=edit",
                     auth=("admin", "Winter2019!")).json()
website = {user["email"].lower() for user in users}
print("Directory only", directory - website)
print("Website only", website - directory)
print("Both", directory & website)
