// Command sheet4win-cli converts and inspects workbooks with the code of
// sheet4win, without the window. It reads Excel (.xlsx), CSV and TSV and
// writes the same, recalculating the formulas:
//
//	sheet4win-cli in.xlsx out.csv              # the first sheet as CSV
//	sheet4win-cli -sheet Totals in.xlsx out.tsv
//	sheet4win-cli in.csv out.xlsx
//	sheet4win-cli -print in.xlsx               # the sheet as shown, tab separated
//	sheet4win-cli -eval '=SUM(A:A)' in.csv     # a formula on the first sheet
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/maussoft/sheet4win/internal/book"
	"github.com/maussoft/sheet4win/internal/csvio"
	"github.com/maussoft/sheet4win/internal/edit"
	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/sheet"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("sheet4win-cli", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sheetName := fs.String("sheet", "", "the sheet to write as CSV or TSV, print or evaluate in (default the first)")
	print := fs.Bool("print", false, "print the sheet as shown, tab separated")
	eval := fs.String("eval", "", "evaluate a formula in the sheet and print the result")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: sheet4win-cli [-sheet NAME] in.(xlsx|csv|tsv) out.(xlsx|csv|tsv)")
		fmt.Fprintln(stderr, "       sheet4win-cli [-sheet NAME] -print in.(xlsx|csv|tsv)")
		fmt.Fprintln(stderr, "       sheet4win-cli [-sheet NAME] -eval FORMULA in.(xlsx|csv|tsv)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	want := 2
	if *print || *eval != "" {
		want = 1
	}
	if fs.NArg() != want {
		fs.Usage()
		return 2
	}
	if err := do(fs.Args(), *sheetName, *print, *eval, stdout); err != nil {
		fmt.Fprintln(stderr, "sheet4win-cli:", err)
		return 1
	}
	return 0
}

func do(files []string, sheetName string, print bool, eval string, stdout io.Writer) error {
	data, err := os.ReadFile(files[0])
	if err != nil {
		return err
	}
	d, err := book.Read(files[0], data)
	if err != nil && !errors.Is(err, csvio.ErrTruncated) {
		return err
	}
	active := 0
	if sheetName != "" {
		if active = d.WB.SheetIndex(sheetName); active < 0 {
			return fmt.Errorf("no sheet %q", sheetName)
		}
	}
	switch {
	case eval != "":
		if !strings.HasPrefix(eval, "=") {
			eval = "=" + eval
		}
		doc := edit.New(d.WB)
		p, err := doc.ParseInput(eval)
		if err != nil {
			return err
		}
		v := doc.E.Eval(active, sheet.Addr{Row: sheet.MaxRows - 1, Col: sheet.MaxCols - 1}, p.Formula)
		fmt.Fprintln(stdout, numfmt.Format(v, "", d.WB.Date1904).Text)
		return nil
	case print:
		out, err := book.Write(d.WB, book.TSV, active, csvio.Info{Encoding: "UTF8", LineEnding: "\n"})
		if err != nil {
			return err
		}
		_, err = stdout.Write(out)
		return err
	}
	f := book.FormatOf(files[1], nil)
	if !f.Writable() {
		return fmt.Errorf("cannot write %s files", f)
	}
	info := d.CSV
	if f != d.Format {
		info = csvio.Info{}
	}
	out, err := book.Write(d.WB, f, active, info)
	if err != nil {
		return err
	}
	return os.WriteFile(files[1], out, 0o644)
}
