//go:build windows

package ui

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/maussoft/sheet4win/internal/book"
	"github.com/maussoft/sheet4win/internal/config"
	"github.com/maussoft/sheet4win/internal/csvio"
	"github.com/maussoft/sheet4win/internal/edit"
	"github.com/maussoft/sheet4win/internal/formula"
	"github.com/maussoft/sheet4win/internal/numfmt"
	"github.com/maussoft/sheet4win/internal/rules"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

const (
	appName  = "sheet4win"
	repoURL  = "https://github.com/maussoft/sheet4win"
	author   = "Maussoft B.V."
	untitled = "Book1"
	iconId   = 1 // RT_GROUP_ICON "#1" in winres/winres.json
)

// Commands of the toolbars, the menus and the keyboard.
const (
	cmdNew uint16 = 0x9000 + iota
	cmdNewWindow
	cmdOpen
	cmdSave
	cmdSaveAs
	cmdSaveXLSX
	cmdSaveCSV
	cmdSaveTSV
	cmdExit
	cmdUndo
	cmdRedo
	cmdCut
	cmdCopy
	cmdPaste
	cmdPasteValues
	cmdClear
	cmdClearFormats
	cmdClearAll
	cmdFillDown
	cmdFillRight
	cmdSelectAll
	cmdFind
	cmdFindNext
	cmdReplace
	cmdGoTo
	cmdBold
	cmdItalic
	cmdUnderline
	cmdStrike
	cmdGrow
	cmdShrink
	cmdTextColor
	cmdFillColor
	cmdBorders
	cmdAlignLeft
	cmdAlignCenter
	cmdAlignRight
	cmdAlignTop
	cmdAlignMiddle
	cmdAlignBottom
	cmdWrap
	cmdMerge
	cmdUnmerge
	cmdCurrency
	cmdPercent
	cmdThousands
	cmdMoreDecimals
	cmdFewerDecimals
	cmdInsertRows
	cmdInsertCols
	cmdDeleteRows
	cmdDeleteCols
	cmdInsertCells // Ctrl++: rows or columns, by the selection
	cmdDeleteCells
	cmdColWidth
	cmdAutofit
	cmdRowHeight
	cmdHideRows
	cmdUnhideRows
	cmdHideCols
	cmdUnhideCols
	cmdInsertSheet
	cmdDeleteSheet
	cmdRenameSheet
	cmdDuplicateSheet
	cmdSheetLeft
	cmdSheetRight
	cmdHideSheet
	cmdUnhideSheet
	cmdSortAsc
	cmdSortDesc
	cmdAutoSum
	cmdFreeze
	cmdUnfreeze
	cmdRecalc
	cmdDate
	cmdTime
	cmdZoomIn
	cmdZoomOut
	cmdZoom100
	cmdStatusBar
	cmdHelp
	cmdUpdate
	cmdAbout
	cmdMenu0 // cmdMenu0+i opens menu i of the menu row
	cmdMenu1
	cmdMenu2
	cmdMenu3
	cmdMenu4
	cmdMenu5
	cmdMenu6
	cmdRecent // cmdRecent+i opens recent file i
	cmdLast   = cmdRecent + config.MaxRecent
)

// Menu item IDs for the dropdown menus, which return their choice.
const (
	menuBase    = 0xA000
	menuColor   = menuBase + 0x100  // the text and fill colours, see colorItems
	menuBorder  = menuBase + 0x200  // + 1 + index in borderNames
	menuPen     = menuBorder + 0x40 // the colours of the border pen, see colorItems
	menuLine    = menuBorder + 0x80 // + the line style of the border pen
	menuNumFmt  = menuBase + 0x300
	menuSum     = menuBase + 0x400
	menuZoom    = menuBase + 0x500
	menuClearCl = menuBase + 0x600
)

// App is the main window with its workbook.
type App struct {
	wnd     *ui.Main
	tb      *Toolbar
	fb      *FormulaBar
	grid    *Grid
	tabs    *SheetTabs
	sb      *StatusBar
	cfg     *config.Settings
	cfgDir  string
	demo    bool // keep no settings, see demo.go
	version string

	doc     *edit.Doc
	si      int // the active sheet
	path    string
	fileFmt book.Format
	csvInfo csvio.Info
	title   string
	warned  bool // the user agreed to lose what the format cannot keep

	clip    *edit.Clip // the last copy or cut
	clipSeq uint32     // the clipboard sequence number after it

	textColor, fillColor uint32
	pen                  sheet.Border // the line style and colour of the borders that are set
	penAt                penAt
	editSheet            int // the sheet of the cell being edited
	updating             bool

	rules      *rules.Rules // of rulesSheet, see rulesOf
	rulesSheet *sheet.Sheet

	find  findState
	views map[*sheet.Sheet]view // where each sheet was scrolled to
}

// Options are the command line arguments.
type Options struct {
	Path string
	Demo bool // open with a workbook that is made up, and keep no settings
}

// Run shows the main window and returns the exit code.
func Run(version string, opts Options) int {
	a := &App{version: version, demo: opts.Demo, fillColor: noFill, pen: sheet.Border{Line: sheet.BorderThin}, penAt: penAt{si: -1}, views: map[*sheet.Sheet]view{}}
	a.cfg = config.Default()
	if !a.demo {
		a.cfgDir, _ = config.Dir()
		a.cfg = config.Load(a.cfgDir)
	}
	a.doc = edit.New(sheet.New())
	a.fileFmt = book.XLSX
	initTheme()

	a.wnd = ui.NewMain(ui.OptsMain().
		Title(untitled + " - " + appName).
		ClassIconId(iconId).
		ClassBrush(win.HBRUSH(0)).
		AccelTable(accelerators()).
		Size(ui.Dpi(1100, 720)).
		Center(true).
		CmdShow(a.showCommand()).
		Style(co.WS_OVERLAPPEDWINDOW | co.WS_CLIPCHILDREN))
	a.tb = newToolbar(a.wnd)
	a.fb = newFormulaBar(a, a.wnd)
	a.grid = newGrid(a, a.wnd)
	a.tabs = newSheetTabs(a, a.wnd)
	a.sb = newStatusBar(a.wnd)
	a.events(opts)
	return a.wnd.RunAsMain()
}

func accelerators() win.HACCEL {
	const ctrl = co.ACCELF_VIRTKEY | co.ACCELF_CONTROL
	const ctrlShift = ctrl | co.ACCELF_SHIFT
	const alt = co.ACCELF_VIRTKEY | co.ACCELF_ALT
	const shift = co.ACCELF_VIRTKEY | co.ACCELF_SHIFT
	key := func(k byte) co.VK { return co.VK(k) }
	h, _ := win.CreateAcceleratorTable(
		win.ACCEL{FVirt: ctrl, Key: key('N'), Cmd: cmdNew},
		win.ACCEL{FVirt: ctrlShift, Key: key('N'), Cmd: cmdNewWindow},
		win.ACCEL{FVirt: ctrl, Key: key('O'), Cmd: cmdOpen},
		win.ACCEL{FVirt: ctrl, Key: key('S'), Cmd: cmdSave},
		win.ACCEL{FVirt: ctrlShift, Key: key('S'), Cmd: cmdSaveAs},
		win.ACCEL{FVirt: co.ACCELF_VIRTKEY, Key: co.VK_F12, Cmd: cmdSaveAs},
		win.ACCEL{FVirt: ctrl, Key: key('W'), Cmd: cmdExit},
		win.ACCEL{FVirt: ctrl, Key: key('Z'), Cmd: cmdUndo},
		win.ACCEL{FVirt: ctrl, Key: key('Y'), Cmd: cmdRedo},
		win.ACCEL{FVirt: ctrl, Key: key('X'), Cmd: cmdCut},
		win.ACCEL{FVirt: ctrl, Key: key('C'), Cmd: cmdCopy},
		win.ACCEL{FVirt: ctrl, Key: key('V'), Cmd: cmdPaste},
		win.ACCEL{FVirt: ctrlShift, Key: key('V'), Cmd: cmdPasteValues},
		win.ACCEL{FVirt: ctrl, Key: key('D'), Cmd: cmdFillDown},
		win.ACCEL{FVirt: ctrl, Key: key('R'), Cmd: cmdFillRight},
		win.ACCEL{FVirt: ctrl, Key: key('A'), Cmd: cmdSelectAll},
		win.ACCEL{FVirt: ctrl, Key: key('F'), Cmd: cmdFind},
		win.ACCEL{FVirt: co.ACCELF_VIRTKEY, Key: co.VK_F3, Cmd: cmdFindNext},
		win.ACCEL{FVirt: ctrl, Key: key('H'), Cmd: cmdReplace},
		win.ACCEL{FVirt: ctrl, Key: key('G'), Cmd: cmdGoTo},
		win.ACCEL{FVirt: co.ACCELF_VIRTKEY, Key: co.VK_F5, Cmd: cmdGoTo},
		win.ACCEL{FVirt: ctrl, Key: key('B'), Cmd: cmdBold},
		win.ACCEL{FVirt: ctrl, Key: key('I'), Cmd: cmdItalic},
		win.ACCEL{FVirt: ctrl, Key: key('U'), Cmd: cmdUnderline},
		win.ACCEL{FVirt: ctrl, Key: key('5'), Cmd: cmdStrike},
		win.ACCEL{FVirt: ctrlShift, Key: co.VK_OEM_PERIOD, Cmd: cmdGrow},
		win.ACCEL{FVirt: ctrlShift, Key: co.VK_OEM_COMMA, Cmd: cmdShrink},
		win.ACCEL{FVirt: ctrlShift, Key: key('5'), Cmd: cmdPercent},
		win.ACCEL{FVirt: ctrlShift, Key: key('4'), Cmd: cmdCurrency},
		win.ACCEL{FVirt: ctrlShift, Key: key('1'), Cmd: cmdThousands},
		win.ACCEL{FVirt: ctrl, Key: co.VK_OEM_PLUS, Cmd: cmdInsertCells},
		win.ACCEL{FVirt: ctrlShift, Key: co.VK_OEM_PLUS, Cmd: cmdInsertCells},
		win.ACCEL{FVirt: ctrl, Key: co.VK_ADD, Cmd: cmdInsertCells},
		win.ACCEL{FVirt: ctrl, Key: co.VK_OEM_MINUS, Cmd: cmdDeleteCells},
		win.ACCEL{FVirt: ctrl, Key: co.VK_SUBTRACT, Cmd: cmdDeleteCells},
		win.ACCEL{FVirt: ctrl, Key: co.VK_OEM_1, Cmd: cmdDate},
		win.ACCEL{FVirt: ctrlShift, Key: co.VK_OEM_1, Cmd: cmdTime},
		win.ACCEL{FVirt: alt, Key: co.VK_OEM_PLUS, Cmd: cmdAutoSum},
		win.ACCEL{FVirt: co.ACCELF_VIRTKEY, Key: co.VK_F9, Cmd: cmdRecalc},
		win.ACCEL{FVirt: shift, Key: co.VK_F11, Cmd: cmdInsertSheet},
		win.ACCEL{FVirt: co.ACCELF_VIRTKEY, Key: co.VK_F1, Cmd: cmdHelp},
		win.ACCEL{FVirt: co.ACCELF_VIRTKEY, Key: co.VK_F10, Cmd: cmdMenu0},
		win.ACCEL{FVirt: alt, Key: key('F'), Cmd: cmdMenu0},
		win.ACCEL{FVirt: alt, Key: key('E'), Cmd: cmdMenu1},
		win.ACCEL{FVirt: alt, Key: key('V'), Cmd: cmdMenu2},
		win.ACCEL{FVirt: alt, Key: key('I'), Cmd: cmdMenu3},
		win.ACCEL{FVirt: alt, Key: key('O'), Cmd: cmdMenu4},
		win.ACCEL{FVirt: alt, Key: key('D'), Cmd: cmdMenu5},
		win.ACCEL{FVirt: alt, Key: key('H'), Cmd: cmdMenu6},
	)
	return h
}

