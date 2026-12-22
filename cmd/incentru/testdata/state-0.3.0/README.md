# A state directory made by incentru 0.3.0

`upgrade_test.go` runs the current build on a copy of this directory, to check that a machine set up
with the published incentru 0.3.0 keeps working after it updates. Every value in it is invented:
the people are Example Org's sample directory, and the keys and secrets were made for this
directory only. `local.key` seals nothing else.

It was made with the published `incentru_linux_amd64` of v0.3.0, on an empty state directory:

1. `incentru demo -api-address 127.0.0.1:21080 -directory-address 127.0.0.1:21389`, which adds
   the connections `demo-directory` and `demo-api`.
2. `incentru connection add http --name notes-api --set base_url=http://127.0.0.1:21080
   --set auth_type=api_key --secret api_key`, with the secret `example-notes-key-0001`.
3. `incentru settings masking --exception telephoneNumber=never@demo-directory
   --class title=organisational@demo-directory`, `incentru settings history --keep-days 14` and
   `incentru settings reveal --keep-hours 48`.
4. `incentru client`, whose link was traded for the browser session
   `XyBrNWIGRFqAfjogH4KU4_d3zG2Tj0HZH-olNrwqBTk` (`POST /api/session`), then `PUT /api/locks` with
   `approve_changes` on.
5. Through `incentru mcp`: two searches of `demo-directory`, a read through `notes-api`, and two
   changes of a person's title. One change was approved in the Client and then ran
   (`rmwb5eyp`); the other still waits (`ld3qe7hc`).

The lock files, `locks-in-force.json` and the stopped Client's `client.json` were left out.
Git keeps no file modes, so the test copies the files with the modes incentru gives them.
