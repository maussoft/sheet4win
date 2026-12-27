// Command sheet4win is a small spreadsheet for Windows that reads and
// writes Excel workbooks, CSV and TSV files.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"

	"github.com/maussoft/sheet4win/internal/diag"
	"github.com/maussoft/sheet4win/internal/ui"
	"github.com/maussoft/sheet4win/internal/update"
	"github.com/rodrigocfd/windigo/co"
	wui "github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// version is set at build time by release.sh (-ldflags -X main.version=...).
var version = "dev"

func main() {
	runtime.LockOSThread() // the Win32 GUI is single-threaded
	diag.Start("sheet4win", version, update.Verify)

	defer func() {
		if r := recover(); r != nil {
			diag.Crash(r, debug.Stack())
			report := fmt.Sprintf("%v\n\n%s", r, debug.Stack())
			// Also in a file: the dialog cuts long traces off.
			log := filepath.Join(os.TempDir(), "sheet4win-crash.log")
			if os.WriteFile(log, []byte(report), 0o644) == nil {
				report = "The details are in " + log + ".\n\n" + report
			}
			wui.MsgError(nil, "sheet4win", "sheet4win crashed", report)
			os.Exit(2)
		}
	}()

	// COM is needed for the file dialogs.
	win.CoInitializeEx(co.COINIT_APARTMENTTHREADED | co.COINIT_DISABLE_OLE1DDE)
	defer win.CoUninitialize()

	// The file to open; a path with spaces may come in pieces. "--demo" opens
	// a workbook that is made up, for screenshots.
	opts := ui.Options{Path: strings.Join(os.Args[1:], " ")}
	if opts.Path == "--demo" || opts.Path == "/demo" {
		opts = ui.Options{Demo: true}
	}
	diag.Exit(ui.Run(version, opts))
}