const wmStart = co.WM(wmUser + 100)

func (a *App) events(opts Options) {
	on := a.wnd.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		a.restoreWindow()
		procDragAcceptFiles.Call(uintptr(a.wnd.Hwnd()), 1)
		a.applyTheme()
		a.tb.OnCommand = a.command
		a.tb.OnDrop = a.dropdown
		a.tb.OnMenu = a.menuBar
		a.tb.OnCombo = a.comboChanged
		a.layout()
		a.wnd.Hwnd().PostMessage(wmStart, 0, 0)
		return 0
	})
	on.Wm(wmStart, func(_ ui.Wm) uintptr {
		a.grid.Hwnd().SetFocus()
		a.start(opts)
		a.refresh()
		return 0
	})
	on.WmSize(func(p ui.WmSize) {
		if p.Request() != co.SIZE_REQ_MINIMIZED {
			a.layout()
		}
	})
	on.WmEraseBkgnd(func(_ ui.WmEraseBkgnd) int { return 1 })
	on.WmSetFocus(func(_ ui.WmSetFocus) {
		if a.grid.ed.active() {
			a.grid.ed.focus()
		} else {
			a.grid.Hwnd().SetFocus()
		}
	})
	on.WmActivate(func(p ui.WmActivate) {
		if p.Event() != co.WA_INACTIVE && !p.IsMinimized() {
			a.redraw()
		}
	})
	on.WmClose(func() {
		if !a.confirmSave() {
			return
		}
		a.saveSettings()
		a.closeFind()
		a.wnd.Hwnd().DestroyWindow()
	})
	on.Wm(co.WM_QUERYENDSESSION, func(_ ui.Wm) uintptr {
		if a.confirmSave() {
			a.saveSettings()
			return 1
		}
		return 0
	})
	on.WmDropFiles(func(p ui.WmDropFiles) {
		files, err := p.HDrop().DragQueryFile()
		p.HDrop().DragFinish()
		if err != nil || len(files) == 0 {
			return
		}
		procSetForegroundWindow.Call(uintptr(a.wnd.Hwnd()))
		if a.confirmSave() {
			a.open(files[0])
		}
	})
	on.WmGetMinMaxInfo(func(p ui.WmGetMinMaxInfo) {
		p.Info().PtMinTrackSize = win.POINT{X: int32(ui.DpiX(480)), Y: int32(ui.DpiY(320))}
	})
	for _, msg := range []co.WM{wmSettingChange, co.WM_SYSCOLORCHANGE, co.WM_THEMECHANGED} {
		on.Wm(msg, func(p ui.Wm) uintptr {
			if loadTheme() || p.Msg != wmSettingChange {
				a.applyTheme()
			}
			return a.wnd.Hwnd().DefWindowProc(p.Msg, p.WParam, p.LParam)
		})
	}
	// Enter and Esc in the combo boxes of the toolbar come here through
	// IsDialogMessage.
	on.WmCommandAccelMenu(uint16(co.ID_OK), func() { a.comboEnter() })
	on.WmCommandAccelMenu(uint16(co.ID_CANCEL), func() {
		a.selectionChanged()
		a.grid.Hwnd().SetFocus()
	})
	on.Wm(findMsg(), func(p ui.Wm) uintptr {
		a.findMessage(p.LParam)
		return 0
	})
	for id := cmdNew; id < cmdLast; id++ {
		on.WmCommandAccelMenu(id, func() { a.command(id) })
	}
}

func (a *App) layout() {
	rc, _ := a.wnd.Hwnd().GetClientRect()
	y := int32(0)
	place := func(h win.HWND, height int32) {
		h.SetWindowPos(0, win.POINT{X: 0, Y: y}, win.SIZE{Cx: rc.Right, Cy: max(height, 0)}, co.SWP_NOZORDER|co.SWP_NOACTIVATE)
		y += height
	}
	place(a.tb.Hwnd(), a.tb.Height())
	place(a.fb.Hwnd(), a.fb.Height())
	bottom := a.tabs.Height()
	if a.cfg.StatusBar {
		bottom += a.sb.Height()
	}
	place(a.grid.Hwnd(), rc.Bottom-y-bottom)
	place(a.tabs.Hwnd(), a.tabs.Height())
	if a.cfg.StatusBar {
		a.sb.Hwnd().ShowWindow(co.SW_SHOW)
		place(a.sb.Hwnd(), a.sb.Height())
	} else {
		a.sb.Hwnd().ShowWindow(co.SW_HIDE)
	}
}

// sheet is the active sheet.
func (a *App) sheet() *sheet.Sheet {
	if a.si >= len(a.doc.WB.Sheets) {
		a.si = len(a.doc.WB.Sheets) - 1
	}
	return a.doc.WB.Sheets[a.si]
}

// refresh shows the workbook again after it changed.
func (a *App) refresh() {
	if a.si >= len(a.doc.WB.Sheets) {
		a.si = len(a.doc.WB.Sheets) - 1
	}
	if a.sheet().State != sheet.Visible {
		if a.si = max(a.visibleSheet(a.si, 1), a.visibleSheet(a.si, -1)); a.si < 0 {
			a.si = 0
		}
	}
	a.rules = nil
	a.grid.updateScroll()
	invalidate(a.grid.Hwnd())
	a.tabs.Show()
	a.updateTitle()
	a.selectionChanged()
}

func (a *App) switchSheet(i int) {
	if i < 0 || i >= len(a.doc.WB.Sheets) || i == a.si {
		return
	}
	if a.grid.ed.active() && !a.pointing() {
		if !a.commitEdit(0, 0) {
			return
		}
	}
	// Remember where each sheet was.
	a.views[a.sheet()] = view{a.grid.top, a.grid.left, a.grid.cur, a.grid.ext}
	a.si = i
	if v, ok := a.views[a.sheet()]; ok {
		a.grid.top, a.grid.left, a.grid.cur, a.grid.ext = v.top, v.left, v.cur, v.ext
		a.grid.updateScroll()
		a.grid.changed()
	} else {
		a.grid.Reset()
	}
	a.tabs.Show()
	if a.grid.ed.active() {
		a.grid.ed.place()
	}
}

// pointing tells whether a formula is being edited on another sheet,
// whose cells are being pointed at.
func (a *App) pointing() bool {
	return a.grid.ed.active() && a.grid.ed.canPoint()
}

// pointSheet is the sheet name for references made by pointing: empty on
// the sheet of the edited cell.
func (a *App) pointSheet() string {
	if a.si == a.editSheet {
		return ""
	}
	return a.sheet().Name
}

type view struct {
	top, left int
	cur, ext  sheet.Addr
}

// selectionChanged updates the formula bar, the toolbar and the status
// bar for the selection.
func (a *App) selectionChanged() {
	g := a.grid
	if !g.ed.active() {
		text, other := a.doc.BarText(a.si, g.active())
		a.fb.setGrey(other)
		a.fb.SetText(text)
	}
	sel := g.sel()
	name := g.active().String()
	if g.drag == dragCells && !g.oneCell() || g.drag == dragRows || g.drag == dragCols {
		name = fmt.Sprintf("%dR x %dC", sel.Rows(), sel.Cols())
	}
	a.fb.SetName(name)
	a.updateFormat()
	a.updateStatus()
}

func (a *App) updateStatus() {
	mode := "Ready"
	if a.grid.ed.active() {
		mode = "Edit"
		if a.grid.ed.enterMode {
			mode = "Enter"
		}
		if a.grid.ed.ptStart >= 0 {
			mode = "Point"
		}
	}
	var right []string
	sel := a.grid.sel()
	if sel.Rows()*sel.Cols() > 1 || sel.Rows() > 1 {
		st := a.doc.Stats(a.si, sel)
		if st.Numbers > 0 {
			right = append(right, "Average: "+a.shown(st.Average()))
		}
		if st.Count > 1 {
			right = append(right, "Count: "+strconv.Itoa(st.Count))
		}
		if st.Numbers > 0 {
			right = append(right, "Sum: "+a.shown(st.Sum))
		}
	}
	right = append(right, fmt.Sprintf("%d%%", int(math.Round(a.grid.zoom*100))))
	if hint := a.cellHint(); hint != "" && !a.grid.ed.active() {
		mode = hint
	}
	a.sb.SetText(mode, strings.Join(right, "     "))
}

// shown formats a number of the status bar in the active cell's format.
func (a *App) shown(f float64) string {
	format := a.doc.WB.CellStyle(a.sheet(), a.grid.active()).NumFmt
	if format == "" || numfmt.IsText(format) {
		return sheet.FormatGeneral(f)
	}
	return strings.TrimSpace(numfmt.FormatNumber(f, format, a.doc.WB.Date1904).Text)
}

// updateFormat sets the toolbar from the active cell.
func (a *App) updateFormat() {
	a.updating = true
	defer func() { a.updating = false }()
	st := a.doc.WB.CellStyle(a.sheet(), a.grid.active())
	a.tb.SetChecked(cmdBold, st.Bold)
	a.tb.SetChecked(cmdItalic, st.Italic)
	a.tb.SetChecked(cmdUnderline, st.Underline)
	a.tb.SetChecked(cmdStrike, st.Strike)
	a.tb.SetChecked(cmdAlignLeft, st.HAlign == sheet.AlignLeft)
	a.tb.SetChecked(cmdAlignCenter, st.HAlign == sheet.AlignCenter)
	a.tb.SetChecked(cmdAlignRight, st.HAlign == sheet.AlignRight)
	a.tb.SetChecked(cmdWrap, st.Wrap)
	a.textColor, a.fillColor = 0x000000, noFill
	if c, ok := rgb(st.Color); ok {
		a.textColor = c
	}
	if c, ok := rgb(st.Fill); ok {
		a.fillColor = c
	}
	a.tb.SetSwatch(cmdTextColor, a.textColor)
	a.tb.SetSwatch(cmdFillColor, a.fillColor)
	a.syncPen()
	a.updateBorderSwatch()
	_, merged := a.sheet().MergeAt(a.grid.cur)
	a.tb.SetChecked(cmdMerge, merged)
	a.tb.SetChecked(cmdFreeze, a.sheet().FrozenRows > 0 || a.sheet().FrozenCols > 0)
	if c := a.tb.Combo(comboFont); c != 0 && procGetFocusHwnd() != c && !isChildOf(procGetFocusHwnd(), c) {
		setComboText(c, st.FontName())
	}
	if c := a.tb.Combo(comboSize); c != 0 && procGetFocusHwnd() != c && !isChildOf(procGetFocusHwnd(), c) {
		setComboText(c, strconv.FormatFloat(st.FontSize(), 'f', -1, 64))
	}
	if c := a.tb.Combo(comboNumFmt); c != 0 && procGetFocusHwnd() != c && !isChildOf(procGetFocusHwnd(), c) {
		name := st.NumFmt
		for _, f := range numberFormats {
			if f.format == st.NumFmt {
				name = f.name
			}
		}
		setComboText(c, name)
	}
	a.tb.SetEnabled(cmdUndo, a.doc.CanUndo())
	a.tb.SetEnabled(cmdRedo, a.doc.CanRedo())
}

