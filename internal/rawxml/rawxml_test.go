package rawxml

import "testing"

func TestRoundTrip(t *testing.T) {
	for _, s := range []string{
		``, `text`, `<a/>`, `<a b="1"  c='x>y'/>`, `<a:b x="&lt;"> <c>1 &amp; 2</c><!-- <no> --><c></c></a:b>`, `<?xml version="1.0"?><a><![CDATA[<x>]]></a>`,
	} {
		n, err := Parse(s)
		if err != nil {
			t.Errorf("%s: %v", s, err)
		} else if got := String(n); got != s {
			t.Errorf("%s became %s", s, got)
		}
	}
	for _, s := range []string{`<a>`, `</a>`, `<a></b>`, `<a`, `<!DOCTYPE x>`, `<a b="></a>`} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%s: no error", s)
		}
	}
}

func TestChange(t *testing.T) {
	n, err := Parse(`<h xref="no" ref="A1" r:id="x"/><h ref="B1"/><f>A1&gt;2</f>`)
	if err != nil {
		t.Fatal(err)
	}
	n = Walk(n, func(n *Node) bool {
		if v, _ := n.Attr("ref"); v == "B1" {
			return false
		}
		n.SetAttr("ref", `C1"`)
		n.DropAttr("r:id")
		if s, ok := n.Content(); ok && n.Name == "f" {
			n.SetContent(s + "&A1<3")
		}
		return true
	})
	if got, want := String(n), `<h xref="no" ref="C1&quot;"/><f>A1&gt;2&amp;A1&lt;3</f>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
