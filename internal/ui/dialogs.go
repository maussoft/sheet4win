//go:build windows

package ui

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/maussoft/sheet4win/internal/edit"
	"github.com/maussoft/sheet4win/internal/update"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// ---- Find and Replace (the common dialogs) ----

type findReplace struct {
	size        uint32
	owner       uintptr
	instance    uintptr
	flags       uint32
	findWhat    *uint16
	replaceWith *uint16
	findLen     uint16
	replaceLen  uint16
	custData    uintptr
	hook        uintptr
	template    *uint16
}

type findState struct {
	dlg     win.HWND
	fr      findReplace
	what    [256]uint16
	with    [256]uint16
	replace bool
}

const (
	frDown       = 0x0001
	frWholeWord  = 0x0002
	frMatchCase  = 0x0004
	frFindNext   = 0x0008
	frReplace    = 0x0010
	frReplaceAll = 0x0020
	frTerm       = 0x0040

	chx1 = 0x0410 // the "Match whole word only" box, which here means the whole cell
)

var findMsgID co.WM

func findMsg() co.WM {
	if findMsgID == 0 {
		r, _, _ := procRegisterWindowMessage.Call(uintptr(unsafe.Pointer(utf16Ptr("commdlg_FindReplace"))))
		findMsgID = co.WM(r)
	}
	return findMsgID
}

func (a *App) showFind(replace bool) {
	f := &a.find
	if f.dlg != 0 {
		if f.replace == replace {
			f.dlg.SetFocus()
			return
		}
		a.closeFind()
	}
	// Start with the text of the active cell, when it is short.
	if t := a.doc.Display(a.si, a.grid.active()).Text; t != "" && len(t) < 100 && !strings.ContainsAny(t, "\r\n") && f.what[0] == 0 {
		u, _ := syscall.UTF16FromString(t)
		copy(f.what[:len(f.what)-1], u)
	}
	f.replace = replace
	f.fr = findReplace{owner: uintptr(a.wnd.Hwnd()), flags: frDown, findWhat: &f.what[0], replaceWith: &f.with[0],
		findLen: uint16(len(f.what)), replaceLen: uint16(len(f.with))}
	if a.cfg.MatchCase {
		f.fr.flags |= frMatchCase
	}
	if a.cfg.WholeCell {
		f.fr.flags |= frWholeWord
	}
	f.fr.size = uint32(unsafe.Sizeof(f.fr))
	proc := procFindTextW
	if replace {
		proc = procReplaceTextW
	}
	h, _, _ := proc.Call(uintptr(unsafe.Pointer(&f.fr)))
	f.dlg = win.HWND(h)
	if f.dlg != 0 {
		if box, _, _ := procGetDlgItem.Call(uintptr(f.dlg), chx1); box != 0 {
			setWindowText(win.HWND(box), "Match entire cell c&ontents")
		}
		themeDialog(f.dlg)
	}
}

func (a *App) closeFind() {
	if a.find.dlg != 0 {
		a.find.dlg.DestroyWindow()
		a.find.dlg = 0
	}
}

func (a *App) findOptions(flags uint32) edit.FindOptions {
	return edit.FindOptions{MatchCase: flags&frMatchCase != 0, WholeCell: flags&frWholeWord != 0, Back: flags&frDown == 0}
}

func (a *App) findMessage(lParam win.LPARAM) {
	fr := *(**findReplace)(unsafe.Pointer(&lParam))
	f := &a.find
	if fr.flags&frTerm != 0 {
		f.dlg = 0
		return
	}
	a.cfg.MatchCase = fr.flags&frMatchCase != 0
	a.cfg.WholeCell = fr.flags&frWholeWord != 0
	what := syscall.UTF16ToString(f.what[:])
	with := syscall.UTF16ToString(f.with[:])
	if what == "" {
		return
	}
	if a.grid.ed.active() && !a.commitEdit(0, 0) {
		return
	}
	o := a.findOptions(fr.flags)
	switch {
	case fr.flags&frReplaceAll != 0:
		n := a.doc.ReplaceAll(a.si, what, with, o)
		a.afterChange()
		a.findOwner().MessageBox(fmt.Sprintf("%d replacements made.", n), appName, co.MB_ICONINFORMATION)
	case fr.flags&frReplace != 0:
		if a.doc.Replace(a.si, a.grid.active(), what, with, o) {
			a.afterChange()
		}
		o.Back = false
		a.findText(what, o)
	case fr.flags&frFindNext != 0:
		a.findText(what, o)
	}
}

func (a *App) findOwner() win.HWND {
	if a.find.dlg != 0 {
		return a.find.dlg
	}
	return a.wnd.Hwnd()
}

