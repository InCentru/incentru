# Replace old scripts with tasks

These are invented scripts for Example Org. They show what goes wrong when a script keeps a
password in its text, works from a fixed path or changes accounts before you can see which ones.
**Don't run the scripts.** Read them, and run the task beside each one on Example Org instead.

To [start from a script](../../docs/guides/replace-a-script.md), drop a `script.*` file into
**Tasks → Start from a script**. Check the copy and the suggested systems. For the Python example
that adds people to a channel, choose the chat connection yourself. A matching name is a hint.
You can also inspect a copy with `incentru tasks script 3-group-to-channel/script.py` from here.

The PowerShell scripts for accounts and groups use the Active Directory commands most such scripts
use. Example Org's directory is an LDAP directory, and the tasks do the same work there.

| Example | What it does | Language | Faults in the script | Task |
| --- | --- | --- | --- | --- |
| [1-change-from-a-file](1-change-from-a-file/) | Set website roles by email from a CSV and list missing accounts. | PowerShell | Fixed paths, no preview and no error handling. | Works with `--rows` and `--save`. |
| [2-turn-off-unused](2-turn-off-unused/) | Show directory accounts unused for 180 days and turn them off after a prompt. | PowerShell | Password in the text, no error handling and no record of what changed. | Works and can be undone. Accounts with no recorded sign-in are left alone. |
| [3-group-to-channel](3-group-to-channel/) | Add the directory's Engineering group to the Sales channel in chat. | Python | Password in the text, fixed channel, commented-out alternative and a counter nobody reads. | Works. Pass the channel ID on the command line. The Engineering members start outside Sales. |
| [4-build-a-value](4-build-a-value/) | Join department, site and number, then add the code to `businessCategory` alongside any existing values. | PowerShell | Password in the text, no check that the person was found and a counter nobody reads. | Works with `--rows`. The changes cannot be undone. |
| [5-make-or-change-groups](5-make-or-change-groups/) | Create groups or replace their description and exact membership from a CSV. | PowerShell | Fixed path, no preview, and the group is empty until its members are added again. | Works with `--rows`. The changes cannot be undone. |
| [6-export-members](6-export-members/) | Export the members of Engineering and Sales, including members reached through nested groups. | PowerShell | Fixed paths, and each run adds to the file of the one before. | The task needs to follow nested groups. |
| [7-delete-empty-groups](7-delete-empty-groups/) | Delete empty directory groups named `tmp-*`. | Bash | Password in the text, commented-out filter and immediate deletes. | Works. Review the list closely because deleting directory groups cannot be undone. |
| [8-look-up-addresses](8-look-up-addresses/) | Report which of the pasted addresses exist in the directory, chat and website. | Python | Password in the text, no error handling and a result that is only printed. | Works with `--rows` and `--save`, or paste the addresses in the app. It changes nothing. |
| [9-nightly-sync](9-nightly-sync/) | Read Sales staff from a database each night, add or update directory accounts, and turn off accounts missing from the table. | Python | Password in the text, no error handling and no limit on how many accounts can be turned off. | Works, and stops when it would turn off more than two accounts or 30% of them. `routine.json` runs it every night and emails what it did. |

Where the last column says "The task needs", incentru can't do that yet, and the folder has no
`task.json`. The nightly sync needs a database of yours besides Example Org: make the table in `staff.sql`
there and add the database as a system.

Each `expected.json` says what the task must do to Example Org: what to change first (`start`), what
to give the task (`run`), what the file it saves holds (`saved`), and what the systems show
afterwards (`after`). `go test ./cmd/incentru -run TestScriptExamples` runs every task there is and
compares. For the example without a task, the results were worked out by hand. The nightly sync
runs only where `INCENTRU_TEST_SQL` names a PostgreSQL server; otherwise its task is only checked.

## Try a task with the demo

From the repository root, start Example Org in a fresh state folder. Keep the demo running and
use the same folder in a second terminal. These commands use the first example, which needs
no setup changes.

```sh
incentru demo --state-dir /tmp/example-org-scripts
```

```sh
export INCENTRU_STATE_DIR=/tmp/example-org-scripts
mkdir -p "$INCENTRU_STATE_DIR/tasks.d"
cp examples/scripts/1-change-from-a-file/task.json "$INCENTRU_STATE_DIR/tasks.d/website-roles.json"
incentru tasks check "$INCENTRU_STATE_DIR/tasks.d/website-roles.json"
incentru index refresh
incentru tasks run own:website-roles --rows examples/scripts/1-change-from-a-file/people.csv --save /tmp/example-org-roles.csv
```

Read the check shown before the changes, confirm the run and open the saved CSV. Compare its
**What happened** column with `saved` in `expected.json`. The guide [Replace a script](../../docs/guides/replace-a-script.md)
goes through the second example in the app.

## Try it with an AI tool

1. Start a fresh demo and connect your AI tool to incentru. Use a fresh demo for each trial so
   earlier runs do not affect the results.
2. Pick an example whose task works. For each entry under `start` in its `expected.json`, run
   `incentru tasks run action:<system>:<action>` with each input as `--input key=value`.
   Quote JSON arrays and objects as a single shell argument. Then run `incentru index refresh`.
3. Give the AI the script and its sample input, if any, and ask “Do this in incentru”. The
   credentials in these files are invented. Remove any real credentials before sharing a script.
4. Read what the task would change and approve it if it matches the script's intended work.
   Run the actions under `after` the same way and compare the columns named with their rows.
