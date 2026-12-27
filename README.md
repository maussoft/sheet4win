# sheet4win

A small, free spreadsheet for Windows that opens and saves Excel workbooks
(.xlsx), CSV and tab separated text. Written in Go with
[Windigo](https://github.com/rodrigocfd/windigo), drawn flat in the style of
the other 4win apps, with a light and a dark theme that follow Windows.

![sheet4win screenshot](screenshot1.png)

## Features

- A grid with frozen panes, merged cells, borders, fills, fonts, wrapped
  text, hidden rows and columns, and text that flows into empty neighbours
  the way Excel shows it. Numbers that do not fit show as `####`.
- 498 Excel functions: maths, statistics, text, dates and times,
  lookups (VLOOKUP, INDEX, MATCH, XLOOKUP), logic, finance, engineering,
  databases and information, dynamic arrays such as UNIQUE, SORT, FILTER,
  GROUPBY and PIVOTBY, and LET and LAMBDA. Recalculation detects circular
  references and handles long chains of formulas.
- Arrays spill into the cells below and to the right, or give `#SPILL!`
  when something is in the way. `A1#` is all that A1 spills, `@` takes one
  value, and Ctrl+Shift+Enter makes an array formula of a fixed size.
- References to several sheets (`Jan:Dec!A1`), to several ranges
  (`(A1:A3,C1:C3)`) and to the cells two ranges share (`A2:C2 B1:B3`).
- Missing are FORECAST.ETS, GETPIVOTDATA, FILTERXML, PHONETIC and the
  functions that need a server or a plugin (CUBE..., WEBSERVICE,
  STOCKHISTORY, IMAGE, RTD, CALL, REGISTER.ID). A cell with one of these
  keeps the value that is in the file.
- Excel number formats: thousands, decimals, currency, accounting,
  percentages, fractions, scientific, dates and times, colours and
  conditions, in the 1900 and the 1904 date system.
- Typing works as in Excel: `12%`, `1,000`, `€ 5`, `2026-03-01`, `3/4`,
  `1 PM` become numbers with a matching format, and `'007` stays text. A
  formula can start with `+` or `-`, missing closing parentheses are added,
  and a result gets the format that suits it, such as a date.
- Editing in the cell or in the formula bar, with point mode: click or use
  the arrow keys to put a reference in a formula. The references of the
  formula being edited are outlined in colour, and F4 makes them absolute.
- Of Excel files, conditional formats are shown, cells with a list of
  values offer it (Alt+Down) and refuse others, links open with Ctrl+click
  and notes show in the status bar. They cannot be made or changed yet.
- Tables of Excel files: formulas refer to them as `Sales[Price]`,
  `Sales[[#Totals],[Price]]` or, in the same row, `[@Price]`. They follow
  renamed columns and inserted and deleted rows and columns, and the tables
  are saved with their filters.
- Undo and redo of every change, also of inserting rows and columns,
  sorting and sheet changes.
- Insert and delete rows and columns, with formulas, names, merges and
  frozen panes adjusted on every sheet. Formulas referring to deleted cells
  get `#REF!`.
- Copy, cut and paste within sheet4win keep formulas (shifted) and formats;
  to and from other programs the clipboard holds tab separated text.
  Paste values pastes without formulas and formats.
- Autofill: drag the square at the corner of the selection to continue
  numbers, dates, months, weekdays and text like `Item 7`, or to repeat
  formulas. Ctrl+D and Ctrl+R fill down and right.
- AutoSum (Alt+=), sort A to Z and Z to A (a header row stays on top),
  find and replace, go to (Ctrl+G or the name box) and insert date and
  time (Ctrl+; and Ctrl+Shift+;).
- Sheets: add, rename (double-click the tab), duplicate, move, hide and
  delete; formulas follow renamed sheets.
- The status bar shows the average, count and sum of the selection.
- Zoom with Ctrl and the mouse wheel.

## File formats

| Format | Open | Save |
| --- | --- | --- |
| Excel workbook (.xlsx, .xlsm) | yes | .xlsx |
| CSV (.csv) | yes | yes |
| Tab separated text (.tsv, .tab, .txt) | yes | yes |
| Apple Numbers (.numbers) | not yet | no |

Excel files keep their sheets, formulas, styles, merged cells, column
widths, row heights, hidden rows and columns, frozen panes, defined
names and tables (whose style is kept, but not drawn). Functions sheet4win
does not know keep the value Excel computed.

Charts, pictures, notes, conditional formats, validation, links, protection
and page setup are saved as they were, and follow inserted, deleted and
renamed cells and sheets. Charts and pictures are not shown, and protection
is not enforced. Macros, pivot tables, slicers, form controls, chart sheets,
groups of rows and links to other workbooks are lost; saving warns first.

CSV files are read the way Excel reads them: numbers, dates, percentages
and currency become numbers; leading zeros and long digit strings stay
text, so ZIP codes and account numbers are not damaged. The delimiter
(comma, semicolon, tab or pipe) and the encoding (UTF-8 with or without a
BOM, UTF-16 or Windows-1252) are detected, and saving keeps them. CSV is
written as Excel writes it: the values as shown, UTF-8 with a BOM and CRLF
line ends. Formulas in a CSV are read as text, not run. Saving a workbook
with several sheets, formulas or formatting as CSV warns first.

Apple Numbers files cannot be opened yet: export them from Numbers as Excel
or CSV.

## Command line

`sheet4win-cli` converts between the formats and prints or evaluates sheets,
on Windows, Linux and macOS:

```
sheet4win-cli in.csv out.xlsx                # convert
sheet4win-cli -print book.xlsx               # print a sheet as tab separated text
sheet4win-cli -sheet Months -print book.xlsx
sheet4win-cli -eval "SUM(B:B)*2" book.xlsx   # evaluate a formula on a sheet
```

## Tests

The non-Windows packages have a large test suite (`go test ./...`), with
more than 3,300 tests and subtests and thousands more table cases:

- 970 formula cases in `internal/formula/testdata/cases.txt`, most of them
  checked against LibreOffice (`tools/genrefcalc`), 200 with the results in
  the documentation of Excel (`excel.txt`), plus tests of parsing,
  reference rewriting, recalculation, circular references and very long
  chains.
- Number formats and input parsing, including a round trip of every date
  up to 9999 in both date systems, and fuzz tests.
- Excel reading and writing, with files made by LibreOffice
  (`tools/genrefxlsx`), and CSV in every delimiter and encoding.
- The editing layer: every operation with undo and redo, and a random
  sequence of operations that is undone and redone and compared with
  snapshots.

`./compat.sh` also tests with the workbooks of the test suite of
[Apache POI](https://github.com/apache/poi), some 370 files of which many are
made by Excel. It downloads them (about 100 MB, once), recalculates every
formula and compares the results with the values stored in the files. Known
differences are listed in `internal/compat/testdata/poi.txt`; the test fails
on new ones. Without the download `go test ./...` skips this test.

## Data

sheet4win keeps no log. When you record a problem in bugs4win, sheet4win sends to
it what you do and what it does, with pictures of its windows, until you stop the
recording. What you type in password boxes is left out.

## Building

```
go install github.com/tc-hib/go-winres@latest
./run.sh        # build sheet4win.exe and run it with Wine
./run.sh --demo # the same, with a workbook that is made up
./release.sh    # release, see the top of the script
```

The settings are stored in `%APPDATA%\sheet4win\settings.json`. With `--demo`
the settings are the defaults, and nothing is read or saved.

`./screenshot.sh` makes the picture in this readme, with `--demo`
in Wine and the title bar of Windows 11 drawn around it.

## License

MIT, see [LICENSE](LICENSE).
