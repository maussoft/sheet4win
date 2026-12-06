package xlsx

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"unicode/utf16"
)

// maxPart is the largest part Read loads into memory as a whole (the
// worksheets are streamed and have no limit).
const maxPart = 256 << 20

// node is an XML element with local names: namespace prefixes are
// dropped, so x:sheet, sheet and the strict OOXML namespace read the same.
// It is used for the small parts (workbook, relationships, styles, theme);
// worksheets and shared strings are streamed.
type node struct {
	name     string
	attrs    []xml.Attr
	children []*node
	text     string // character data directly in this element
}

// attr returns the value of an attribute by local name.
func (n *node) attr(local string) string {
	if n == nil {
		return ""
	}
	for _, a := range n.attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// has tells whether an attribute is present.
func (n *node) has(local string) bool {
	if n == nil {
		return false
	}
	for _, a := range n.attrs {
		if a.Name.Local == local {
			return true
		}
	}
	return false
}

// child returns the first child element with a local name.
func (n *node) child(local string) *node {
	if n == nil {
		return nil
	}
	for _, c := range n.children {
		if c.name == local {
			return c
		}
	}
	return nil
}

// all returns the child elements with a local name.
func (n *node) all(local string) []*node {
	if n == nil {
		return nil
	}
	var out []*node
	for _, c := range n.children {
		if c.name == local {
			out = append(out, c)
		}
	}
	return out
}

// newDecoder makes a lenient decoder: any declared encoding is accepted
// (UTF-16 is converted, others are read as UTF-8) and HTML entities are
// not an error.
func newDecoder(r io.Reader) *xml.Decoder {
	d := xml.NewDecoder(r)
	d.Strict = false
	d.AutoClose = nil
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		cs := strings.ToLower(charset)
		if strings.HasPrefix(cs, "utf-16") || cs == "unicode" {
			data, err := io.ReadAll(io.LimitReader(input, maxPart))
			if err != nil {
				return nil, err
			}
			return strings.NewReader(utf16String(data)), nil
		}
		return input, nil
	}
	return d
}

// utf16String decodes UTF-16 with or without a byte order mark (little
// endian without one).
func utf16String(data []byte) string {
	big := false
	if len(data) >= 2 && (data[0] == 0xFE && data[1] == 0xFF) {
		big, data = true, data[2:]
	} else if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		data = data[2:]
	}
	u := make([]uint16, len(data)/2)
	for i := range u {
		if big {
			u[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
		} else {
			u[i] = uint16(data[2*i+1])<<8 | uint16(data[2*i])
		}
	}
	return string(utf16.Decode(u))
}

// skipBOM prepares a streamed part for the decoder: it drops a UTF-8 byte
// order mark, and converts UTF-16 (with a byte order mark) to UTF-8, which
// needs the whole part in memory but is rare.
func skipBOM(r io.Reader) io.Reader {
	br := bufio.NewReader(r)
	head, _ := br.Peek(3)
	switch {
	case bytes.HasPrefix(head, []byte("\xEF\xBB\xBF")):
		br.Discard(3)
	case bytes.HasPrefix(head, []byte("\xFF\xFE")) || bytes.HasPrefix(head, []byte("\xFE\xFF")):
		data, _ := io.ReadAll(io.LimitReader(br, maxPart))
		return strings.NewReader(dropDecl(utf16String(data)))
	}
	return br
}

// dropDecl removes the XML declaration, whose encoding no longer holds
// once the text is converted.
func dropDecl(s string) string {
	if i := strings.Index(s, "?>"); strings.HasPrefix(s, "<?xml") && i > 0 {
		return s[i+2:]
	}
	return s
}

// parseXML reads a whole XML document into nodes and returns the root
// element.
func parseXML(data []byte) (*node, error) {
	// A UTF-16 part without a declaration the decoder can act on.
	if len(data) >= 2 && (data[0] == 0xFF && data[1] == 0xFE || data[0] == 0xFE && data[1] == 0xFF) {
		data = []byte(dropDecl(utf16String(data)))
	}
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	dec := newDecoder(bytes.NewReader(data))
	root := &node{name: "#document"}
	stack := []*node{root}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local, attrs: append([]xml.Attr(nil), t.Attr...)}
			top := stack[len(stack)-1]
			top.children = append(top.children, n)
			stack = append(stack, n)
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			top := stack[len(stack)-1]
			top.text += string(t)
		}
	}
	for _, c := range root.children {
		return c, nil
	}
	return nil, errors.New("no XML root element")
}

// pkg is an opened zip package with its parts by normalised name.
type pkg struct {
	files map[string]*zip.File // by lower case name without leading slash
}

func openPackage(data []byte) (*pkg, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	p := &pkg{files: map[string]*zip.File{}}
	for _, f := range zr.File {
		name := strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "/"))
		if _, dup := p.files[name]; !dup {
			p.files[name] = f
		}
	}
	return p, nil
}

// open opens a part for streaming; nil when it is missing.
func (p *pkg) open(name string) (io.ReadCloser, error) {
	f := p.files[strings.ToLower(strings.TrimPrefix(name, "/"))]
	if f == nil {
		return nil, fmt.Errorf("missing part %s", name)
	}
	return f.Open()
}

// read returns the content of a part; nil when it is missing or too big.
func (p *pkg) read(name string) ([]byte, error) {
	f := p.files[strings.ToLower(strings.TrimPrefix(name, "/"))]
	if f == nil {
		return nil, nil
	}
	if f.UncompressedSize64 > maxPart {
		return nil, fmt.Errorf("part %s is too large", name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	return io.ReadAll(io.LimitReader(rc, maxPart))
}

// xml reads a part as nodes; nil without error when the part is missing.
func (p *pkg) xml(name string) (*node, error) {
	data, err := p.read(name)
	if err != nil || data == nil {
		return nil, err
	}
	n, err := parseXML(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return n, nil
}

// rel is a relationship of a part.
type rel struct {
	id, typ, target string
}

// rels reads the relationships of a part, with the targets resolved to
// part names (absolute targets start at the package root, relative ones
// at the folder of the part).
func (p *pkg) rels(part string) ([]rel, error) {
	dir, file := path.Split(strings.TrimPrefix(part, "/"))
	root, err := p.xml(dir + "_rels/" + file + ".rels")
	if err != nil || root == nil {
		return nil, err
	}
	var out []rel
	for _, r := range root.all("Relationship") {
		if strings.EqualFold(r.attr("TargetMode"), "External") {
			continue
		}
		out = append(out, rel{id: r.attr("Id"), typ: r.attr("Type"), target: resolveTarget(dir, r.attr("Target"))})
	}
	return out, nil
}

// resolveTarget makes a part name of a relationship target relative to
// the folder dir.
func resolveTarget(dir, target string) string {
	target = strings.ReplaceAll(target, `\`, "/")
	if i := strings.IndexAny(target, "#?"); i >= 0 {
		target = target[:i]
	}
	var p string
	if strings.HasPrefix(target, "/") {
		p = path.Clean(target)
	} else {
		p = path.Clean("/" + dir + target)
	}
	return strings.TrimPrefix(p, "/")
}

// relType tells whether a relationship type (transitional or strict) ends
// in name, such as "worksheet".
func relType(typ, name string) bool {
	return strings.HasSuffix(typ, "/"+name)
}
