# Files you give your AI tool

Give incentru a list, such as a spreadsheet of subscribers, and your AI tool can work with it without reading all of it. It can
look rows up, count them, compare a column with one of your systems and save the rows it picked as a new file. incentru goes
through the rows on your computer. The AI tool gets short answers, with placeholders for people's details.

A list you paste into a chat goes to the AI's model whole, with every address in it.

## Give a file

```sh
incentru files add ~/Documents/subscribers.csv
```

Then ask your AI tool, for example: "Which people in subscribers.csv are not in our staff directory? Save them as a new list."

incentru reads `.csv`, `.tsv`, `.xlsx`, `.xlsm`, `.json`, `.jsonl` and `.txt` files with at most 20 MB, 100,000 rows and 200
columns. It refuses a larger file whole, so an answer is never about a part of your list. A JSON file is a list of things, or
holds one.

The copy is encrypted on your computer and removed after 24 hours. Your own file stays as it is. To remove the copy sooner, run
`incentru files remove subscribers.csv`, or `--all` for every file.

When the first row has an email address or a phone number in it, incentru takes it for data and calls the columns by their letters. If the
first row holds other data, such as names, add `--no-header`. Otherwise your AI tool reads that row as the names of the columns.

## What your AI tool can ask

It has one tool for this, `files`:

- **The files and their columns:** what each column looks like, how many different values it has and how many cells are empty,
  with the first five rows.
- **Rows** that meet conditions, at most 100 at a time.
- **Counts,** for example rows by city.
- **A comparison** with a list from one of your systems. It says how many values are in that list and how many are not, and the
  answer for each row becomes a column to pick rows by. Capitals and spaces around a value don't count. Nothing of your file
  goes to the system. When the list can't be read to its end, there is no answer.
- **A new file** with the rows it picked and their real values. Your AI tool only gets its name and how many rows it has. You write
  it to a place of your choice:

```sh
incentru files save "not in the directory" --to ~/Documents/missing.csv
```

A file that is already there is never replaced.

Your AI tool can also open a file by its path when it is in the folder of a [Spreadsheets](spreadsheets.md) connection. The privacy
settings of that connection then count. For every other path, the answer is the same whether there is a file or not.

## What it sees

`incentru files show subscribers.csv` lists the columns and which ones your AI tool reads as they are. Columns that incentru
doesn't know start hidden, as [everywhere](masking.md). To let your AI tool read one, or to hide it again:

```sh
incentru files column subscribers.csv City --show
incentru files column subscribers.csv City --hide
```

Passwords, keys and what a lock covers stay hidden either way.

In a hidden column, your AI tool can only ask which cells are empty, or which rows have a placeholder it got from this file. It gets
the same refusal for every other condition, whatever is in the column, so it can't guess a value.

It also can't compare a column it reads with values that are hidden from it, because the answer would tell it those values.

## Let values go to a system

A placeholder from a file is filled in on none of your systems until you allow it. For example, to let your AI tool add the people
of a list to a newsletter:

```sh
incentru files allow subscribers.csv --to newsletter --kinds email
```

`--stop` takes that back. Changes still ask for your approval as they do otherwise.

## Rules about who may do what

Where [rules](rules.md) say who may do what, each person's AI tool sees only the files that person gave.
