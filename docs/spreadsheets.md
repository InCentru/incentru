# Spreadsheets

incentru can read the CSV and Excel files on your computer: price lists, stock lists, lists of
people. Your AI tool can then find rows in them, and save lists and reports as new spreadsheets.
incentru never changes a spreadsheet you already have.

To give your AI tool one list for a day, without adding a system, see [Files you give your AI tool](files.md).

## Add your spreadsheets

In the incentru app, choose **Add a system**, then **Spreadsheets**. In **Where your
spreadsheets are**, paste the path of one spreadsheet, or of a folder that holds several.

To copy a path:

- **Windows:** in File Explorer, hold Shift, right-click the file or folder and choose **Copy as
  path**.
- **Mac:** in Finder, right-click the file or folder, hold Option and choose **Copy … as
  Pathname**.
- **Linux:** in most file managers, right-click and choose **Copy**, then paste: the path is
  pasted.

A path that starts with `~` means your home folder, such as `~/Documents/Prices.xlsx`.

On a server, the same works from the command line:

```sh
incentru connection add spreadsheet --name prices --set path=/srv/shared/Prices.xlsx
incentru connection test prices
```

The test says what it found:

```
works
  ok   Found /srv/shared/Prices.xlsx
  ok   1 spreadsheet with 412 rows
  ok   Lists and reports are saved in /srv/shared
```

incentru reads `.xlsx`, `.xlsm`, `.csv` and `.tsv` files. Older `.xls` files and `.ods` files are
listed but not read: open them and save them as `.xlsx` or `.csv`. In a folder, only the files in
the folder itself are read, not those in folders inside it. Lock files that Excel and LibreOffice
leave next to an open file are skipped.

Three more settings, under **Advanced settings**:

- **Where to save lists and reports**: the folder new files go to. When empty, they are saved next
  to your spreadsheets.
- **Spreadsheets that list people**: the files or sheets that list people, one per line. When
  empty, any sheet with an email column is taken for a list of people.
- **Spreadsheets without column headings** (`no_headings`): the files or sheets whose first row is
  already data, one per line, or `*` for all of them. See [Column names](#column-names).

When incentru runs as a service on a server, it runs as its own user: make sure that user may open
the folder. A folder in your own Documents is often closed to it.

## What it can do

| Action | What it does |
| --- | --- |
| List the spreadsheets (`files`) | Each spreadsheet with its size, when it last changed, and its sheets with their columns and how many rows each holds. |
| Read rows (`rows`) | The rows of a sheet: those whose columns hold given values, those with a word in any cell, and only the columns asked for. |
| List people and things (`records`) | The people in lists of people, with their email and name, and the rows of other sheets by a title. incentru uses this for its list of what is in your systems. |
| Save a list or report (`save`) | Saves rows as a new spreadsheet. A name ending in `.csv` makes a CSV file, anything else an Excel workbook. A file that is already there is replaced only when you ask. |

CSV files may use commas, semicolons or tabs between cells; incentru finds out which. Files saved
by older programs in a Western European encoding are read too.

Ready-made tasks: **See what's in the spreadsheets**, **Find a row**, and **Save a list**, which
you give to your AI tool.

## Column names

The first row that is not empty gives the column names. A column without a name is called after its
letter, such as "Column C".

Your AI tool reads the names of columns, so a first row that is already data must not become them.
When a cell of it holds an email address, a phone number, an account number or a password, incentru
takes the row for data: it is counted and masked like the other rows, and the columns are called
"Column A", "Column B" and so on. Years and dates, such as 2026 or 01/2026, stay names of columns.

incentru can't recognise a list that holds only names of people or other plain words. **Without the
setting below, your AI tool reads the first row of such a list.** Name the file or the sheet under
**Spreadsheets without column headings**, or on the command line:

```sh
incentru connection set lists --set no_headings=Names.csv
```

An entry is the name of a file (`Names.csv`), of a sheet (`Members`), or both
(`Clubs.xlsx/Members`), and `*` stands for any text.

What you choose for "Column A" under **What fields hold** counts for every sheet of the connection
that has no headings.

## Watch

**Spreadsheets changed** tells you when a spreadsheet is added or changed. The first check only
notes what is there. What it remembers (each file's size and time of change, never its contents)
is kept in the `spreadsheet` folder of incentru's state directory.

## What your AI sees

Each cell is masked by its column. Columns whose names say they hold plain business values, such
as Price, Quantity, Stock, SKU, Product or Currency, reach your AI tool as they are. Emails and
names get placeholders. Any other column is hidden at first, because incentru can't tell what it
holds.

To let your AI see a column, open **What fields hold** in the app: it lists the columns of your
spreadsheets before any row is read. Or, on the command line:

```sh
incentru connection catalogue prices
incentru settings masking --class "notes=organisational@prices"
```

See [Masking](masking.md).