func isChildOf(h, parent win.HWND) bool {
	p, err := h.GetParent()
	return err == nil && p == parent
}

func setComboText(h win.HWND, s string) {
	if windowText(h) != s {
		setWindowText(h, s)
	}
}

// ---- editing a cell ----

// startEdit opens the cell editor: with the cell's text when keep is
// set, else with text.
func (a *App) startEdit(text string, keep, enterMode bool) {
	g := a.grid
	if g.ed.active() {
		return
	}
	if keep {
		text = a.doc.EditText(a.si, g.active())
	}
	a.editSheet = a.si
	g.scrollTo(g.cur)
	g.ed.open(text, enterMode)
	a.fb.SetText(text)
	a.updateStatus()
	invalidate(g.Hwnd())
}

// editChanged is called when the text of the cell editor or the formula
// bar changes: the other one follows.
func (a *App) editChanged(text string, from win.HWND) {
	g := a.grid
	if from == a.fb.edit {
		// The braces around an array formula are not part of it.
		if strings.HasPrefix(text, "{=") {
			text = strings.TrimSuffix(text[1:], "}")
		}
		if !g.ed.active() {
			a.editSheet = a.si
			g.ed.open(text, false)
			a.fb.edit.SetFocus()
		} else {
			g.ed.setText(text)
		}
		g.ed.ptStart = -1
	} else {
		a.fb.SetText(text)
		g.ed.place()
	}
	a.updateStatus()
	invalidate(g.Hwnd())
}

// editText is the text being edited, with \n line breaks.
func (a *App) editText() string {
	return strings.ReplaceAll(a.grid.ed.text(), "\r\n", "\n")
}

// commitEdit stores the text being edited in the cell and moves the
// selection by dr, dc. It returns false when the text is not stored (a
// formula with an error), and editing goes on.
func (a *App) commitEdit(dr, dc int) bool {
	g := a.grid
	if !g.ed.active() {
		a.advance(dr, dc)
		return true
	}
	text := a.editText()
	if a.si != a.editSheet { // pointing at another sheet: back to the cell
		a.switchSheetKeepEdit(a.editSheet)
	}
	version := a.doc.Version()
	if err := a.doc.Input(a.si, g.active(), text); err != nil {
		a.wnd.Hwnd().MessageBox(err.Error(), appName, co.MB_ICONEXCLAMATION)
		g.ed.focus()
		return false
	}
	if !a.checkInput(g.active(), version) {
		g.ed.focus()
		return false
	}
	g.ed.close()
	a.grid.Hwnd().SetFocus()
	a.afterChange()
	a.advance(dr, dc)
	return true
}

// commitRange stores the text in every selected cell (Ctrl+Enter), or as one
// array formula for all of them (Ctrl+Shift+Enter).
func (a *App) commitRange(array bool) {
	g := a.grid
	text := a.editText()
	input := a.doc.InputRange
	if array {
		input = a.doc.InputArray
	}
	if err := input(a.si, g.sel(), text); err != nil {
		a.wnd.Hwnd().MessageBox(err.Error(), appName, co.MB_ICONEXCLAMATION)
		return
	}
	g.ed.close()
	g.Hwnd().SetFocus()
	a.afterChange()
}

func (a *App) cancelEdit() {
	if a.si != a.editSheet {
		a.switchSheetKeepEdit(a.editSheet)
	}
	a.grid.ed.close()
	a.grid.Hwnd().SetFocus()
	a.selectionChanged()
}

func (a *App) switchSheetKeepEdit(i int) {
	a.views[a.sheet()] = view{a.grid.top, a.grid.left, a.grid.cur, a.grid.ext}
	a.si = i
	if v, ok := a.views[a.sheet()]; ok {
		a.grid.top, a.grid.left, a.grid.cur, a.grid.ext = v.top, v.left, v.cur, v.ext
	}
	a.grid.updateScroll()
	a.tabs.Show()
}

// nextIn is the cell after c in a range, down (or up) its columns or along
// its rows, starting again at the end.
func nextIn(r sheet.Range, c sheet.Addr, dr, dc int) sheet.Addr {
	rows, cols := r.Rows(), r.Cols()
	row, col := c.Row-r.From.Row, c.Col-r.From.Col
	n := rows * cols
	if dr != 0 {
		i := (col*rows + row + dr + n) % n
		row, col = i%rows, i/rows
	} else {
		i := (row*cols + col + dc + n) % n
		row, col = i/cols, i%cols
	}
	return sheet.Addr{Row: r.From.Row + row, Col: r.From.Col + col}
}

// advance moves the active cell after Enter or Tab: within the
// selection when it has more than one cell, as in Excel.
func (a *App) advance(dr, dc int) {
	g := a.grid
	if dr == 0 && dc == 0 {
		return
	}
	if !g.oneCell() && !g.fullCols() && !g.fullRows() {
		c := nextIn(g.sel(), g.active(), dr, dc)
		// Merged cells are visited once, at their first cell.
		for g.cellAt(c) != c {
			c = nextIn(g.sel(), c, dr, dc)
		}
		g.moveInSel(c)
		return
	}
	g.Select(g.step(g.cur, dr, dc))
}

// afterChange shows the result of a change to the workbook.
func (a *App) afterChange() {
	if a.clip != nil && a.clip.Cut {
		a.clip = nil
	}
	a.refresh()
}

// ---- commands ----

// focusedEdit is the edit box with the focus, if any (the cell editor,
// the formula bar, the name box or a combo box).
func (a *App) focusedEdit() win.HWND {
	f := procGetFocusHwnd()
	cls, _ := f.GetClassName()
	if strings.EqualFold(cls, "Edit") {
		return f
	}
	return 0
}

