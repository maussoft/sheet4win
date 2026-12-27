//go:build windows

package ui

// The clipboard. Copying puts the cells as tab separated text on the
// clipboard, which Excel, Numbers and text editors paste, and keeps the
// cells themselves (formulas and formats) for pasting here. Pasting uses
// those cells while the clipboard still holds what was copied, else the
// text.

import (
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/maussoft/sheet4win/internal/edit"
	"github.com/maussoft/sheet4win/internal/sheet"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/win"
)

const (
	gmemMoveable = 0x0002
)

func openClipboard(owner win.HWND) bool {
	// Another program can have the clipboard open for a moment.
	for try := 0; try < 10; try++ {
		if r, _, _ := procOpenClipboard.Call(uintptr(owner)); r != 0 {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func clipboardSeq() uint32 {
	r, _, _ := procGetClipboardSeqNumber.Call()
	return uint32(r)
}

// setClipboardText puts text on the clipboard.
func setClipboardText(owner win.HWND, text string) bool {
	u, err := syscall.UTF16FromString(text)
	if err != nil {
		u, _ = syscall.UTF16FromString(strings.ReplaceAll(text, "\x00", ""))
	}
	if !openClipboard(owner) {
		return false
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(u)*2))
	if h == 0 {
		return false
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return false
	}
	copy(unsafe.Slice((*uint16)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), len(u)), u)
	procGlobalUnlock.Call(h)
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		procGlobalFree.Call(h)
		return false
	}
	return true
}

// clipboardText is the text on the clipboard; ok is false without text.
func clipboardText(owner win.HWND) (string, bool) {
	if r, _, _ := procIsClipboardFormatAvailable.Call(cfUnicodeText); r == 0 {
		return "", false
	}
	if !openClipboard(owner) {
		return "", false
	}
	defer procCloseClipboard.Call()
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", false
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return "", false
	}
	defer procGlobalUnlock.Call(h)
	n, _, _ := procGlobalSize.Call(h)
	u := unsafe.Slice((*uint16)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), int(n/2))
	return syscall.UTF16ToString(u), true
}

// copy copies (or cuts) the selection.
func (a *App) copy(cut bool) {
	sel := a.grid.sel()
	cl := a.doc.Copy(a.si, sel, cut)
	if cl == nil {
		a.wnd.Hwnd().MessageBox("The selection is too large to copy.", appName, co.MB_ICONEXCLAMATION)
		return
	}
	if !setClipboardText(a.wnd.Hwnd(), cl.Text) {
		a.wnd.Hwnd().MessageBox("Cannot open the clipboard.", appName, co.MB_ICONEXCLAMATION)
		return
	}
	a.clip, a.clipSeq = cl, clipboardSeq()
	invalidate(a.grid.Hwnd())
}

// ownClip is the copied cells while the clipboard still holds them.
func (a *App) ownClip() *edit.Clip {
	if a.clip != nil && a.clipSeq == clipboardSeq() && a.clip.Sheet < len(a.doc.WB.Sheets) {
		return a.clip
	}
	return nil
}

func (a *App) canPaste() bool {
	if a.ownClip() != nil {
		return true
	}
	r, _, _ := procIsClipboardFormatAvailable.Call(cfUnicodeText)
	return r != 0
}

// paste pastes into the selection; with values, without formulas and
// formats.
func (a *App) paste(values bool) {
	sel := a.grid.sel()
	if a.grid.oneCell() {
		sel.To = sel.From // merged cells are one cell, not a range to fill
	}
	var to sheet.Range
	var ok bool
	if cl := a.ownClip(); cl != nil {
		if values {
			cl = valuesOnly(cl)
		}
		to, ok = a.doc.Paste(a.si, sel, cl)
		if ok && cl.Cut {
			a.clip = nil // a cut pastes once
		}
	} else if text, has := clipboardText(a.wnd.Hwnd()); has {
		to, ok = a.doc.PasteText(a.si, sel, text)
	}
	if !ok {
		beep()
		return
	}
	a.refresh()
	a.grid.SelectRange(to.From, to.To)
}

// valuesOnly is a copy of a clip without formulas and formats.
func valuesOnly(cl *edit.Clip) *edit.Clip {
	out := &edit.Clip{Sheet: cl.Sheet, From: cl.From, Text: cl.Text}
	for _, row := range cl.Cells {
		r := make([]*sheet.Cell, len(row))
		for i, c := range row {
			if c != nil && c.Value.Kind != sheet.Empty {
				r[i] = &sheet.Cell{Value: c.Value}
			}
		}
		out.Cells = append(out.Cells, r)
	}
	return out
}

// ---- fonts ----

var fontNames struct {
	once sync.Once
	list []string
	byID map[string]string // by the name in lower case
}

// fontFamilies lists the installed font families, as GDI knows them.
func fontFamilies() []string {
	fontNames.once.Do(func() {
		fontNames.byID = map[string]string{}
		hdc, _, _ := procGetDC.Call(0)
		defer procReleaseDC.Call(0, hdc)
		lf := logFont{CharSet: 1} // DEFAULT_CHARSET
		cb := syscall.NewCallback(func(elf *logFont, tm uintptr, fontType uint32, lparam uintptr) uintptr {
			name := elf.face()
			if id := strings.ToLower(name); name != "" && name[0] != '@' && fontNames.byID[id] == "" {
				fontNames.byID[id] = name
				fontNames.list = append(fontNames.list, name)
			}
			return 1
		})
		procEnumFontFamiliesExW.Call(hdc, uintptr(unsafe.Pointer(&lf)), cb, 0, 0)
	})
	return fontNames.list
}

// installedFont returns the name of an installed font as it is written;
// "" when there is no such font.
func installedFont(family string) string {
	fontFamilies()
	return fontNames.byID[strings.ToLower(family)]
}
