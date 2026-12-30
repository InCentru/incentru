# Start from a script

This guide turns a short PowerShell script into a task. The script turns off the accounts nobody
has used for 180 days. The task does the same, but shows you who is affected first, can be undone,
and can run every morning and wait for your OK.

You can follow it on Example Org, a made-up company that comes with incentru. On the app's first
page, choose **Look around first**.

## Read the script

Open the [sample script](../../examples/scripts/2-turn-off-unused/script.ps1) as text; don't run it.
It lists the accounts whose last sign-in is more than 180 days ago, waits for you to press Enter and
turns them all off. The administrator's password is in the file, and nothing records which accounts
it turned off, so nobody can turn the right ones back on.

## Check the copy on this computer

1. Choose **Tasks → Start from a script**. Drop the file or paste its text. incentru reads it
   locally without running it. You can also use Python, Bash, batch, SQL or JavaScript.
2. Read the copy. Look for the password, server and directory path. Each should have a stand-in.
   Rules can miss secrets. Select any other sensitive text and choose **Hide this**. Click a stand-in
   to change its kind or let the AI see a false match. Check the file name too.
3. Under **It works with**, check the directory. Choose the right connection if there are several.
   For a real script, change any password that was in the file. Anyone who could open it could read it.
4. Choose **Hand it to your AI**. This keeps the cleaned copy and copies a request to the clipboard.
   With a connected AI tool, the button names that tool, which can read the copy itself; **Copy it for
   another AI** copies the request.
   Leave **Keep the original too, encrypted** off unless you need the original here.

## Make it a task

- **With an [AI tool connected](../ai-tools.md)**, ask it to turn your script into a task without
  changing anything. It can read the cleaned copy itself. Ask how exact your directory's last sign-in is and
  whether it noticed the alternative cutoff in the comment. Review the questions and **Left out**
  before you save the task. Check the proposed changes against the old script.
- **With any other AI tool**, paste the copied request. It can explain the script and draft steps.
- **To follow the rest of this guide**, download the ready-made
  [task file](../../examples/scripts/2-turn-off-unused/task.json). Go to **Tasks → Open a task from a
  file** and choose it. Read its steps and choose **Add this task**.

The ready-made task has two steps. The first lists the people in the directory, each with their last
sign-in and whether the account is turned off. The second turns off those whose last sign-in is more
than 180 days ago and who are not turned off already.

The last sign-in is one of the [everyday facts](../tasks.md#everyday-facts-of-an-account) that
incentru reads the same way from Active Directory and other directories, so the file doesn't change
with yours. Two things to know before you run it on a real directory:

- An account whose last sign-in is not known is left alone, such as one that never signed in. The
  check says how many were left out. When the directory doesn't keep sign-ins at all, it says so and
  nobody is picked.
- In Active Directory the date can be up to 14 days behind the real last sign-in. Keep the number
  of days well above that.

## Check, run and undo

Everyone at Example Org signed in during the last few days, so the task finds nobody yet. To see it
work, make it stricter for a moment:

1. Open **Turn off unused accounts** in **Tasks** and choose **Change this task**. In the second
   step, change **180** to **5** and choose **Save**.
2. Choose **Next: check the changes**. At the top is each account it would turn off, such as Mei
   Chen's, with a tick: untick one to leave it on. Below is the whole list it looked through. Nothing has changed yet.
3. Choose **Make the change**.
4. Choose **Undo the change**, read what will be put back, and choose **Undo them**. The accounts
   are on again.
5. Change **5** back to **180** the same way.

## Compare it with the script

Let the script run a few more times and see whether the task would have done the same. In a terminal:

1. Run `incentru tasks beside before own:<task>`, with the task's id from `incentru tasks list`. incentru reads what the task
   would change, and changes nothing.
2. Run the script as always.
3. Run `incentru tasks beside after own:<task>`. It lists what only one of the two did and what they did differently.

When they agree a few times in a row, the task can take over. See
[Try it beside the script](../tasks.md#try-it-beside-the-script), also for a script that writes a file.

## Run it every morning

1. Go to **Tasks**, choose **New task**, then **A routine that runs by itself**, and give it a name.
2. Under **When**, keep **On a schedule** and **Every day**, and set a time, such as 08:00.
3. Under **Do**, choose **Run a task**, then **Turn off unused accounts**.
4. Under **When it is too much**, keep the suggested number or write your own. Over it, the task changes nothing and asks you.
5. Leave **Ask me first** on and choose **Save and turn on**.

When the routine finds accounts to turn off, it changes nothing until you say so: open **Waiting for
you**, read the list and approve it. See
[Asking first, and locks](../routines.md#asking-first-and-locks) for what happens when the list has
changed by then, or when nobody answers.

Then turn off the script where it runs, such as in Task Scheduler or cron, so that the two don't both make the changes.

## More examples

Many scripts start with two lists. To see the differences before deciding what to change, open the
[task that compares the directory and the website](../../examples/scripts/11-compare-people/task.json)
in **Tasks → Open a task from a file**. Add the task and run it. It matches people by email address.
On a fresh Example Org, eight addresses are only in the directory, eight are only on the website and
four are in both. This task only reports what it finds.

To act on the differences, try the [Engineering group task](../../examples/scripts/10-group-from-a-file/task.json)
with [members.csv](../../examples/scripts/10-group-from-a-file/members.csv). Under **Which ones?**,
choose **Only for one** and enter `amara.okafor`. The task compares both lists in full and checks just
Amara's change. Go back and choose **All of them** to see both changes. Amara joins and Jonas leaves.

For a script that also updates existing accounts, the [nightly Sales task](../../examples/scripts/9-nightly-sync/)
compares job titles and uses a database table as its first list. In a run, open **What it read** under
**Compare two lists** to see the counts and lists. When a change needs approval, open it in **Waiting for you**
to see the counts before you decide, with the lists under **What it read**. If real values are hidden, the
approval shows only the counts.

[All eleven examples](../../examples/scripts/) include the expected results. You can also
[ask for each comparison in one sentence](../../examples/scripts/#compare-two-lists).