// findText selects the next cell that has the text; Find wraps around.
func (a *App) findText(what string, o edit.FindOptions) bool {
	at, ok := a.doc.Find(a.si, a.grid.active(), what, o)
	if !ok {
		a.findOwner().MessageBox(fmt.Sprintf("Cannot find \"%s\".", what), appName, co.MB_ICONINFORMATION)
		return false
	}
	a.grid.Select(at)
	return true
}

func (a *App) findNext() {
	what := syscall.UTF16ToString(a.find.what[:])
	if what == "" {
		a.showFind(false)
		return
	}
	a.findText(what, edit.FindOptions{MatchCase: a.cfg.MatchCase, WholeCell: a.cfg.WholeCell})
}

// ---- colour ----

var customColors [16]uint32

func chooseColor(owner win.HWND, initial uint32) (uint32, bool) {
	for i := range customColors {
		if customColors[i] == 0 {
			customColors[i] = 0xFFFFFF
		}
	}
	cc := struct {
		size     uint32
		owner    uintptr
		instance uintptr
		result   uint32
		custom   *uint32
		flags    uint32
		custData uintptr
		hook     uintptr
		template *uint16
	}{owner: uintptr(owner), result: initial, custom: &customColors[0], flags: 0x0001 | 0x0002} // CC_RGBINIT | CC_FULLOPEN
	cc.size = uint32(unsafe.Sizeof(cc))
	if r, _, _ := procChooseColorW.Call(uintptr(unsafe.Pointer(&cc))); r == 0 {
		return 0, false
	}
	return cc.result, true
}

// ---- a question with one line of text ----

// inputDialog asks for a line of text; ok is false when cancelled.
func (a *App) inputDialog(title, prompt, initial string) (string, bool) {
	wnd := newModal(a.wnd, ui.OptsModal().Title(title).Size(ui.Dpi(360, 130)))
	label := ui.NewStatic(wnd, ui.OptsStatic().Text(prompt).Position(ui.Dpi(14, 14)).Size(ui.Dpi(330, 20)))
	box := ui.NewEdit(wnd, ui.OptsEdit().Text(initial).Position(ui.Dpi(14, 38)).Width(ui.DpiX(330)))
	ui.NewButton(wnd, ui.OptsButton().Text("OK").Position(ui.Dpi(168, 80)).Width(ui.DpiX(84)).
		CtrlStyle(co.BS_DEFPUSHBUTTON|co.BS_PUSHBUTTON).CtrlId(uint16(co.ID_OK)))
	ui.NewButton(wnd, ui.OptsButton().Text("Cancel").Position(ui.Dpi(260, 80)).Width(ui.DpiX(84)).CtrlId(uint16(co.ID_CANCEL)))
	var text string
	ok := false
	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		font := uiFont(0, 0)
		for _, c := range wnd.Hwnd().EnumChildWindows() {
			c.SendMessage(co.WM_SETFONT, win.WPARAM(font), 1)
		}
		_ = label
		box.Hwnd().SetFocus()
		box.Hwnd().SendMessage(emSetSel, 0, ^win.LPARAM(0))
		return 0
	})
	wnd.On().WmCommandAccelMenu(uint16(co.ID_OK), func() {
		text, ok = windowText(box.Hwnd()), true
		closeModal(wnd)
	})
	wnd.On().WmCommandAccelMenu(uint16(co.ID_CANCEL), func() { closeModal(wnd) })
	wnd.ShowModal()
	a.focusGrid()
	return text, ok
}

// ---- About and updates ----

