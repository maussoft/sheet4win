package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cli(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return out.String(), errOut.String(), code
}

func TestConvert(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.csv")
	os.WriteFile(in, []byte("Item,Price\nTea,2.50\nCake,\"1,000\"\n"), 0o644)
	xlsx := filepath.Join(dir, "out.xlsx")
	if _, e, code := cli(t, in, xlsx); code != 0 {
		t.Fatalf("csv to xlsx: %s", e)
	}
	back := filepath.Join(dir, "back.tsv")
	if _, e, code := cli(t, xlsx, back); code != 0 {
		t.Fatalf("xlsx to tsv: %s", e)
	}
	data, _ := os.ReadFile(back)
	if got := strings.TrimPrefix(string(data), "\ufeff"); got != "Item\tPrice\r\nTea\t2.5\r\nCake\t1,000\r\n" {
		t.Errorf("tsv %q", got)
	}
	out, _, code := cli(t, "-eval", "SUM(B:B)*2", xlsx)
	if code != 0 || out != "2005\n" {
		t.Errorf("eval = %q (%d)", out, code)
	}
	out, _, _ = cli(t, "-print", in)
	if out != "Item\tPrice\nTea\t2.5\nCake\t1,000\n" {
		t.Errorf("print = %q", out)
	}
}

func TestSheetsAndErrors(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.csv")
	os.WriteFile(in, []byte("1\n2\n"), 0o644)
	if _, e, code := cli(t, "-sheet", "nope", "-print", in); code != 1 || !strings.Contains(e, `no sheet "nope"`) {
		t.Errorf("unknown sheet: %d %s", code, e)
	}
	if out, _, _ := cli(t, "-sheet", "IN", "-print", in); out != "1\n2\n" {
		t.Errorf("sheet by name: %q", out)
	}
	if _, _, code := cli(t, in); code != 2 {
		t.Error("one file without -print")
	}
	if _, _, code := cli(t, "-bogus"); code != 2 {
		t.Error("unknown flag")
	}
	if _, e, code := cli(t, filepath.Join(dir, "missing.csv"), "x.csv"); code != 1 || e == "" {
		t.Error("missing file")
	}
	if _, e, code := cli(t, in, filepath.Join(dir, "x.numbers")); code != 1 || !strings.Contains(e, "cannot write") {
		t.Errorf("write numbers: %s", e)
	}
	if _, e, code := cli(t, "-eval", "=1+", in); code != 1 || !strings.Contains(e, "formula") {
		t.Errorf("bad formula: %s", e)
	}
	if out, _, _ := cli(t, "-eval", "=A1/0", in); out != "#DIV/0!\n" {
		t.Errorf("error result %q", out)
	}
}
