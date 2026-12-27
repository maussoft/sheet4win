// Package rawxml changes XML without understanding all of it: what is not
// touched comes back as it was, prefixes and attribute order included.
package rawxml

import (
	"errors"
	"strings"
)

// Node is an element, or text between elements (Name is empty).
type Node struct {
	Name string // with its prefix
	// Attrs is the start tag after the name, as written.
	Attrs string
	Kids  []*Node
	Text  string // for text: escaped, as written
	empty bool   // written as <a/>
}

var errXML = errors.New("bad XML")

// Parse reads a piece of XML: elements and text next to each other.
// Comments and processing instructions are kept as text.
func Parse(s string) ([]*Node, error) {
	root := &Node{}
	stack := []*Node{root}
	for s != "" {
		top := stack[len(stack)-1]
		i := strings.IndexByte(s, '<')
		if i < 0 {
			i = len(s)
		}
		if i > 0 {
			top.Kids = append(top.Kids, &Node{Text: s[:i]})
			s = s[i:]
			continue
		}
		skip := ""
		switch {
		case strings.HasPrefix(s, "<!--"):
			skip = "-->"
		case strings.HasPrefix(s, "<![CDATA["):
			skip = "]]>"
		case strings.HasPrefix(s, "<?"):
			skip = "?>"
		case strings.HasPrefix(s, "<!"):
			return nil, errXML
		}
		if skip != "" {
			j := strings.Index(s, skip)
			if j < 0 {
				return nil, errXML
			}
			top.Kids = append(top.Kids, &Node{Text: s[:j+len(skip)]})
			s = s[j+len(skip):]
			continue
		}
		end := tagEnd(s)
		if end < 0 {
			return nil, errXML
		}
		tag := s[1:end]
		s = s[end+1:]
		if strings.HasPrefix(tag, "/") {
			if len(stack) == 1 || strings.TrimSpace(tag[1:]) != top.Name {
				return nil, errXML
			}
			stack = stack[:len(stack)-1]
			continue
		}
		n := &Node{}
		if strings.HasSuffix(tag, "/") {
			n.empty = true
			tag = tag[:len(tag)-1]
		}
		n.Name = tag
		if j := strings.IndexAny(tag, " \t\r\n"); j >= 0 {
			n.Name, n.Attrs = tag[:j], tag[j:]
		}
		if n.Name == "" {
			return nil, errXML
		}
		top.Kids = append(top.Kids, n)
		if !n.empty {
			stack = append(stack, n)
		}
		if len(stack) > 200 {
			return nil, errXML
		}
	}
	if len(stack) != 1 {
		return nil, errXML
	}
	return root.Kids, nil
}

// tagEnd is the index of the > of the tag at the start of s.
func tagEnd(s string) int {
	var quote byte
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return i
		}
	}
	return -1
}

// String writes nodes back.
func String(nodes []*Node) string {
	var b strings.Builder
	write(&b, nodes)
	return b.String()
}

func write(b *strings.Builder, nodes []*Node) {
	for _, n := range nodes {
		if n.Name == "" {
			b.WriteString(n.Text)
			continue
		}
		b.WriteString("<" + n.Name + n.Attrs)
		if n.empty && len(n.Kids) == 0 {
			b.WriteString("/>")
			continue
		}
		b.WriteByte('>')
		write(b, n.Kids)
		b.WriteString("</" + n.Name + ">")
	}
}

// Local is the name without its prefix.
func (n *Node) Local() string { return n.Name[strings.IndexByte(n.Name, ':')+1:] }

// attr finds the value of an attribute: its place in Attrs.
func (n *Node) attr(name string) (from, to int, ok bool) {
	s := n.Attrs
	i := 0
	for i < len(s) {
		for i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0 {
			i++
		}
		eq := strings.IndexByte(s[i:], '=')
		if eq < 0 {
			return 0, 0, false
		}
		key := strings.TrimSpace(s[i : i+eq])
		i += eq + 1
		for i < len(s) && strings.IndexByte(" \t\r\n", s[i]) >= 0 {
			i++
		}
		if i >= len(s) || s[i] != '"' && s[i] != '\'' {
			return 0, 0, false
		}
		end := strings.IndexByte(s[i+1:], s[i])
		if end < 0 {
			return 0, 0, false
		}
		if key == name {
			return i + 1, i + 1 + end, true
		}
		i += end + 2
	}
	return 0, 0, false
}

// Attr is the value of an attribute, by its name with prefix.
func (n *Node) Attr(name string) (string, bool) {
	from, to, ok := n.attr(name)
	if !ok {
		return "", false
	}
	return Unescape(n.Attrs[from:to]), true
}

// SetAttr changes the value of an attribute that is there.
func (n *Node) SetAttr(name, value string) {
	if from, to, ok := n.attr(name); ok {
		n.Attrs = n.Attrs[:from] + Escape(value) + n.Attrs[to:]
	}
}

// DropAttr removes an attribute.
func (n *Node) DropAttr(name string) {
	from, to, ok := n.attr(name)
	if !ok {
		return
	}
	start := strings.LastIndex(n.Attrs[:from], name)
	n.Attrs = strings.TrimRight(n.Attrs[:start], " \t\r\n") + n.Attrs[to+1:]
}

// Content is the text of an element without child elements.
func (n *Node) Content() (string, bool) {
	var b strings.Builder
	for _, k := range n.Kids {
		if k.Name != "" || strings.HasPrefix(k.Text, "<") {
			return "", false
		}
		b.WriteString(Unescape(k.Text))
	}
	return b.String(), true
}

// SetContent replaces what is in an element by text.
func (n *Node) SetContent(s string) { n.Kids = []*Node{{Text: Escape(s)}} }

// Walk calls f for each element, parents first. Elements for which f is
// false are removed.
func Walk(nodes []*Node, f func(n *Node) bool) []*Node {
	out := nodes[:0:0]
	for _, n := range nodes {
		if n.Name != "" {
			if !f(n) {
				continue
			}
			n.Kids = Walk(n.Kids, f)
		}
		out = append(out, n)
	}
	return out
}

var (
	escaper   = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;", "\r", "&#13;", "\n", "&#10;")
	unescaper = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&#13;", "\r", "&#10;", "\n", "&#39;", "'", "&#34;", `"`, "&amp;", "&")
)

// Escape and Unescape handle the special characters of XML.
func Escape(s string) string   { return escaper.Replace(s) }
func Unescape(s string) string { return unescaper.Replace(s) }