func showAbout(a *App) {
	wnd := newModal(a.wnd, ui.OptsModal().Title("About "+appName).Size(ui.Dpi(460, 190)))
	x, w := 124, 320
	text := func(t string, y, h int) *ui.Static {
		return ui.NewStatic(wnd, ui.OptsStatic().Text(t).Position(ui.Dpi(x, y)).Size(ui.Dpi(w, h)).
			CtrlStyle(co.SS_LEFT|co.SS_NOPREFIX))
	}
	ver := "Version " + a.version
	if !update.IsRelease(a.version) {
		ver = "Development build (" + a.version + ")"
	}
	title := text(appName, 20, 34)
	text(ver, 58, 20)
	text("A small spreadsheet for Excel, CSV and TSV files.", 86, 20)
	text(fmt.Sprintf("© %d %s (author: Maurits van der Schee)", max(time.Now().Year(), 2026), author), 114, 20)
	text("Released under the MIT License.", 136, 20)

	wnd.On().WmCommandAccelMenu(uint16(co.ID_OK), func() { closeModal(wnd) })
	wnd.On().WmCommandAccelMenu(uint16(co.ID_CANCEL), func() { closeModal(wnd) })

	normal := uiFont(0, 0)
	titleFont := uiFont(100, 600)
	iconSize := ui.DpiX(72)
	hInst, _ := a.wnd.Hwnd().HInstance()
	icon := loadIconScaledDown(uintptr(hInst), iconId, iconSize)

	wnd.On().WmCreate(func(_ ui.WmCreate) int {
		for _, c := range wnd.Hwnd().EnumChildWindows() {
			c.SendMessage(co.WM_SETFONT, win.WPARAM(normal), 1)
		}
		title.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(titleFont), 1)
		return 0
	})
	var linkRect win.RECT
	wnd.On().WmPaint(func() {
		var ps win.PAINTSTRUCT
		hdcW, err := wnd.Hwnd().BeginPaint(&ps)
		if err != nil {
			return
		}
		defer wnd.Hwnd().EndPaint(&ps)
		hdc := uintptr(hdcW)
		if icon != 0 {
			procDrawIconEx.Call(hdc, uintptr(ui.DpiX(26)), uintptr(ui.DpiY(24)), icon, uintptr(iconSize), uintptr(iconSize), 0, 0, 3)
		}
		old, _, _ := procSelectObject.Call(hdc, normal)
		left, top := int32(ui.DpiX(x)), int32(ui.DpiY(158))
		linkRect = win.RECT{Left: left, Top: top, Right: left + textWidth(hdc, repoURL), Bottom: top + int32(ui.DpiY(20))}
		drawText(hdc, repoURL, linkRect, dtSingleLine, colors.accent)
		procSelectObject.Call(hdc, old)
	})
	wnd.On().WmSetCursor(func(p ui.WmSetCursor) bool {
		if p.Hwnd() != wnd.Hwnd() || p.Raw.LParam.LoWord() != 1 {
			return wnd.Hwnd().DefWindowProc(co.WM_SETCURSOR, p.Raw.WParam, p.Raw.LParam) != 0
		}
		pt, err := win.GetCursorPos()
		if err == nil {
			wnd.Hwnd().ScreenToClientPt(&pt)
		}
		if err == nil && inRect(linkRect, pt) {
			procSetCursor.Call(loadCursor(32649))
		} else {
			procSetCursor.Call(loadCursor(idcArrow))
		}
		return true
	})
	wnd.On().WmLButtonUp(func(p ui.WmMouse) {
		if inRect(linkRect, p.Pos()) {
			shellOpen(wnd.Hwnd(), repoURL)
		}
	})
	wnd.ShowModal()
	if icon != 0 {
		procDestroyIcon.Call(icon)
	}
}

// installed reports whether this is the copy the MSI installed, in
// %LOCALAPPDATA%\Programs\sheet4win, and not the portable exe. A portable
// copy cannot update itself: the MSI would install a second copy.
func installed() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	dir := filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "sheet4win")
	return strings.EqualFold(filepath.Clean(filepath.Dir(exe)), filepath.Clean(dir))
}

func (a *App) checkForUpdates() {
	h := a.wnd.Hwnd()
	if !update.IsRelease(a.version) {
		h.MessageBox("This is a development build ("+a.version+"). Updates are only for installed releases.", appName, co.MB_ICONINFORMATION)
		return
	}
	restore := waitCursor()
	r, ok, err := update.Latest(context.Background(), a.version)
	slog.Info("update check", "latest", r.Version, "err", err)
	restore()
	switch {
	case err != nil:
		h.MessageBox("Could not check for updates.\n\n"+err.Error(), appName, co.MB_ICONEXCLAMATION)
		return
	case !ok || !update.Newer(r.Version, a.version):
		h.MessageBox(appName+" is up to date. You have the latest version ("+a.version+").", appName, co.MB_ICONINFORMATION)
		return
	case !installed():
		ret, _ := h.MessageBox(fmt.Sprintf("%s %s is available (you have %s).\n\nThis copy is not installed, so it cannot update itself. Open the download page?",
			appName, r.Version, a.version), appName, co.MB_YESNO|co.MB_ICONINFORMATION)
		if ret == co.ID_YES {
			shellOpen(h, repoURL+"/releases/latest")
		}
		return
	}
	ret, _ := h.MessageBox(fmt.Sprintf("%s %s is available (you have %s).\n\nDownload and install it now? %s closes during the installation.",
		appName, r.Version, a.version, appName), appName, co.MB_YESNO|co.MB_ICONINFORMATION)
	if ret != co.ID_YES || !a.confirmSave() {
		return
	}
	restore = waitCursor()
	path, err := update.Download(context.Background(), r, os.TempDir(), nil)
	slog.Info("update download", "file", r.MsiName, "err", err)
	restore()
	if err == nil {
		log := filepath.Join(os.TempDir(), "sheet4win-update.log")
		err = exec.Command("msiexec", "/i", path, "/l*v", log).Start()
	}
	if err != nil {
		h.MessageBox("Could not install the update.\n\n"+err.Error(), appName, co.MB_ICONEXCLAMATION)
		return
	}
	a.doc.MarkSaved()
	h.PostMessage(co.WM_CLOSE, 0, 0)
}
