//go:build windows

package ui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/maussoft/sheet4win/internal/book"
	"github.com/maussoft/sheet4win/internal/csvio"
	"github.com/maussoft/sheet4win/internal/diag"
	"github.com/maussoft/sheet4win/internal/edit"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
	"github.com/rodrigocfd/windigo/x/cosh"
	"github.com/rodrigocfd/windigo/x/winsh"
)

var openTypes = []winsh.COMDLG_FILTERSPEC{
	{Name: "All spreadsheets", Spec: "*.xlsx;*.xlsm;*.csv;*.tsv;*.tab;*.txt;*.numbers"},
	{Name: "Excel workbook (*.xlsx)", Spec: "*.xlsx;*.xlsm"},
	{Name: "CSV, comma separated (*.csv)", Spec: "*.csv"},
	{Name: "Text, tab separated (*.tsv)", Spec: "*.tsv;*.tab;*.txt"},
	{Name: "Apple Numbers (*.numbers)", Spec: "*.numbers"},
	{Name: "All files (*.*)", Spec: "*.*"},
}

// The formats that can be saved, in the order of the Save As list.
var saveFormats = []struct {
	format book.Format
	spec   winsh.COMDLG_FILTERSPEC
}{
	{book.XLSX, winsh.COMDLG_FILTERSPEC{Name: "Excel workbook (*.xlsx)", Spec: "*.xlsx"}},
	{book.CSV, winsh.COMDLG_FILTERSPEC{Name: "CSV, comma separated (*.csv)", Spec: "*.csv"}},
	{book.TSV, winsh.COMDLG_FILTERSPEC{Name: "Text, tab separated (*.tsv)", Spec: "*.tsv"}},
}

func startIn(rel *win.OleReleaser, dlg *winsh.IFileDialog, current string) {
	if current == "" {
		return
	}
	var folder *winsh.IShellItem
	if winsh.SHCreateItemFromParsingName(rel, filepath.Dir(current), &folder) == nil {
		dlg.SetFolder(folder)
	}
}

func dialogResult(rel *win.OleReleaser, dlg *winsh.IFileDialog, owner win.HWND) (string, bool) {
	if ok, _ := dlg.Show(owner); !ok {
		return "", false
	}
	item, err := dlg.GetResult(rel)
	if err != nil {
		return "", false
	}
	path, err := item.GetDisplayName(cosh.SIGDN_FILESYSPATH)
	return path, err == nil && path != ""
}

func openFileDialog(owner win.HWND, current string, types []winsh.COMDLG_FILTERSPEC) (string, bool) {
	rel := win.NewOleReleaser()
	defer rel.Release()
	var dlg *winsh.IFileOpenDialog
	if err := win.CoCreateInstance(rel, &cosh.CLSID_FileOpenDialog, nil, co.CLSCTX_INPROC_SERVER, &dlg); err != nil {
		return "", false
	}
	opts, _ := dlg.GetOptions()
	dlg.SetOptions(opts | cosh.FOS_FORCEFILESYSTEM | cosh.FOS_FILEMUSTEXIST)
	dlg.SetFileTypes(types)
	startIn(rel, &dlg.IFileDialog, current)
	return dialogResult(rel, &dlg.IFileDialog, owner)
}

// saveFileDialog asks for a file name; it returns the path and the index
// of the chosen type. The extension typed wins over the chosen type.
func saveFileDialog(owner win.HWND, current, name string, index int) (string, int, bool) {
	rel := win.NewOleReleaser()
	defer rel.Release()
	var dlg *winsh.IFileSaveDialog
	if err := win.CoCreateInstance(rel, &cosh.CLSID_FileSaveDialog, nil, co.CLSCTX_INPROC_SERVER, &dlg); err != nil {
		return "", 0, false
	}
	types := make([]winsh.COMDLG_FILTERSPEC, len(saveFormats))
	for i, f := range saveFormats {
		types[i] = f.spec
	}
	opts, _ := dlg.GetOptions()
	dlg.SetOptions(opts | cosh.FOS_FORCEFILESYSTEM | cosh.FOS_OVERWRITEPROMPT)
	dlg.SetFileTypes(types)
	dlg.SetFileTypeIndex(index + 1)
	dlg.SetDefaultExtension(saveFormats[index].format.Ext())
	dlg.SetFileName(name)
	startIn(rel, &dlg.IFileDialog, current)
	path, ok := dialogResult(rel, &dlg.IFileDialog, owner)
	if !ok {
		return "", 0, false
	}
	chosen := index
	if i, err := dlg.GetFileTypeIndex(); err == nil && i >= 1 && i <= len(types) {
		chosen = i - 1
	}
	return path, saveIndexFor(path, chosen), true
}

