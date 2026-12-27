package sheet

import (
	"maps"
	"slices"
)

// What an Excel file has that the model does not know is kept as it is in
// the file, so that saving does not lose it: conditional formats, data
// validation, links, comments, charts, pictures, page setup and so on.

// Keep holds what is kept of a worksheet.
type Keep struct {
	// Namespaces are the attributes of the root element that the elements
	// need.
	Namespaces string
	// View are attributes of the sheet view, such as showGridLines="0".
	View string
	// Elements are children of the worksheet, in the order of the file.
	Elements []Element
	// Links are the relationships of the worksheet to other parts.
	Links []Link
}

// Element is an XML element, as written in the file.
type Element struct{ Name, XML string }

// Link is a relationship to another part of the file, or to a web page.
type Link struct {
	ID, Type string
	Target   string // the name of the part, without a "/" at the start
	External bool
}

// Part is a part of an Excel file. It is not changed once it is made, so
// copies of a workbook share it.
type Part struct {
	ContentType string
	Data        []byte
	Links       []Link
}

// Clone copies k.
func (k Keep) Clone() Keep {
	k.Elements = slices.Clone(k.Elements)
	k.Links = slices.Clone(k.Links)
	return k
}

// Equal tells whether two are the same.
func (k Keep) Equal(o Keep) bool {
	return k.Namespaces == o.Namespaces && k.View == o.View && slices.Equal(k.Elements, o.Elements) && slices.Equal(k.Links, o.Links)
}

// KeepBook holds what is kept of the workbook as a whole.
type KeepBook struct {
	// Parts are the parts that worksheets link to, by name.
	Parts map[string]*Part
	// Dxfs is the element with the formats of conditional formats; Theme
	// the colours and fonts that charts use.
	Dxfs  string
	Theme []byte
	// Lost says what saving the workbook does lose, such as "macros are
	// lost".
	Lost []string
}

// Clone copies k; the parts are shared.
func (k KeepBook) Clone() KeepBook {
	k.Parts = maps.Clone(k.Parts)
	return k
}

// Visibility of a sheet.
const (
	Visible    = 0
	Hidden     = 1
	VeryHidden = 2 // cannot be shown from the menus of Excel
)
