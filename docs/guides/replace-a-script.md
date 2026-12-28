# Replace a script

This guide turns a short PowerShell script into a task. The script turns off the accounts nobody
has used for 180 days. The task does the same, but shows you who is affected first, can be undone,
and can run every morning and wait for your OK.

You can follow it on Example Org, a made-up company that comes with incentru. On the app's first
page, choose **Try it on a made-up company first**.

## Read the script

Open the [sample script](../../examples/scripts/2-turn-off-unused/script.ps1) as text; don't run it.
It lists the accounts whose last sign-in is more than 180 days ago, waits for you to press Enter and
turns them all off. The administrator's password is in the file, and nothing records which accounts
it turned off, so nobody can turn the right ones back on.

If a script of your own contains a password, change that password in the system it belongs to, and
take it out of the script before you give the script to an AI tool.

## Make it a task

- **With an [AI tool connected](../ai-tools.md)**, give it the script and ask: "Make this a task in
  incentru. Don't turn anything off yet." The task appears in **Tasks**, under **Written by your AI
  tool**. Choose **Save**, read its steps, and choose **Save** below them to keep it.
- **Without one**, download the ready-made
  [task file](../../examples/scripts/2-turn-off-unused/task.json). Go to **Tasks → Open a task from a
  file** and choose it. Read its steps and choose **Add this task**.

The ready-made task has two steps. The first lists the accounts in the directory that have a last
sign-in and are not turned off already. The second turns off those whose last sign-in is more than
180 days ago. Accounts that never signed in are left alone.

The file fits the sample directory. Active Directory keeps the last sign-in in another field, so
there the ready-made task finds nobody.

## Check, run and undo

Everyone at Example Org signed in during the last few days, so the task finds nobody yet. To see it
work, make it stricter for a moment:

1. Open **Turn off unused accounts** in **Tasks** and choose **Change this task**. In the second
   step, change **180** to **5** and choose **Save**.
2. Choose **Next: check the changes**. At the top is each account it would turn off, such as Mei
   Chen's. Below is the whole list it looked through. Nothing has changed yet.
3. Choose **Make the change**.
4. Choose **Undo the change**, read what will be put back, and choose **Undo them**. The accounts
   are on again.
5. Change **5** back to **180** the same way.

## Run it every morning

1. Go to **Tasks → Runs by itself**, choose **New routine** and give it a name.
2. Under **When**, keep **On a schedule** and **Every day**, and set a time, such as 08:00.
3. Under **Do**, choose **Run a task**, then **Turn off unused accounts**.
4. Leave **Ask me first** on and choose **Save and turn on**.

When the routine finds accounts to turn off, it changes nothing until you say so: open **Activity →
Waiting for you**, read the list and approve it. See
[Asking first, and locks](../routines.md#asking-first-and-locks) for what happens when the list has
changed by then, or when nobody answers.

## More examples

[Nine example scripts](../../examples/scripts/) show other everyday jobs, such as changing the people
in a CSV file or deleting empty groups, with the task for each one that incentru can do.
