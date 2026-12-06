package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoad(t *testing.T) {
	dir := t.TempDir()
	s := Default()
	s.StatusBar = false
	s.MatchCase = true
	s.CSVDelimiter = ";"
	s.X, s.Y, s.Width, s.Height, s.Maximized = 10, 20, 800, 600, true
	s.AddRecent(`C:\a.xlsx`)
	s.AddRecent(`C:\b.csv`)
	s.AddRecent(`c:\A.XLSX`)
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	got := Load(dir)
	if got.StatusBar || !got.MatchCase || got.CSVDelimiter != ";" || got.Width != 800 || !got.Maximized {
		t.Errorf("loaded %+v", got)
	}
	if len(got.Recent) != 2 || got.Recent[0] != `c:\A.XLSX` || got.Recent[1] != `C:\b.csv` {
		t.Errorf("recent %v", got.Recent)
	}
}

func TestDefaultsWithoutFile(t *testing.T) {
	if s := Load(t.TempDir()); !s.StatusBar || s.MatchCase || len(s.Recent) != 0 {
		t.Errorf("defaults %+v", s)
	}
}

func TestBadFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{not json"), 0o600)
	if s := Load(dir); !s.StatusBar {
		t.Errorf("bad file: %+v", s)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"),
		[]byte(`{"csvDelimiter":"|","width":-5,"height":-1,"recent":["", " ", "x"]}`), 0o600)
	s := Load(dir)
	if s.CSVDelimiter != "," || s.Width != 0 || len(s.Recent) != 1 || s.Recent[0] != "x" {
		t.Errorf("clean up: %+v", s)
	}
}

func TestRecentLimit(t *testing.T) {
	s := Default()
	for i := range 20 {
		s.AddRecent(fmt.Sprintf(`C:\%d.xlsx`, i))
	}
	if len(s.Recent) != MaxRecent || s.Recent[0] != `C:\19.xlsx` {
		t.Errorf("recent %v", s.Recent)
	}
	s.RemoveRecent(`c:\19.XLSX`)
	if len(s.Recent) != MaxRecent-1 || s.Recent[0] != `C:\18.xlsx` {
		t.Errorf("after remove %v", s.Recent)
	}
}