// saveIndexFor is the save format for a file name: by its extension, else
// the chosen one.
func saveIndexFor(path string, chosen int) int {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".xlsx":
		return 0
	case ".csv":
		return 1
	case ".tsv", ".tab":
		return 2
	}
	return chosen
}

// newWorkbook starts an empty workbook.
func (a *App) newWorkbook() {
	a.setDoc(edit.New(sheet.New()), "", book.XLSX, csvio.Info{})
}

// setDoc shows a workbook.
func (a *App) setDoc(d *edit.Doc, path string, f book.Format, info csvio.Info) {
	if a.grid.ed.active() {
		a.grid.ed.close()
	}
	a.doc = d
	a.path, a.fileFmt, a.csvInfo, a.warned = path, f, info, false
	a.si = 0
	a.views = map[*sheet.Sheet]view{}
	a.clip = nil
	a.grid.Reset()
	a.refresh()
}

// confirmSave asks to save changes; it returns false to cancel.
func (a *App) confirmSave() bool {
	if a.grid.ed.active() && !a.commitEdit(0, 0) {
		return false
	}
	if !a.doc.Modified() {
		return true
	}
	ret, _ := a.wnd.Hwnd().MessageBox(fmt.Sprintf("Do you want to save changes to %s?", a.name()), appName,
		co.MB_YESNOCANCEL|co.MB_ICONEXCLAMATION)
	switch ret {
	case co.ID_YES:
		return a.save()
	case co.ID_NO:
		return true
	}
	return false
}

func (a *App) openDialog() {
	if !a.confirmSave() {
		return
	}
	if path, ok := openFileDialog(a.wnd.Hwnd(), a.path, openTypes); ok {
		a.open(path)
	}
}

// open reads a workbook.
func (a *App) open(path string) bool {
	logged := diag.File("open", path)
	restore := waitCursor()
	data, err := os.ReadFile(path)
	if err != nil {
		restore()
		if os.IsNotExist(err) {
			a.cfg.RemoveRecent(path)
		}
		logged(err)
		a.fileError("open", path, err)
		return false
	}
	d, err := book.Read(path, data)
	restore()
	logged(err)
	switch {
	case errors.Is(err, csvio.ErrTruncated):
		a.wnd.Hwnd().MessageBox(fmt.Sprintf("%s has more rows or columns than a sheet holds (%d rows, %d columns). The rest was not loaded.",
			filepath.Base(path), sheet.MaxRows, sheet.MaxCols), appName, co.MB_ICONEXCLAMATION)
	case errors.Is(err, book.ErrNumbers):
		a.wnd.Hwnd().MessageBox(sentence(err), appName, co.MB_ICONINFORMATION)
		return false
	case err != nil:
		a.fileError("open", path, err)
		return false
	}
	path, f := path, d.Format
	if f == book.CSV || f == book.TSV {
		a.widenForNumbers(d.WB.Sheets[0], d.WB)
	}
	if !f.Writable() {
		path = "" // saving asks for a new name
	}
	a.setDoc(edit.New(d.WB), path, f, d.CSV)
	if path != "" {
		a.cfg.AddRecent(path)
	}
	if len(a.doc.E.Circular) > 0 {
		a.sb.SetText("Circular reference: "+a.circularText(), "")
	}
	return true
}

// widenForNumbers widens the columns of a sheet read from CSV whose
// numbers or dates would show as ####, as Excel does when it opens one.
// The widths are part of the file as read, not an edit.
func (a *App) widenForNumbers(s *sheet.Sheet, wb *sheet.Workbook) {
	hdc, _, _ := procGetDC.Call(uintptr(a.grid.Hwnd()))
	defer procReleaseDC.Call(uintptr(a.grid.Hwnd()), hdc)
	scale := float64(screenDpi()) / 72
	widest := map[int]int32{}
	s.Each(func(at sheet.Addr, c *sheet.Cell) {
		if c.Value.Kind != sheet.Number {
			return
		}
		old, _, _ := procSelectObject.Call(hdc, a.grid.font(wb.Style(c.Style)))
		widest[at.Col] = max(widest[at.Col], textWidth(hdc, book.Shown(wb, *c)))
		procSelectObject.Call(hdc, old)
	})
	for col, w := range widest {
		need := math.Ceil((float64(w) + float64(px(8))) / scale)
		if need > s.ColWidth(col) {
			s.ColWidths[col] = min(need, 255*5.25)
		}
	}
}

