// Package config keeps the settings of sheet4win in
// %APPDATA%\sheet4win\settings.json.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Settings is everything that is remembered between runs.
type Settings struct {
	// The window, in pixels; a width of 0 lets Windows choose.
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximized bool `json:"maximized"`

	StatusBar bool `json:"statusBar"`

	// Find and replace.
	MatchCase bool `json:"matchCase"`
	WholeCell bool `json:"wholeCell"`

	// CSV files are written with this delimiter: "," or ";" (as Excel
	// does where the decimal separator is a comma). Empty is ",".
	CSVDelimiter string `json:"csvDelimiter"`

	Recent []string `json:"recent"`
}

// MaxRecent is the length of the recent workbooks list.
const MaxRecent = 9

// Default returns the settings of a first run.
func Default() *Settings {
	return &Settings{StatusBar: true}
}

// Dir returns the folder of the settings file.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "sheet4win"), nil
}

// Load reads the settings; without a readable file it returns the defaults.
func Load(dir string) *Settings {
	s := Default()
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return s
	}
	if json.Unmarshal(data, s) != nil {
		return Default()
	}
	if s.CSVDelimiter != ";" && s.CSVDelimiter != "\t" {
		s.CSVDelimiter = ","
	}
	if s.Width < 0 || s.Height < 0 {
		s.Width, s.Height = 0, 0
	}
	var recent []string
	for _, p := range s.Recent {
		if strings.TrimSpace(p) != "" && len(recent) < MaxRecent {
			recent = append(recent, p)
		}
	}
	s.Recent = recent
	return s
}

// Save writes the settings.
func (s *Settings) Save(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "settings.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "settings.json"))
}

// AddRecent puts a file at the top of the recent workbooks. Paths that
// differ only in case are the same file on Windows.
func (s *Settings) AddRecent(path string) {
	list := []string{path}
	for _, p := range s.Recent {
		if !strings.EqualFold(p, path) && len(list) < MaxRecent {
			list = append(list, p)
		}
	}
	s.Recent = list
}

// RemoveRecent takes a file off the recent workbooks (when it is gone).
func (s *Settings) RemoveRecent(path string) {
	var list []string
	for _, p := range s.Recent {
		if !strings.EqualFold(p, path) {
			list = append(list, p)
		}
	}
	s.Recent = list
}