func (a *App) command(id uint16) {
	if id >= cmdRecent && id < cmdLast {
		i := int(id - cmdRecent)
		if i < len(a.cfg.Recent) && a.confirmSave() {
			a.open(a.cfg.Recent[i])
		}
		return
	}
	if id >= cmdMenu0 && id <= cmdMenu6 {
		a.tb.ShowMenu(int(id - cmdMenu0))
		return
	}
	g := a.grid
	si := a.si
	sel := g.sel()
	// Clipboard and undo keys work on the text in an edit box.
	if e := a.focusedEdit(); e != 0 {
		switch id {
		case cmdCut:
			e.SendMessage(co.WM_CUT, 0, 0)
			return
		case cmdCopy:
			e.SendMessage(co.WM_COPY, 0, 0)
			return
		case cmdPaste, cmdPasteValues:
			e.SendMessage(co.WM_PASTE, 0, 0)
			return
		case cmdUndo:
			e.SendMessage(co.WM_UNDO, 0, 0)
			return
		case cmdSelectAll:
			e.SendMessage(emSetSel, 0, ^win.LPARAM(0))
			return
		case cmdDate, cmdTime:
			text := a.nowText(id == cmdTime)
			e.SendMessage(emReplaceSel, 1, win.LPARAM(unsafe.Pointer(utf16Ptr(text))))
			return
		}
	}
	// Commands that change cells end editing first.
	switch id {
	case cmdFind, cmdFindNext, cmdReplace, cmdHelp, cmdAbout, cmdUpdate, cmdStatusBar, cmdZoomIn, cmdZoomOut, cmdZoom100,
		cmdBold, cmdItalic, cmdUnderline, cmdStrike:
	default:
		if g.ed.active() && !a.commitEdit(0, 0) {
			return
		}
		sel = g.sel()
	}
	switch id {
	case cmdNew:
		if a.confirmSave() {
			a.newWorkbook()
		}
	case cmdNewWindow:
		a.newWindow()
	case cmdOpen:
		a.openDialog()
	case cmdSave:
		a.save()
	case cmdSaveAs:
		a.saveAs("")
	case cmdSaveXLSX:
		a.saveAs(book.XLSX)
	case cmdSaveCSV:
		a.saveAs(book.CSV)
	case cmdSaveTSV:
		a.saveAs(book.TSV)
	case cmdExit:
		a.wnd.Hwnd().SendMessage(co.WM_CLOSE, 0, 0)
	case cmdUndo:
		if a.doc.Undo() {
			a.afterChange()
		}
	case cmdRedo:
		if a.doc.Redo() {
			a.afterChange()
		}
	case cmdCut:
		a.copy(true)
	case cmdCopy:
		a.copy(false)
	case cmdPaste:
		a.paste(false)
	case cmdPasteValues:
		a.paste(true)
	case cmdClear:
		a.doc.Clear(si, sel)
		a.afterChange()
	case cmdClearFormats:
		a.doc.ClearFormats(si, sel)
		a.afterChange()
	case cmdClearAll:
		a.doc.ClearAll(si, sel)
		a.afterChange()
	case cmdFillDown:
		if sel.Rows() == 1 && sel.From.Row > 0 {
			sel.From.Row--
		}
		a.doc.Fill(si, sel, true)
		a.afterChange()
	case cmdFillRight:
		if sel.Cols() == 1 && sel.From.Col > 0 {
			sel.From.Col--
		}
		a.doc.Fill(si, sel, false)
		a.afterChange()
	case cmdSelectAll:
		g.SelectRange(sheet.Addr{}, sheet.Addr{Row: sheet.MaxRows - 1, Col: sheet.MaxCols - 1})
	case cmdFind:
		a.showFind(false)
	case cmdReplace:
		a.showFind(true)
	case cmdFindNext:
		a.findNext()
	case cmdGoTo:
		if s, ok := a.inputDialog("Go to", "Reference (A1, B2:D9 or a name):", g.active().String()); ok {
			a.goTo(s)
		}
	case cmdBold:
		on := !a.doc.WB.CellStyle(a.sheet(), g.active()).Bold
		a.format("Bold", func(s *sheet.Style) { s.Bold = on })
	case cmdItalic:
		on := !a.doc.WB.CellStyle(a.sheet(), g.active()).Italic
		a.format("Italic", func(s *sheet.Style) { s.Italic = on })
	case cmdUnderline:
		on := !a.doc.WB.CellStyle(a.sheet(), g.active()).Underline
		a.format("Underline", func(s *sheet.Style) { s.Underline = on })
	case cmdStrike:
		on := !a.doc.WB.CellStyle(a.sheet(), g.active()).Strike
		a.format("Strikethrough", func(s *sheet.Style) { s.Strike = on })
	case cmdGrow, cmdShrink:
		size := a.doc.WB.CellStyle(a.sheet(), g.active()).FontSize()
		next := nextSize(size, id == cmdGrow)
		a.format("Font size", func(s *sheet.Style) { s.Size = next })
	case cmdTextColor:
		c := hexColor(a.textColor)
		a.format("Text color", func(s *sheet.Style) { s.Color = c })
	case cmdFillColor:
		c := ""
		if a.fillColor != noFill {
			c = hexColor(a.fillColor)
		}
		a.format("Fill color", func(s *sheet.Style) { s.Fill = c })
	case cmdBorders:
		a.borders(menuBorder + 1 + borderAll)
	case cmdAlignLeft, cmdAlignCenter, cmdAlignRight:
		al := map[uint16]uint8{cmdAlignLeft: sheet.AlignLeft, cmdAlignCenter: sheet.AlignCenter, cmdAlignRight: sheet.AlignRight}[id]
		if a.doc.WB.CellStyle(a.sheet(), g.active()).HAlign == al {
			al = sheet.AlignGeneral
		}
		a.format("Align", func(s *sheet.Style) { s.HAlign = al })
	case cmdAlignTop, cmdAlignMiddle, cmdAlignBottom:
		al := map[uint16]uint8{cmdAlignTop: sheet.VAlignTop, cmdAlignMiddle: sheet.VAlignMiddle, cmdAlignBottom: sheet.VAlignBottom}[id]
		a.format("Align", func(s *sheet.Style) { s.VAlign = al })
	case cmdWrap:
		on := !a.doc.WB.CellStyle(a.sheet(), g.active()).Wrap
		a.format("Wrap text", func(s *sheet.Style) { s.Wrap = on })
	case cmdMerge:
		if _, merged := a.sheet().MergeAt(g.cur); merged {
			a.doc.Unmerge(si, sel)
		} else {
			a.doc.Merge(si, sel)
			a.doc.Format(si, sheet.Range{From: sel.From, To: sel.From}, "Center", func(s *sheet.Style) { s.HAlign = sheet.AlignCenter })
		}
		a.afterChange()
	case cmdUnmerge:
		a.doc.Unmerge(si, sel)
		a.afterChange()
	case cmdCurrency:
		a.setNumFmt("$#,##0.00_);($#,##0.00)")
	case cmdPercent:
		a.setNumFmt("0%")
	case cmdThousands:
		a.setNumFmt("#,##0.00")
	case cmdMoreDecimals, cmdFewerDecimals:
		a.changeDecimals(id == cmdMoreDecimals)
	case cmdInsertRows:
		a.doc.Insert(si, formula.Rows, sel.From.Row, min(sel.Rows(), 1000))
		a.afterChange()
	case cmdInsertCols:
		a.doc.Insert(si, formula.Cols, sel.From.Col, min(sel.Cols(), 1000))
		a.afterChange()
	case cmdDeleteRows:
		a.doc.Insert(si, formula.Rows, sel.From.Row, -sel.Rows())
		a.afterChange()
	case cmdDeleteCols:
		a.doc.Insert(si, formula.Cols, sel.From.Col, -sel.Cols())
		a.afterChange()
	case cmdInsertCells:
		if g.fullCols() {
			a.command(cmdInsertCols)
		} else {
			a.command(cmdInsertRows)
		}
	case cmdDeleteCells:
		if g.fullCols() {
			a.command(cmdDeleteCols)
		} else {
			a.command(cmdDeleteRows)
		}
	case cmdColWidth:
		cur := a.sheet().ColWidth(g.cur.Col)
		if s, ok := a.inputDialog("Column width", "Column width (characters):", strconv.FormatFloat(pointsToChars(cur), 'f', -1, 64)); ok {
			if v, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && v >= 0 && v <= 255 {
				a.setColWidth(g.cur.Col, charsToPoints(v))
			}
		}
	case cmdAutofit:
		for c := sel.From.Col; c <= min(sel.To.Col, sel.From.Col+200); c++ {
			a.autofitCol(c)
		}
	case cmdRowHeight:
		cur := a.sheet().RowHeight(g.cur.Row)
		if s, ok := a.inputDialog("Row height", "Row height (points):", strconv.FormatFloat(cur, 'f', -1, 64)); ok {
			if v, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && v >= 0 && v <= 409 {
				a.setRowHeight(g.cur.Row, v)
			}
		}
	case cmdHideRows, cmdUnhideRows:
		a.doc.Hide(si, formula.Rows, sel.From.Row, min(sel.To.Row, sel.From.Row+100000), id == cmdHideRows)
		a.afterChange()
	case cmdHideCols, cmdUnhideCols:
		a.doc.Hide(si, formula.Cols, sel.From.Col, sel.To.Col, id == cmdHideCols)
		a.afterChange()
	case cmdInsertSheet:
		a.views[a.sheet()] = view{g.top, g.left, g.cur, g.ext}
		a.si = a.doc.AddSheet(a.si)
		g.Reset()
		a.afterChange()
	case cmdDuplicateSheet:
		a.si = a.doc.DuplicateSheet(a.si)
		g.Reset()
		a.afterChange()
	case cmdDeleteSheet:
		ret, _ := a.wnd.Hwnd().MessageBox(fmt.Sprintf("Delete the sheet %s? Formulas that refer to it get #REF!.", a.sheet().Name),
			appName, co.MB_OKCANCEL|co.MB_ICONEXCLAMATION)
		if ret != co.ID_OK {
			return
		}
		if err := a.doc.DeleteSheet(a.si); err != nil {
			a.wnd.Hwnd().MessageBox(sentence(err), appName, co.MB_ICONEXCLAMATION)
			return
		}
		a.si = min(a.si, len(a.doc.WB.Sheets)-1)
		g.Reset()
		a.afterChange()
	case cmdRenameSheet:
		if s, ok := a.inputDialog("Rename sheet", "Sheet name:", a.sheet().Name); ok {
			if err := a.doc.RenameSheet(a.si, strings.TrimSpace(s)); err != nil {
				a.wnd.Hwnd().MessageBox(sentence(err), appName, co.MB_ICONEXCLAMATION)
				return
			}
			a.afterChange()
		}
	case cmdSheetLeft, cmdSheetRight:
		to := a.visibleSheet(a.si, -1)
		if id == cmdSheetRight {
			to = a.visibleSheet(a.si, 1)
		}
		if to >= 0 && to < len(a.doc.WB.Sheets) {
			a.doc.MoveSheet(a.si, to)
			a.si = to
			a.afterChange()
		}
	case cmdHideSheet:
		if err := a.doc.HideSheet(a.si, true); err != nil {
			a.wnd.Hwnd().MessageBox(sentence(err), appName, co.MB_ICONEXCLAMATION)
			return
		}
		a.afterChange()
		g.Reset()
	case cmdUnhideSheet:
		a.unhideSheet()
	case cmdSortAsc, cmdSortDesc:
		a.sort(id == cmdSortDesc)
	case cmdAutoSum:
		a.autoSum("SUM")
	case cmdFreeze:
		s := a.sheet()
		if s.FrozenRows > 0 || s.FrozenCols > 0 {
			a.doc.Freeze(si, 0, 0)
		} else {
			at := g.active()
			rows, cols := at.Row-g.top, at.Col-g.left
			if at.Row == 0 && at.Col == 0 { // freeze the top row
				rows, cols = 1, 0
			}
			a.doc.Freeze(si, g.top+max(rows, 0), g.left+max(cols, 0))
			g.top, g.left = a.sheet().FrozenRows, a.sheet().FrozenCols
		}
		a.afterChange()
	case cmdUnfreeze:
		a.doc.Freeze(si, 0, 0)
		a.afterChange()
	case cmdRecalc:
		a.doc.E.Recalc()
		invalidate(g.Hwnd())
		a.selectionChanged()
	case cmdDate, cmdTime:
		a.doc.Input(si, g.active(), a.nowText(id == cmdTime))
		a.afterChange()
	case cmdZoomIn:
		g.setZoom(g.zoom + 0.1)
	case cmdZoomOut:
		g.setZoom(g.zoom - 0.1)
	case cmdZoom100:
		g.setZoom(1)
	case cmdStatusBar:
		a.cfg.StatusBar = !a.cfg.StatusBar
		a.layout()
	case cmdHelp:
		shellOpen(a.wnd.Hwnd(), repoURL+"#readme")
	case cmdUpdate:
		a.checkForUpdates()
	case cmdAbout:
		showAbout(a)
	}
}

