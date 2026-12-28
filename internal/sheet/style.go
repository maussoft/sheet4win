package sheet

// Horizontal alignment.
const (
	AlignGeneral = 0 // text left, numbers right, booleans and errors centered
	AlignLeft    = 1
	AlignCenter  = 2
	AlignRight   = 3
	AlignFill    = 4
	AlignJustify = 5
)

// Vertical alignment. Excel's default is bottom.
const (
	VAlignBottom = 0
	VAlignTop    = 1
	VAlignMiddle = 2
)

// Border line styles, as in Excel; 0 is none.
const (
	BorderNone             = 0
	BorderThin             = 1
	BorderMedium           = 2
	BorderDashed           = 3
	BorderDotted           = 4
	BorderThick            = 5
	BorderDouble           = 6
	BorderHair             = 7
	BorderMediumDashed     = 8
	BorderDashDot          = 9
	BorderMediumDashDot    = 10
	BorderDashDotDot       = 11
	BorderMediumDashDotDot = 12
	BorderSlantDashDot     = 13
)

// Border is one side of a cell's border.
type Border struct {
	Line  uint8
	Color string // RRGGBB, empty is black
}

// Style is the look of a cell. It is a comparable value; workbooks keep a
// list of the distinct styles. Colours are RRGGBB hex strings; empty means
// automatic (black text, no fill).
type Style struct {
	Font      string  // empty is the default font
	Size      float64 // points; 0 is the default size
	Bold      bool
	Italic    bool
	Underline bool
	Strike    bool
	Color     string
	Fill      string
	HAlign    uint8
	VAlign    uint8
	Wrap      bool
	Indent    uint8
	NumFmt    string // Excel number format; empty is General
	Left      Border
	Right     Border
	Top       Border
	Bottom    Border
	// Diagonal is the line of the diagonals, from the bottom-left to the
	// top-right (up) and from the top-left to the bottom-right (down); as in
	// Excel both have the same line.
	Diagonal     Border
	DiagonalUp   bool
	DiagonalDown bool
}

// IsDefault tells whether s is the default style.
func (s Style) IsDefault() bool { return s == Style{} }

// Default font of new workbooks.
const (
	DefaultFont = "Calibri"
	DefaultSize = 11.0
)

// FontSize is the size in points, with the default applied.
func (s Style) FontSize() float64 {
	if s.Size <= 0 {
		return DefaultSize
	}
	return s.Size
}

// FontName is the font, with the default applied.
func (s Style) FontName() string {
	if s.Font == "" {
		return DefaultFont
	}
	return s.Font
}
