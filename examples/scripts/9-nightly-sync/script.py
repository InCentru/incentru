# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

import csv
import subprocess

# The nightly job keeps only Sales in this table.
staff = subprocess.check_output([
    "psql", "-h", "db.example.org", "-d", "staff", "--csv", "-c",
    "SELECT uid, given_name, surname, title FROM staff",
], text=True)
bind = ["-x", "-H", "ldap://ldap.example.org", "-D", "cn=admin,dc=example,dc=org", "-w", "EXAMPLE-DEMO-ONLY"]
base = "ou=people,dc=example,dc=org"
listing = subprocess.check_output(
    ["ldapsearch", "-LLL", *bind, "-b", base, "(departmentNumber=Sales)", "uid", "title"], text=True
)
current = {}
for entry in listing.split("\n\n"):
    fields = dict(line.split(": ", 1) for line in entry.splitlines() if ": " in line)
    if "uid" in fields:
        current[fields["uid"]] = fields.get("title")

for row in csv.DictReader(staff.splitlines()):
    uid, given, surname, title = (row[k] for k in ("uid", "given_name", "surname", "title"))
    dn = f"dn: uid={uid},{base}\n"
    if uid not in current:
        subprocess.run(["ldapadd", *bind], text=True, input=dn + (
            f"objectClass: inetOrgPerson\nuid: {uid}\ncn: {given} {surname}\nsn: {surname}\n"
            f"givenName: {given}\nmail: {uid}@example.org\ndepartmentNumber: Sales\ntitle: {title}\n"
        ))
    elif current[uid] != title:
        subprocess.run(["ldapmodify", *bind], text=True, input=dn + f"changetype: modify\nreplace: title\ntitle: {title}\n")
    current.pop(uid, None)
for uid in current:
    subprocess.run(["ldapmodify", *bind], text=True, input=(
        f"dn: uid={uid},{base}\nchangetype: modify\nreplace: pwdAccountLockedTime\npwdAccountLockedTime: 000001010000Z\n"
    ))