// sentence makes an error message start with a capital and end with a
// full stop.
func sentence(err error) string {
	s := err.Error()
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

func (a *App) nowText(timeOnly bool) string {
	now := time.Now()
	if timeOnly {
		return now.Format("15:04")
	}
	return now.Format("2006-01-02")
}

var fontSizes = []float64{8, 9, 10, 11, 12, 14, 16, 18, 20, 22, 24, 26, 28, 36, 48, 72}

func nextSize(size float64, grow bool) float64 {
	if grow {
		for _, s := range fontSizes {
			if s > size {
				return s
			}
		}
		return min(size+12, 409)
	}
	for i := len(fontSizes) - 1; i >= 0; i-- {
		if fontSizes[i] < size {
			return fontSizes[i]
		}
	}
	return max(size-1, 1)
}

// noFill is the fill colour of a cell without a fill.
const noFill = 0xFFFFFFFF

// hexColor converts a COLORREF to RRGGBB.
func hexColor(c uint32) string {
	return fmt.Sprintf("%02X%02X%02X", c&0xFF, c>>8&0xFF, c>>16&0xFF)
}

// format changes the style of the selection.
func (a *App) format(name string, f func(*sheet.Style)) {
	a.doc.Format(a.si, a.grid.sel(), name, f)
	a.afterChange()
}

func (a *App) setNumFmt(format string) {
	a.format("Number format", func(s *sheet.Style) { s.NumFmt = format })
}

// changeDecimals adds or removes a decimal in the number format.
func (a *App) changeDecimals(more bool) {
	st := a.doc.WB.CellStyle(a.sheet(), a.grid.active())
	f := st.NumFmt
	if f == "" {
		// From General: the decimals the active number shows.
		v := a.sheet().Value(a.grid.active())
		n := 0
		if v.Kind == sheet.Number {
			s := sheet.FormatGeneral(v.Num)
			if i := strings.IndexByte(s, '.'); i >= 0 && !strings.ContainsAny(s, "E") {
				n = len(s) - i - 1
			}
		}
		f = "0"
		if n > 0 {
			f = "0." + strings.Repeat("0", n)
		}
	}
	a.setNumFmt(adjustDecimals(f, more))
}

// adjustDecimals adds or removes a 0 after the decimal point in every
// section of a number format.
func adjustDecimals(f string, more bool) string {
	sections := strings.Split(f, ";")
	for i, s := range sections {
		// The last run of digit placeholders.
		end := strings.LastIndexAny(s, "0#?")
		if end < 0 || strings.Contains(s, "@") {
			continue
		}
		dot := strings.LastIndexByte(s[:end+1], '.')
		switch {
		case more && dot >= 0:
			s = s[:end+1] + "0" + s[end+1:]
		case more:
			s = s[:end+1] + ".0" + s[end+1:]
		case dot >= 0 && end > dot:
			s = s[:end] + s[end+1:]
			if strings.LastIndexAny(s, "0#?") < dot { // no decimals left
				s = s[:dot] + s[dot+1:]
			}
		}
		sections[i] = s
	}
	return strings.Join(sections, ";")
}

func pointsToChars(pt float64) float64 { return math.Round(pt/5.25*100) / 100 }
func charsToPoints(c float64) float64  { return c * 5.25 }

func (a *App) setColWidth(col int, w float64) {
	cols := []int{col}
	if sel := a.grid.sel(); a.grid.fullCols() && sel.From.Col <= col && col <= sel.To.Col {
		cols = cols[:0]
		for c := sel.From.Col; c <= sel.To.Col; c++ {
			cols = append(cols, c)
		}
	}
	a.doc.SetColWidth(a.si, cols, w)
	a.afterChange()
}

func (a *App) setRowHeight(row int, h float64) {
	rows := []int{row}
	if sel := a.grid.sel(); a.grid.fullRows() && sel.From.Row <= row && row <= sel.To.Row {
		rows = rows[:0]
		for r := sel.From.Row; r <= min(sel.To.Row, sel.From.Row+10000); r++ {
			rows = append(rows, r)
		}
	}
	a.doc.SetRowHeight(a.si, rows, h)
	a.afterChange()
}

// autofitCol makes a column as wide as its widest text.
func (a *App) autofitCol(col int) {
	s := a.sheet()
	hdc, _, _ := procGetDC.Call(uintptr(a.grid.Hwnd()))
	defer procReleaseDC.Call(uintptr(a.grid.Hwnd()), hdc)
	widest := int32(0)
	rows, _ := s.Extent()
	for r := range rows {
		c := s.Shown(sheet.Addr{Row: r, Col: col})
		if c == nil || c.Value.Kind == sheet.Empty {
			continue
		}
		if _, merged := s.MergeAt(sheet.Addr{Row: r, Col: col}); merged {
			continue
		}
		st := a.doc.WB.Style(c.Style)
		text := a.doc.Display(a.si, sheet.Addr{Row: r, Col: col}).Text
		old, _, _ := procSelectObject.Call(hdc, a.grid.font(st))
		for _, l := range strings.Split(text, "\n") {
			widest = max(widest, textWidth(hdc, l))
		}
		procSelectObject.Call(hdc, old)
	}
	if widest == 0 {
		a.setColWidth(col, 0)
		return
	}
	pt := (float64(widest) + float64(px(8))*a.grid.zoom) / a.grid.scale()
	a.setColWidth(col, math.Ceil(pt))
}

// fill runs a fill drag from src to dst; with ctrl, numbers count up.
func (a *App) fill(src, dst sheet.Range, ctrl bool) {
	step := 0.0
	if ctrl {
		step = 1
	}
	// A single date counts up by a day, as in Excel.
	if st := a.doc.WB.CellStyle(a.sheet(), src.From); numfmt.IsDate(st.NumFmt) && numfmt.HasDate(st.NumFmt) {
		step = 1 - step
	}
	a.doc.FillSeries(a.si, src, dst, step)
	a.afterChange()
}

// sort sorts the current region (or the selection, if it has more than
// one cell) on the active cell's column. A first row of text above
// numbers is a header, which stays.
func (a *App) sort(desc bool) {
	g := a.grid
	r := g.sel()
	if g.oneCell() {
		r = a.region(g.active())
	}
	if g.fullCols() || g.fullRows() {
		rows, cols := a.sheet().Used()
		r.To.Row = min(r.To.Row, max(rows-1, 0))
		r.To.Col = min(r.To.Col, max(cols-1, 0))
	}
	header := a.hasHeader(r)
	col := g.active().Col
	if g.fullCols() {
		col = g.cur.Col
	}
	a.doc.Sort(a.si, r, []edit.SortKey{{Col: col, Descending: desc}}, header)
	a.afterChange()
}

// region is the block of filled cells around a, up to empty rows and
// columns (Excel's current region).
func (a *App) region(at sheet.Addr) sheet.Range {
	s := a.sheet()
	r := sheet.Range{From: at, To: at}
	filled := func(row, col int) bool {
		return row >= 0 && col >= 0 && row < sheet.MaxRows && col < sheet.MaxCols && s.Value(sheet.Addr{Row: row, Col: col}).Kind != sheet.Empty
	}
	rowFilled := func(row, c0, c1 int) bool {
		for c := max(c0, 0); c <= c1; c++ {
			if filled(row, c) {
				return true
			}
		}
		return false
	}
	colFilled := func(col, r0, r1 int) bool {
		for rr := max(r0, 0); rr <= r1; rr++ {
			if filled(rr, col) {
				return true
			}
		}
		return false
	}
	for grew := true; grew; {
		grew = false
		if r.From.Row > 0 && rowFilled(r.From.Row-1, r.From.Col-1, r.To.Col+1) {
			r.From.Row--
			grew = true
		}
		if r.To.Row < sheet.MaxRows-1 && rowFilled(r.To.Row+1, r.From.Col-1, r.To.Col+1) {
			r.To.Row++
			grew = true
		}
		if r.From.Col > 0 && colFilled(r.From.Col-1, r.From.Row-1, r.To.Row+1) {
			r.From.Col--
			grew = true
		}
		if r.To.Col < sheet.MaxCols-1 && colFilled(r.To.Col+1, r.From.Row-1, r.To.Row+1) {
			r.To.Col++
			grew = true
		}
	}
	return r
}

// hasHeader guesses whether the first row of a range is a header: all
// text, while the row below has a number or date.
func (a *App) hasHeader(r sheet.Range) bool {
	if r.Rows() < 2 {
		return false
	}
	s := a.sheet()
	text, numberBelow := true, false
	for c := r.From.Col; c <= r.To.Col; c++ {
		v := s.Value(sheet.Addr{Row: r.From.Row, Col: c})
		if v.Kind != sheet.Text && v.Kind != sheet.Empty {
			text = false
		}
		if w := s.Value(sheet.Addr{Row: r.From.Row + 1, Col: c}); w.Kind == sheet.Number {
			numberBelow = true
		}
	}
	return text && numberBelow
}

// autoSum puts a function of the numbers above (or left of) the active
// cell in it, or below a selected range.
func (a *App) autoSum(fn string) {
	g := a.grid
	s := a.sheet()
	sel := g.sel()
	isNum := func(row, col int) bool {
		return row >= 0 && col >= 0 && s.Value(sheet.Addr{Row: row, Col: col}).Kind == sheet.Number
	}
	if !g.oneCell() {
		// A total under each column of the selection.
		row := sel.To.Row + 1
		if row >= sheet.MaxRows {
			return
		}
		for col := sel.From.Col; col <= sel.To.Col; col++ {
			ref := sheet.Range{From: sheet.Addr{Row: sel.From.Row, Col: col}, To: sheet.Addr{Row: sel.To.Row, Col: col}}
			a.doc.Input(a.si, sheet.Addr{Row: row, Col: col}, "="+fn+"("+ref.String()+")")
		}
		a.afterChange()
		return
	}
	cur := g.active()
	var ref sheet.Range
	switch {
	case isNum(cur.Row-1, cur.Col):
		r := cur.Row - 1
		for isNum(r-1, cur.Col) {
			r--
		}
		ref = sheet.Range{From: sheet.Addr{Row: r, Col: cur.Col}, To: sheet.Addr{Row: cur.Row - 1, Col: cur.Col}}
	case isNum(cur.Row, cur.Col-1):
		c := cur.Col - 1
		for isNum(cur.Row, c-1) {
			c--
		}
		ref = sheet.Range{From: sheet.Addr{Row: cur.Row, Col: c}, To: sheet.Addr{Row: cur.Row, Col: cur.Col - 1}}
	default:
		a.startEdit("="+fn+"()", false, false)
		n := len(fn) + 2
		g.ed.h.SendMessage(emSetSel, win.WPARAM(n), win.LPARAM(n))
		return
	}
	a.startEdit("="+fn+"("+ref.String()+")", false, false)
}

// goTo selects a reference typed in the name box or the Go to dialog: a
// cell, a range, a defined name or a sheet with either.
func (a *App) goTo(ref string) {
	ref = strings.TrimSpace(ref)
	if v, ok := a.doc.WB.Names[ref]; ok {
		ref = v
	} else {
		for k, v := range a.doc.WB.Names {
			if strings.EqualFold(k, ref) {
				ref = v
			}
		}
	}
	ref = strings.ReplaceAll(ref, "$", "")
	if i := strings.LastIndexByte(ref, '!'); i > 0 {
		name := strings.Trim(ref[:i], "'")
		name = strings.ReplaceAll(name, "''", "'")
		si := a.doc.WB.SheetIndex(name)
		if si < 0 {
			a.wnd.Hwnd().MessageBox("There is no sheet "+name+".", appName, co.MB_ICONEXCLAMATION)
			return
		}
		a.switchSheet(si)
		ref = ref[i+1:]
	}
	r, ok := sheet.ParseRange(ref)
	if !ok {
		a.wnd.Hwnd().MessageBox("\""+ref+"\" is not a cell, a range or a name.", appName, co.MB_ICONEXCLAMATION)
		a.selectionChanged()
		return
	}
	a.grid.SelectRange(r.From, r.To)
	a.grid.scrollTo(r.From)
	a.grid.Hwnd().SetFocus()
}

// ---- menus ----

// popup shows a menu at a screen point and returns the chosen ID.
func (a *App) popup(m win.HMENU, at win.POINT) uint16 {
	r, _ := m.TrackPopupMenu(co.TPM_RETURNCMD|co.TPM_LEFTALIGN|co.TPM_TOPALIGN, int(at.X), int(at.Y), a.wnd.Hwnd())
	return uint16(r)
}

// menuItems appends items to a menu: an ID and its text, a submenu and
// its text, or nil for a separator.
func menuItems(m win.HMENU, list ...any) {
	for i := 0; i < len(list); i++ {
		switch v := list[i].(type) {
		case nil:
			appendMenu(m, mfSeparator, 0, "")
		case uint16:
			i++
			appendMenu(m, mfString, uintptr(v), list[i].(string))
		case int:
			i++
			appendMenu(m, mfString, uintptr(v), list[i].(string))
		case win.HMENU:
			i++
			appendMenu(m, mfPopup, uintptr(v), list[i].(string))
		}
	}
}

func subMenu(list ...any) win.HMENU {
	s, _ := win.CreatePopupMenu()
	menuItems(s, list...)
	return s
}

func enableItems(m win.HMENU, enable bool, ids ...uint16) {
	flags := uintptr(mfGrayed)
	if enable {
		flags = 0
	}
	for _, id := range ids {
		procEnableMenuItem.Call(uintptr(m), uintptr(id), flags)
	}
}

func (a *App) menuBar(index int, at win.POINT) {
	defer a.focusGrid()
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu() // destroys the submenus too
	g := a.grid
	st := a.doc.WB.CellStyle(a.sheet(), g.active())
	switch index {
	case 0: // File
		saveAs := subMenu(cmdSaveXLSX, "&Excel workbook (.xlsx)", cmdSaveCSV, "&CSV, comma separated (.csv)", cmdSaveTSV, "&Text, tab separated (.tsv)")
		menuItems(m, cmdNew, "&New\tCtrl+N", cmdNewWindow, "New &window\tCtrl+Shift+N", cmdOpen, "&Open...\tCtrl+O",
			cmdSave, "&Save\tCtrl+S", saveAs, "Save &as")
		if len(a.cfg.Recent) > 0 {
			recent, _ := win.CreatePopupMenu()
			for i, p := range a.cfg.Recent {
				appendMenu(recent, mfString, uintptr(cmdRecent+uint16(i)), fmt.Sprintf("&%d %s", i+1, strings.ReplaceAll(p, "&", "&&")))
			}
			menuItems(m, nil, recent, "&Recent workbooks")
		}
		menuItems(m, nil, cmdExit, "E&xit")
	case 1: // Edit
		clear := subMenu(cmdClearAll, "&All", cmdClearFormats, "&Formats", cmdClear, "&Contents\tDel")
		fill := subMenu(cmdFillDown, "&Down\tCtrl+D", cmdFillRight, "&Right\tCtrl+R")
		menuItems(m, cmdUndo, "&Undo "+a.doc.UndoName()+"\tCtrl+Z", cmdRedo, "&Redo "+a.doc.RedoName()+"\tCtrl+Y", nil,
			cmdCut, "Cu&t\tCtrl+X", cmdCopy, "&Copy\tCtrl+C", cmdPaste, "&Paste\tCtrl+V", cmdPasteValues, "Paste &values\tCtrl+Shift+V", nil,
			fill, "F&ill", clear, "Cle&ar", nil, cmdSelectAll, "Select a&ll\tCtrl+A", nil,
			cmdFind, "&Find...\tCtrl+F", cmdFindNext, "Find &next\tF3", cmdReplace, "R&eplace...\tCtrl+H", cmdGoTo, "&Go to...\tCtrl+G")
		enableItems(m, a.doc.CanUndo(), cmdUndo)
		enableItems(m, a.doc.CanRedo(), cmdRedo)
		enableItems(m, a.canPaste(), cmdPaste, cmdPasteValues)
	case 2: // View
		zoom := subMenu(cmdZoomIn, "Zoom &in\tCtrl+Wheel", cmdZoomOut, "Zoom &out", cmdZoom100, "&100%")
		menuItems(m, cmdFreeze, "&Freeze panes", cmdUnfreeze, "&Unfreeze panes", nil, zoom, "&Zoom", nil, cmdStatusBar, "&Status bar")
		m.CheckMenuItemByCmd(a.cfg.StatusBar, cmdStatusBar)
		frozen := a.sheet().FrozenRows > 0 || a.sheet().FrozenCols > 0
		enableItems(m, frozen, cmdUnfreeze)
		enableItems(m, !frozen, cmdFreeze)
	case 3: // Insert
		menuItems(m, cmdInsertRows, "&Rows", cmdInsertCols, "&Columns", cmdInsertSheet, "&Sheet\tShift+F11", nil,
			cmdAutoSum, "S&um\tAlt+=", cmdDate, "&Date\tCtrl+;", cmdTime, "&Time\tCtrl+Shift+;")
	case 4: // Format
		align := subMenu(cmdAlignLeft, "&Left", cmdAlignCenter, "&Center", cmdAlignRight, "&Right", nil,
			cmdAlignTop, "&Top", cmdAlignMiddle, "&Middle", cmdAlignBottom, "&Bottom")
		align.CheckMenuItemByCmd(st.HAlign == sheet.AlignLeft, cmdAlignLeft)
		align.CheckMenuItemByCmd(st.HAlign == sheet.AlignCenter, cmdAlignCenter)
		align.CheckMenuItemByCmd(st.HAlign == sheet.AlignRight, cmdAlignRight)
		align.CheckMenuItemByCmd(st.VAlign == sheet.VAlignTop, cmdAlignTop)
		align.CheckMenuItemByCmd(st.VAlign == sheet.VAlignMiddle, cmdAlignMiddle)
		align.CheckMenuItemByCmd(st.VAlign == sheet.VAlignBottom, cmdAlignBottom)
		rows := subMenu(cmdRowHeight, "&Height...", cmdHideRows, "Hi&de", cmdUnhideRows, "&Unhide")
		cols := subMenu(cmdColWidth, "&Width...", cmdAutofit, "&AutoFit", cmdHideCols, "Hi&de", cmdUnhideCols, "&Unhide")
		sheetM := subMenu(cmdRenameSheet, "&Rename...", cmdDuplicateSheet, "D&uplicate", cmdDeleteSheet, "&Delete",
			cmdSheetLeft, "Move &left", cmdSheetRight, "Move ri&ght", cmdHideSheet, "&Hide", cmdUnhideSheet, "U&nhide...")
		enableItems(sheetM, a.hasHidden(), cmdUnhideSheet)
		menuItems(m, cmdBold, "&Bold\tCtrl+B", cmdItalic, "&Italic\tCtrl+I", cmdUnderline, "&Underline\tCtrl+U",
			cmdStrike, "Stri&kethrough\tCtrl+5", cmdGrow, "&Grow font\tCtrl+Shift+>", cmdShrink, "Shrin&k font\tCtrl+Shift+<", nil,
			a.numFmtMenu(st.NumFmt), "&Number", align, "&Align", cmdWrap, "&Wrap text", cmdMerge, "&Merge and center",
			a.borderMenu(), "B&orders", nil, rows, "&Row", cols, "&Column", sheetM, "&Sheet", nil, cmdClearFormats, "C&lear formats")
		m.CheckMenuItemByCmd(st.Bold, cmdBold)
		m.CheckMenuItemByCmd(st.Italic, cmdItalic)
		m.CheckMenuItemByCmd(st.Underline, cmdUnderline)
		m.CheckMenuItemByCmd(st.Strike, cmdStrike)
		m.CheckMenuItemByCmd(st.Wrap, cmdWrap)
		_, merged := a.sheet().MergeAt(g.cur)
		m.CheckMenuItemByCmd(merged, cmdMerge)
	case 5: // Data
		menuItems(m, cmdSortAsc, "Sort &A to Z", cmdSortDesc, "Sort &Z to A", nil, cmdRecalc, "&Calculate now\tF9")
	case 6: // Help
		menuItems(m, cmdHelp, "&Help\tF1", cmdUpdate, "Check for up&dates...", nil, cmdAbout, "&About "+appName)
	}
	a.choose(a.popup(m, at))
}

func (a *App) focusGrid() {
	if a.grid.ed.active() {
		a.grid.ed.focus()
	} else {
		a.grid.Hwnd().SetFocus()
	}
}

func (a *App) numFmtMenu(current string) win.HMENU {
	m, _ := win.CreatePopupMenu()
	for i, f := range numberFormats {
		appendMenu(m, mfString, uintptr(menuNumFmt+i), "&"+f.name+"\t"+strings.ReplaceAll(sample(f.format), "&", "&&"))
		if f.format == current {
			m.CheckMenuItemByCmd(true, uint16(menuNumFmt+i))
		}
	}
	return m
}

// sample shows a format with an example.
func sample(format string) string {
	switch {
	case format == "":
		return "1234.5"
	case numfmt.IsText(format):
		return "1234.5"
	case numfmt.IsDate(format):
		return numfmt.FormatNumber(45306.5, format, false).Text
	}
	return strings.TrimSpace(numfmt.FormatNumber(1234.5, format, false).Text)
}

// The items of the borders menu, by index in borderNames. The sides and
// diagonals come first; they are checked when the active cell has them.
const (
	borderBottom = iota
	borderTop
	borderLeft
	borderRight
	borderDiagDown
	borderDiagUp
	borderClear
	borderAll
	borderOutside
	borderThickOutside
	borderBottomDouble
)

var borderNames = []string{"&Bottom border", "T&op border", "&Left border", "&Right border",
	"Diagonal do&wn border", "Diagonal &up border", "Cl&ear borders", "Add &all borders", "Add outs&ide borders", "Add &thick outside borders", "Add bottom &double border"}

// lineStyles are the line styles of the border pen, in the order of Excel's
// list, with their names.
var lineStyles = []struct {
	line uint8
	name string
}{
	{sheet.BorderHair, "Hair"}, {sheet.BorderDotted, "Dotted"}, {sheet.BorderDashDotDot, "Dash dot dot"},
	{sheet.BorderDashDot, "Dash dot"}, {sheet.BorderDashed, "Dashed"}, {sheet.BorderThin, "Thin"},
	{sheet.BorderMediumDashDotDot, "Medium dash dot dot"}, {sheet.BorderSlantDashDot, "Slanted dash dot"},
	{sheet.BorderMediumDashDot, "Medium dash dot"}, {sheet.BorderMediumDashed, "Medium dashed"},
	{sheet.BorderMedium, "Medium"}, {sheet.BorderThick, "Thick"}, {sheet.BorderDouble, "Double"},
}

func (a *App) borderMenu() win.HMENU {
	m, _ := win.CreatePopupMenu()
	sides := a.cellBorders()
	for i, n := range borderNames {
		flags := uintptr(mfString)
		if i < len(sides) && sides[i].Line != sheet.BorderNone {
			flags |= mfChecked
		}
		appendMenu(m, flags, uintptr(menuBorder+1+i), n)
		if i == borderDiagUp {
			appendMenu(m, mfSeparator, 0, "")
		}
	}
	appendMenu(m, mfSeparator, 0, "")
	cur := a.pen
	colors, _ := win.CreatePopupMenu()
	colorItems(colors, menuPen, cur.Color, "&Automatic")
	// The two submenus show the pen: its colour and its line in that colour.
	ink := uint32(0x000000)
	if c, ok := rgb(cur.Color); ok {
		ink = c
	}
	appendMenu(m, mfPopup, uintptr(colors), "Line &color: "+colorName(cur.Color))
	if n, err := m.GetMenuItemCount(); err == nil {
		setMenuBitmapAt(m, n-1, swatchBitmap(ink, int(px(14)), int(px(14)), 0x808080, false))
	}
	styles, _ := win.CreatePopupMenu()
	for _, ls := range lineStyles {
		flags := uintptr(mfString)
		if ls.line == cur.Line {
			flags |= mfChecked
		}
		id := menuLine + uint16(ls.line)
		appendMenu(styles, flags, uintptr(id), ls.name)
		setMenuBitmap(styles, id, lineBitmap(ls.line, 0x000000, int(px(48)), int(px(14)), ls.line == cur.Line))
	}
	style := ""
	for _, ls := range lineStyles {
		if ls.line == cur.Line {
			style = ls.name
		}
	}
	appendMenu(m, mfPopup, uintptr(styles), "Line &style: "+style)
	if n, err := m.GetMenuItemCount(); err == nil {
		setMenuBitmapAt(m, n-1, lineBitmap(cur.Line, ink, int(px(14)), int(px(14)), false))
	}
	return m
}

// cellBorders are the bottom, top, left and right borders of the active
// cell, or of the outside of its merge.
func (a *App) cellBorders() [6]sheet.Border {
	s, wb := a.sheet(), a.doc.WB
	m, ok := s.MergeAt(a.grid.active())
	if !ok {
		m = sheet.Range{From: a.grid.active(), To: a.grid.active()}
	}
	first := wb.CellStyle(s, m.From)
	var down, up sheet.Border
	if first.DiagonalDown {
		down = first.Diagonal
	}
	if first.DiagonalUp {
		up = first.Diagonal
	}
	return [6]sheet.Border{
		wb.CellStyle(s, sheet.Addr{Row: m.To.Row, Col: m.From.Col}).Bottom,
		first.Top,
		first.Left,
		wb.CellStyle(s, sheet.Addr{Row: m.From.Row, Col: m.To.Col}).Right,
		down,
		up,
	}
}

// hasBorders tells whether the active cell has a border.
func (a *App) hasBorders() bool {
	for _, b := range a.cellBorders() {
		if b.Line != sheet.BorderNone {
			return true
		}
	}
	return false
}

// updateBorderSwatch shows the colour of the pen on the borders button.
func (a *App) updateBorderSwatch() {
	c := uint32(0x000000)
	if v, ok := rgb(a.pen.Color); ok {
		c = v
	}
	a.tb.SetSwatch(cmdBorders, c)
}

// syncPen gives the pen the line of the first border of the active cell,
// when the active cell is another one than before and has a border, so that
// the border menus show the border of the cell.
func (a *App) syncPen() {
	at := penAt{a.si, a.grid.active()}
	if at == a.penAt {
		return
	}
	a.penAt = at
	for _, b := range a.cellBorders() {
		if b.Line != sheet.BorderNone {
			a.pen = b
			return
		}
	}
}

// penAt is the cell that syncPen saw last.
type penAt struct {
	si int
	at sheet.Addr
}

// setPen sets the border pen from a choice of its menus.
func (a *App) setPen(r uint16) {
	if r > menuLine && r <= menuLine+uint16(sheet.BorderSlantDashDot) {
		a.pen.Line = uint8(r - menuLine)
	} else {
		initial, _ := rgb(a.pen.Color)
		hex, ok := a.pickColor(r, menuPen, a.pen.Color, initial)
		if !ok {
			return
		}
		a.pen.Color = hex
	}
	a.updateBorderSwatch()
}

// palette16 are the colours of the colour menus (COLORREF).
var palette16 = []uint32{
	0x000000, 0x808080, 0xC0C0C0, 0xFFFFFF, 0x0000C0, 0x0000FF, 0x00C0FF, 0x00FFFF,
	0x50D092, 0x50B000, 0xF0B000, 0xC07000, 0x602000, 0xA03070, 0xE6E6FA, 0xCCF2FF,
}

var paletteNames = []string{"Black", "Gray", "Silver", "White", "Dark red", "Red", "Orange", "Yellow",
	"Light green", "Green", "Light blue", "Blue", "Dark blue", "Purple", "Lavender", "Cream"}

func (a *App) colorMenu(fill bool) win.HMENU {
	m, _ := win.CreatePopupMenu()
	st := a.doc.WB.CellStyle(a.sheet(), a.grid.active())
	if fill {
		colorItems(m, menuColor, st.Fill, "&No fill")
	} else {
		colorItems(m, menuColor, st.Color, "&Automatic")
	}
	return m
}

// colorItems fills a colour menu whose item IDs start at base: base+i is
// palette16[i], then come the IDs of colorAuto, colorCur and colorMore. cur
// is the colour now (RRGGBB), which is marked; "" is automatic, first is
// the name of that item.
func colorItems(m win.HMENU, base uint16, cur, first string) {
	checked := func(on bool) uintptr {
		if on {
			return mfString | mfChecked
		}
		return mfString
	}
	appendMenu(m, checked(cur == ""), uintptr(base+colorAuto), first)
	appendMenu(m, mfSeparator, 0, "")
	swatch := func(id uint16, c uint32, on bool) {
		setMenuBitmap(m, id, swatchBitmap(c, int(px(14)), int(px(14)), 0x808080, on))
	}
	cc, has := rgb(cur)
	for i, c := range palette16 {
		on := has && c == cc
		appendMenu(m, checked(on), uintptr(base+uint16(i)), paletteNames[i])
		swatch(base+uint16(i), c, on)
	}
	if has && !slices.Contains(palette16, cc) {
		appendMenu(m, mfSeparator, 0, "")
		appendMenu(m, checked(true), uintptr(base+colorCur), "#"+hexColor(cc))
		swatch(base+colorCur, cc, true)
	}
	appendMenu(m, mfSeparator, 0, "")
	appendMenu(m, mfString, uintptr(base+colorMore), "&More colors...")
}

// colorName is the name of a colour (RRGGBB) in the colour menus.
func colorName(hex string) string {
	c, ok := rgb(hex)
	if !ok {
		return "Automatic"
	}
	if i := slices.Index(palette16, c); i >= 0 {
		return paletteNames[i]
	}
	return "#" + hexColor(c)
}

// The IDs of a colour menu after its palette, added to its base.
const (
	colorCur  = 0x10 // the colour now, when it is not in palette16
	colorMore = 0x1E
	colorAuto = 0x1F
)

// pickColor is the colour (RRGGBB) of choice r of a colour menu with IDs from
// base; cur is the colour now and initial the one "More colors..." starts
// with. False when r is not of the menu or the dialog is cancelled.
func (a *App) pickColor(r, base uint16, cur string, initial uint32) (string, bool) {
	switch {
	case r == base+colorAuto:
		return "", true
	case r == base+colorCur:
		return cur, true
	case r == base+colorMore:
		c, ok := chooseColor(a.wnd.Hwnd(), initial)
		if !ok {
			return "", false
		}
		return hexColor(c), true
	case r >= base && r < base+uint16(len(palette16)):
		return hexColor(palette16[r-base]), true
	}
	return "", false
}

func setMenuBitmap(m win.HMENU, id uint16, bmp uintptr) { menuBitmap(m, uint32(id), false, bmp) }

// setMenuBitmapAt sets the bitmap of the menu item at a position, for items
// without an ID such as submenus.
func setMenuBitmapAt(m win.HMENU, pos int, bmp uintptr) { menuBitmap(m, uint32(pos), true, bmp) }

func menuBitmap(m win.HMENU, item uint32, byPos bool, bmp uintptr) {
	type menuItemInfo struct {
		size, mask, ftype, state, id uint32
		submenu, checked, unchecked  uintptr
		data                         uintptr
		typeData                     *uint16
		cch                          uint32
		bmpItem                      uintptr
	}
	mii := menuItemInfo{mask: 0x0080, bmpItem: bmp} // MIIM_BITMAP
	mii.size = uint32(unsafe.Sizeof(mii))
	pos := uintptr(0)
	if byPos {
		pos = 1
	}
	procSetMenuItemInfoW.Call(uintptr(m), uintptr(item), pos, uintptr(unsafe.Pointer(&mii)))
}

// dropdown opens the menu of a split button of the toolbar.
func (a *App) dropdown(id uint16, at win.POINT) {
	defer a.focusGrid()
	var m win.HMENU
	switch id {
	case cmdTextColor:
		m = a.colorMenu(false)
	case cmdFillColor:
		m = a.colorMenu(true)
	case cmdBorders:
		m = a.borderMenu()
	case cmdAutoSum:
		m = subMenu(menuSum, "&Sum", menuSum+1, "&Average", menuSum+2, "&Count numbers", menuSum+3, "&Max", menuSum+4, "M&in")
	case cmdPaste:
		m = subMenu(cmdPaste, "&Paste\tCtrl+V", cmdPasteValues, "Paste &values\tCtrl+Shift+V")
		enableItems(m, a.canPaste(), cmdPaste, cmdPasteValues)
	default:
		return
	}
	defer m.DestroyMenu()
	r := a.popup(m, at)
	switch {
	case r == 0:
	case id == cmdTextColor || id == cmdFillColor:
		a.chooseColor(r, id == cmdFillColor)
	case id == cmdBorders && r >= menuPen:
		a.setPen(r)
	default:
		a.choose(r)
	}
}

func (a *App) chooseColor(r uint16, fill bool) {
	st := a.doc.WB.CellStyle(a.sheet(), a.grid.active())
	if fill {
		initial := a.fillColor
		if initial == noFill {
			initial = 0xFFFFFF
		}
		if hex, ok := a.pickColor(r, menuColor, st.Fill, initial); ok {
			a.format("Fill color", func(s *sheet.Style) { s.Fill = hex })
		}
	} else if hex, ok := a.pickColor(r, menuColor, st.Color, a.textColor); ok {
		a.format("Text color", func(s *sheet.Style) { s.Color = hex })
	}
}

// choose runs the choice of a menu.
func (a *App) choose(r uint16) {
	switch {
	case r == 0:
	case r >= menuNumFmt && r < menuNumFmt+uint16(len(numberFormats)):
		a.setNumFmt(numberFormats[r-menuNumFmt].format)
	case r > menuBorder && r <= menuBorder+uint16(len(borderNames)):
		a.borders(r)
	case r >= menuSum && r < menuSum+5:
		a.autoSum([]string{"SUM", "AVERAGE", "COUNT", "MAX", "MIN"}[r-menuSum])
	default:
		a.command(r)
	}
}

// borders sets borders on the selection; r is a border menu item.
func (a *App) borders(r uint16) {
	sel := a.grid.sel()
	if a.grid.fullCols() || a.grid.fullRows() {
		rows, cols := a.sheet().Used()
		sel.To.Row = min(sel.To.Row, max(rows-1, sel.From.Row))
		sel.To.Col = min(sel.To.Col, max(cols-1, sel.From.Col))
	}
	line := a.pen // the line of all presets but thick and double
	kind := int(r - menuBorder - 1)
	// A side that the active cell has with the line of the pen goes off;
	// else it gets the line of the pen.
	off := kind <= borderDiagUp && a.cellBorders()[kind] == a.pen
	if off {
		line = sheet.Border{}
	}
	a.doc.Format(a.si, sel, "Borders", func(s *sheet.Style) {})
	// Each cell's borders depend on where it is in the range; Format
	// changes all cells alike, so go cell by cell through edges.
	set := func(rg sheet.Range, f func(*sheet.Style)) { a.doc.Format(a.si, rg, "Borders", f) }
	row := func(r int) sheet.Range {
		return sheet.Range{From: sheet.Addr{Row: r, Col: sel.From.Col}, To: sheet.Addr{Row: r, Col: sel.To.Col}}
	}
	col := func(c int) sheet.Range {
		return sheet.Range{From: sheet.Addr{Row: sel.From.Row, Col: c}, To: sheet.Addr{Row: sel.To.Row, Col: c}}
	}
	outside := func(b sheet.Border) {
		set(row(sel.From.Row), func(s *sheet.Style) { s.Top = b })
		set(row(sel.To.Row), func(s *sheet.Style) { s.Bottom = b })
		set(col(sel.From.Col), func(s *sheet.Style) { s.Left = b })
		set(col(sel.To.Col), func(s *sheet.Style) { s.Right = b })
	}
	switch kind {
	case borderAll:
		set(sel, func(s *sheet.Style) { s.Top, s.Bottom, s.Left, s.Right = line, line, line, line })
	case borderOutside:
		outside(line)
	case borderThickOutside:
		outside(sheet.Border{Line: sheet.BorderThick, Color: a.pen.Color})
	case borderBottom:
		set(row(sel.To.Row), func(s *sheet.Style) { s.Bottom = line })
	case borderTop:
		set(row(sel.From.Row), func(s *sheet.Style) { s.Top = line })
	case borderLeft:
		set(col(sel.From.Col), func(s *sheet.Style) { s.Left = line })
	case borderRight:
		set(col(sel.To.Col), func(s *sheet.Style) { s.Right = line })
	case borderBottomDouble:
		set(row(sel.To.Row), func(s *sheet.Style) { s.Bottom = sheet.Border{Line: sheet.BorderDouble, Color: a.pen.Color} })
	case borderDiagDown, borderDiagUp:
		down := kind == borderDiagDown
		set(sel, func(s *sheet.Style) {
			if down {
				s.DiagonalDown = !off
			} else {
				s.DiagonalUp = !off
			}
			switch {
			case !s.DiagonalDown && !s.DiagonalUp:
				s.Diagonal = sheet.Border{}
			case !off:
				s.Diagonal = line
			}
		})
	case borderClear:
		set(sel, func(s *sheet.Style) {
			s.Top, s.Bottom, s.Left, s.Right = sheet.Border{}, sheet.Border{}, sheet.Border{}, sheet.Border{}
			s.Diagonal, s.DiagonalUp, s.DiagonalDown = sheet.Border{}, false, false
		})
	}
	a.afterChange()
}

// cellMenu is the context menu of the grid.
func (a *App) cellMenu(at win.POINT, where hitKind) {
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	menuItems(m, cmdCut, "Cu&t", cmdCopy, "&Copy", cmdPaste, "&Paste", cmdPasteValues, "Paste &values", nil)
	switch where {
	case hitColHeader:
		menuItems(m, cmdInsertCols, "&Insert columns", cmdDeleteCols, "&Delete columns", cmdClear, "Clear co&ntents", nil,
			cmdColWidth, "Column &width...", cmdAutofit, "&AutoFit", cmdHideCols, "&Hide", cmdUnhideCols, "&Unhide")
	case hitRowHeader:
		menuItems(m, cmdInsertRows, "&Insert rows", cmdDeleteRows, "&Delete rows", cmdClear, "Clear co&ntents", nil,
			cmdRowHeight, "Row &height...", cmdHideRows, "&Hide", cmdUnhideRows, "&Unhide")
	default:
		menuItems(m, cmdInsertRows, "&Insert rows", cmdInsertCols, "Insert co&lumns", cmdDeleteRows, "&Delete rows", cmdDeleteCols, "Delete colu&mns",
			cmdClear, "Clear co&ntents", nil, cmdSortAsc, "Sort &A to Z", cmdSortDesc, "Sort &Z to A", nil,
			a.numFmtMenu(a.doc.WB.CellStyle(a.sheet(), a.grid.active()).NumFmt), "&Number format", cmdMerge, "&Merge and center")
	}
	enableItems(m, a.canPaste(), cmdPaste, cmdPasteValues)
	a.choose(a.popup(m, at))
}

// sheetMenu is the context menu of the sheet tabs.
func (a *App) sheetMenu(at win.POINT) {
	m, _ := win.CreatePopupMenu()
	defer m.DestroyMenu()
	menuItems(m, cmdInsertSheet, "&Insert sheet", cmdDuplicateSheet, "D&uplicate", cmdRenameSheet, "&Rename...", cmdDeleteSheet, "&Delete", nil,
		cmdSheetLeft, "Move &left", cmdSheetRight, "Move ri&ght", nil, cmdHideSheet, "&Hide", cmdUnhideSheet, "U&nhide...")
	enableItems(m, a.hasHidden(), cmdUnhideSheet)
	enableItems(m, a.visibleSheet(a.si, 1) >= 0 || a.visibleSheet(a.si, -1) >= 0, cmdHideSheet)
	enableItems(m, len(a.doc.WB.Sheets) > 1, cmdDeleteSheet)
	enableItems(m, a.visibleSheet(a.si, -1) >= 0, cmdSheetLeft)
	enableItems(m, a.visibleSheet(a.si, 1) >= 0, cmdSheetRight)
	a.choose(a.popup(m, at))
}

// ---- the combo boxes ----

func (a *App) comboChanged(id, notify uint16) {
	if a.updating || notify != uint16(co.CBN_SELCHANGE) {
		return
	}
	c := a.tb.Combo(id)
	i, _ := c.SendMessage(co.CB_GETCURSEL, 0, 0)
	if int(i) < 0 {
		return
	}
	a.applyCombo(id, comboItem(c, int(i)))
}

func comboItem(h win.HWND, i int) string {
	n, _ := h.SendMessage(co.CB_GETLBTEXTLEN, win.WPARAM(i), 0)
	if int(n) < 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	h.SendMessage(co.CB_GETLBTEXT, win.WPARAM(i), win.LPARAM(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}

// comboEnter applies what was typed in a combo box.
func (a *App) comboEnter() {
	f := procGetFocusHwnd()
	for _, id := range combos {
		c := a.tb.Combo(id)
		if f == c || isChildOf(f, c) {
			a.applyCombo(id, windowText(c))
			return
		}
	}
}

func (a *App) applyCombo(id uint16, text string) {
	text = strings.TrimSpace(text)
	switch id {
	case comboFont:
		name := installedFont(text)
		if name == "" {
			a.wnd.Hwnd().MessageBox("The font "+text+" is not installed.", appName, co.MB_ICONEXCLAMATION)
			a.updateFormat()
			return
		}
		if strings.EqualFold(name, sheet.DefaultFont) {
			name = ""
		}
		a.format("Font", func(s *sheet.Style) { s.Font = name })
	case comboSize:
		v, err := strconv.ParseFloat(text, 64)
		if err != nil || v < 1 || v > 409 {
			a.wnd.Hwnd().MessageBox("The size must be a number from 1 to 409.", appName, co.MB_ICONEXCLAMATION)
			a.updateFormat()
			return
		}
		if v == sheet.DefaultSize {
			v = 0
		}
		a.format("Font size", func(s *sheet.Style) { s.Size = v })
	case comboNumFmt:
		format := text
		for _, f := range numberFormats {
			if strings.EqualFold(f.name, text) {
				format = f.format
			}
		}
		if strings.EqualFold(format, "General") {
			format = ""
		}
		a.setNumFmt(format)
	}
	a.grid.Hwnd().SetFocus()
}

// ---- window ----

func (a *App) restoreWindow() {
	h := a.wnd.Hwnd()
	wp, err := h.GetWindowPlacement()
	if err == nil {
		rc := wp.RcNormalPosition
		if a.cfg.Width >= 300 && a.cfg.Height >= 200 {
			rc = win.RECT{Left: int32(a.cfg.X), Top: int32(a.cfg.Y), Right: int32(a.cfg.X + a.cfg.Width), Bottom: int32(a.cfg.Y + a.cfg.Height)}
		}
		if pos := strings.Split(os.Getenv("SHEET4WIN_POS"), ","); len(pos) == 2 {
			x, errX := strconv.Atoi(pos[0])
			y, errY := strconv.Atoi(pos[1])
			if errX == nil && errY == nil {
				rc.Right, rc.Bottom = int32(x)+rc.Right-rc.Left, int32(y)+rc.Bottom-rc.Top
				rc.Left, rc.Top = int32(x), int32(y)
			}
		}
		wp.RcNormalPosition = rc
		wp.ShowCmd = co.SW_HIDE
		wp.SetLength()
		h.SetWindowPlacement(&wp)
	}
}

func (a *App) showCommand() co.SW {
	show := co.SW_SHOWNORMAL
	if a.cfg.Maximized {
		show = co.SW_SHOWMAXIMIZED
	}
	var si syscall.StartupInfo
	if syscall.GetStartupInfo(&si) == nil && si.Flags&1 != 0 {
		switch co.SW(si.ShowWindow) {
		case co.SW_SHOWMINIMIZED, co.SW_SHOWMAXIMIZED, co.SW_MINIMIZE, co.SW_SHOWMINNOACTIVE:
			show = co.SW(si.ShowWindow)
		}
	}
	return show
}

func (a *App) saveSettings() {
	if a.demo {
		return
	}
	h := a.wnd.Hwnd()
	if wp, err := h.GetWindowPlacement(); err == nil {
		rc := wp.RcNormalPosition
		a.cfg.X, a.cfg.Y = int(rc.Left), int(rc.Top)
		a.cfg.Width, a.cfg.Height = int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
		a.cfg.Maximized = h.IsZoomed()
	}
	a.cfg.Save(a.cfgDir)
}

func (a *App) applyTheme() {
	themeFrame(a.wnd.Hwnd())
	for _, id := range combos {
		if c := a.tb.Combo(id); c != 0 {
			themeControl(c)
		}
	}
	allowDark(a.grid.Hwnd())
	if darkMode {
		setTheme(a.grid.Hwnd(), "DarkMode_Explorer")
	} else {
		setTheme(a.grid.Hwnd(), "Explorer")
	}
	if a.find.dlg != 0 {
		themeDialog(a.find.dlg)
	}
	a.redraw()
}

// redraw draws the window again, with everything in it.
func (a *App) redraw() {
	procRedrawWindow.Call(uintptr(a.wnd.Hwnd()), 0, 0, 0x0001|0x0004|0x0080|0x0400) // RDW_INVALIDATE | RDW_ERASE | RDW_ALLCHILDREN | RDW_FRAME
}

// name is the file name for the title bar and the messages.
func (a *App) name() string {
	if a.path == "" {
		return untitled
	}
	return filepath.Base(a.path)
}

func (a *App) updateTitle() {
	title := a.name() + " - " + appName
	if a.doc.Modified() {
		title = "*" + title
	}
	if title != a.title {
		a.title = title
		a.wnd.Hwnd().SetWindowText(title)
	}
}

func (a *App) newWindow() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.Command(exe)
	if rc, err := a.wnd.Hwnd().GetWindowRect(); err == nil && !a.wnd.Hwnd().IsZoomed() {
		step := int32(ui.DpiX(26))
		cmd.Env = append(os.Environ(), fmt.Sprintf("SHEET4WIN_POS=%d,%d", rc.Left+step, rc.Top+step))
	}
	a.saveSettings()
	if err := cmd.Start(); err != nil {
		a.wnd.Hwnd().MessageBox("Cannot open a new window.\n\n"+err.Error(), appName, co.MB_ICONERROR)
	}
}

func (a *App) fileError(verb, path string, err error) {
	reason := err.Error()
	if pe, ok := err.(*os.PathError); ok {
		reason = pe.Err.Error()
	}
	a.wnd.Hwnd().MessageBox(fmt.Sprintf("Cannot %s %s.\n\n%s", verb, path, sentence(fmt.Errorf("%s", reason))), appName, co.MB_ICONEXCLAMATION)
}
