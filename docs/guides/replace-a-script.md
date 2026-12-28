# Replace a script

This guide turns a short PowerShell script into a task that checks which directory accounts
have gone unused for 180 days. You'll see who would be affected, turn off one account,
undo the change and schedule the check to run every morning with your approval.

## Read the script

Open the [sample script](../../examples/scripts/2-turn-off-unused/script.ps1) as text. It
finds accounts with a recorded sign-in older than 180 days, prints their directory names
and asks whether to turn them off. The password is in the file, the directory address is
fixed and the script gives you no record of which changes succeeded or a way to undo them.

If a real script contains a password, change that password in the system it belongs to.
Remove the password from the script before sharing it with an AI tool.

## Open the task

Try this on Example Org. On the app's first setup page, choose **Try it on a made-up company
first**. The demo accounts have recent sign-ins. To give Felix Novak an older sign-in for
this exercise, run the following in a terminal using the same incentru state folder as the
app, and confirm the change. This sets only the sample account's last sign-in.

```sh
incentru tasks run action:staff-directory:modify \
  --input 'dn=uid=felix.novak,ou=people,dc=example,dc=org' \
  --input 'changes={"authTimestamp":{"op":"replace","values":["20250101080000Z"]}}'
```

- With an [AI tool connected](../ai-tools.md), give it the sample script and ask “Do this in
  incentru”. Ask it to prepare the task so you can check it before any account is turned off.
  When the task appears under **Written by your AI tool** in **Tasks**, choose **Save**,
  review the steps in the editor and choose **Save** there to keep it.
- With the ready-made [task file](../../examples/scripts/2-turn-off-unused/task.json),
  go to **Tasks → Open a task from a file**. Under **The task's file**, choose the JSON file.
  Review the steps, check that they use **staff-directory**, then choose **Add this task**.

The task searches the directory for accounts with a last sign-in and leaves out accounts
that are already locked. It turns off the accounts whose last sign-in was more than 180
days ago. Accounts with no recorded sign-in are left alone.

## Check, run and undo

1. Open **Turn off unused accounts** in **Tasks** and choose **Next: check the changes**.
   For this demo, check that Felix Novak is the only account to be turned off.
2. Choose **Make the change**. The result shows the account that was turned off.
3. Choose **Undo the change**. Read what will be put back, then choose **Undo them**.
   Open the task again and check that Felix is back on the list of accounts it would turn off.

## Run it every morning

1. Open **Tasks → Runs by itself** and choose **New routine**. Give the routine a name.
2. Under **When**, choose **On a schedule**, then **Every day** and a time, such as 08:00.
3. Under **Do**, choose **Run a task**, then **Turn off unused accounts**.
4. Keep **Ask me first** on and choose **Save and turn on**.

When the routine finds accounts to turn off, open **Waiting for you** and review the list
before approving. See [Asking first, and locks](../routines.md#asking-first-and-locks) for
how approvals work if the list changes or no one approves in time.