func (a *App) circularText() string {
	c := a.doc.E.Circular[0]
	name := ""
	if len(a.doc.WB.Sheets) > 1 {
		name = a.doc.WB.Sheets[c.Sheet].Name + "!"
	}
	return name + c.Addr.String()
}

// start handles the command line.
func (a *App) start(opts Options) {
	if opts.Demo {
		a.openDemo()
		return
	}
	if opts.Path == "" {
		return
	}
	path := opts.Path
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		ret, _ := a.wnd.Hwnd().MessageBox(fmt.Sprintf("Cannot find %s.\n\nDo you want to create a new file?", path),
			appName, co.MB_YESNO|co.MB_ICONEXCLAMATION)
		if ret == co.ID_YES {
			f := book.FormatOf(path, nil)
			if !f.Writable() {
				f = book.XLSX
			}
			a.path, a.fileFmt = path, f
			a.updateTitle()
		}
		return
	}
	a.open(path)
}

func (a *App) save() bool {
	if a.path == "" || !a.fileFmt.Writable() {
		return a.saveAs("")
	}
	return a.write(a.path, a.fileFmt)
}

// saveAs asks for a name; format preselects a type ("" keeps the current).
func (a *App) saveAs(format book.Format) bool {
	if a.grid.ed.active() && !a.commitEdit(0, 0) {
		return false
	}
	if format == "" {
		format = a.fileFmt
	}
	index := 0
	for i, f := range saveFormats {
		if f.format == format {
			index = i
		}
	}
	name := strings.TrimSuffix(a.name(), filepath.Ext(a.name()))
	path, chosen, ok := saveFileDialog(a.wnd.Hwnd(), a.path, name, index)
	if !ok {
		return false
	}
	f := saveFormats[chosen].format
	if f != a.fileFmt {
		a.warned = false
	}
	if !a.write(path, f) {
		return false
	}
	a.path, a.fileFmt = path, f
	a.cfg.AddRecent(path)
	a.updateTitle()
	return true
}

// write saves the workbook in a format, after warning about what the
// format cannot keep.
func (a *App) write(path string, f book.Format) bool {
	if a.grid.ed.active() && !a.commitEdit(0, 0) {
		return false
	}
	if lost := book.Lossy(a.doc.WB, f); len(lost) > 0 && !a.warned {
		msg := fmt.Sprintf("%s keeps the values as they are shown, but %s.\n\nSave as %s anyway?",
			strings.ToUpper(f.Ext()), joinAnd(lost), strings.ToUpper(f.Ext()))
		if f == book.XLSX {
			msg = fmt.Sprintf("This workbook has content that %s does not know. When it is saved, %s.\n\nSave it anyway?", appName, joinAnd(lost))
		}
		ret, _ := a.wnd.Hwnd().MessageBox(msg, appName, co.MB_YESNO|co.MB_ICONEXCLAMATION)
		if ret != co.ID_YES {
			return false
		}
		a.warned = true
	}
	info := a.csvInfo
	if f == book.CSV && a.fileFmt != book.CSV {
		info = csvio.Info{Delimiter: rune(a.cfg.CSVDelimiter[0])}
	}
	logged := diag.File("save", path)
	restore := waitCursor()
	data, err := book.Write(a.doc.WB, f, a.si, info)
	if err == nil {
		err = writeFileAtomic(path, data)
	}
	restore()
	logged(err)
	if err != nil {
		a.fileError("save", path, err)
		return false
	}
	a.doc.MarkSaved()
	a.updateTitle()
	return true
}

// joinAnd joins "a", "b" and "c" as "a, b and c".
func joinAnd(list []string) string {
	switch len(list) {
	case 0:
		return ""
	case 1:
		return list[0]
	}
	return strings.Join(list[:len(list)-1], ", ") + " and " + list[len(list)-1]
}

// writeFileAtomic writes a new file next to the old one and swaps them.
func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".n4w-tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return os.WriteFile(path, data, 0o644)
	}
	return nil
}
