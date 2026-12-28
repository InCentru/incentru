# Replace old scripts with tasks

These are invented scripts for Example Org. They show what goes wrong when a script keeps a
password in its text, works from a fixed path or changes accounts before you can see which ones.
Read the scripts for the examples. **Don't run them.** Run the corresponding incentru tasks
against Example Org instead.

| Example | What it does | Language | Faults in the script | Task |
| --- | --- | --- | --- | --- |
| [1-change-from-a-file](1-change-from-a-file/) | Set website roles by email from a CSV and list missing accounts. | PowerShell | Fixed paths, no preview and no error handling. | Works with `--rows` and `--save`. |
| [2-turn-off-unused](2-turn-off-unused/) | Show directory accounts unused for 180 days and turn them off after a prompt. | PowerShell | Password in the text, no error handling or record of what changed. | Works and can be undone. Accounts with no recorded sign-in are left alone. |
| [3-group-to-channel](3-group-to-channel/) | Add the directory's Engineering group to the Sales channel in chat. | Python | Fixed channel, commented-out alternative and a counter nobody reads. | Works. Pass the channel ID on the command line. The Engineering members start outside Sales. |
| [4-build-a-value](4-build-a-value/) | Join department, site and number, then add the code to `businessCategory` alongside any existing values. | PowerShell | Fixed path and an unchecked write for every row. | The task needs to join values from several columns and use each row to look up a directory entry. |
| [5-make-or-change-groups](5-make-or-change-groups/) | Create groups or replace their description and exact membership from a CSV. | PowerShell | Fixed path, no preview and no check that all edits worked. | The task needs several steps for each row and a condition that chooses whether to create or update a group. |
| [6-export-members](6-export-members/) | Export the members of Engineering and Sales, including members reached through nested groups. | PowerShell | Fixed paths and recursion without checking for group cycles. | The task needs to follow nested groups and save the resulting table to CSV. |
| [7-delete-empty-groups](7-delete-empty-groups/) | Delete empty directory groups named `tmp-*`. | Bash | Password in the text, commented-out filter and immediate deletes. | Works. Review the list closely because deleting directory groups cannot be undone. |
| [8-look-up-addresses](8-look-up-addresses/) | Report which of the pasted addresses exist in the directory, chat and website. | Python | Assumes every reply is usable and prints to the terminal. | The task needs to take pasted rows, look up each address across several systems and report where it exists. |
| [9-nightly-sync](9-nightly-sync/) | Read Sales staff from a database each night, add or update directory accounts, and turn off accounts missing from the table. | Python | Fixed hosts, no error handling and no limit on how many accounts can be turned off. | The task needs rows from a database query, comparison of two lists and a limit on how many accounts it can turn off. |

Each `expected.json` describes any setup under `start`, what to pass under `run` and
what to read under `after`. The top-level `rows` for example 1 gives the messages in the
saved CSV. For skipped examples the results were worked out by hand. The nightly sync
also needs a database connection with the table from `staff.sql`.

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
**What happened** column with `expected.json`. The [Replace a script guide](../../docs/guides/replace-a-script.md)
walks through checking, running, undoing and scheduling the second example in the app.

## Try it with an AI tool

1. Start a fresh demo and connect your AI tool to incentru. Use a fresh demo for each trial so
   earlier runs do not affect the results.
2. Pick an example whose task works. For each entry under `start` in its `expected.json`, run
   `incentru tasks run action:<system>:<action>` with each input as `--input key=value`.
   Quote JSON arrays and objects as a single shell argument. Then run `incentru index refresh`.
3. Give the AI the script and its sample input, if any, and ask “Do this in incentru”. The
   credentials in these files are invented. Remove any real credentials before sharing a script.
4. Read what the task would change and approve it if it matches the script's intended work.
   Read the systems using the actions and inputs under `after` and compare the named columns with
   their expected rows. For example 1, check the saved messages as well.
