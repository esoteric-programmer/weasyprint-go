package weasyprint

import (
	"bytes"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
)

// placed is a box with an id, found on a page.
type placed struct {
	page int
	box  *layout.Box
}

// boxesByID returns the non-anonymous boxes of elements with an id, in
// page order (fragments of one element are all returned).
func boxesByID(doc *Document) map[string][]placed {
	out := map[string][]placed{}
	for i, p := range doc.pages {
		p.Box.Descendants(func(b *layout.Box) {
			if b.Element == nil || b.Anonymous || b.Kind == layout.KText || b.Kind == layout.KLine {
				return
			}
			if id := b.Element.Get("id"); id != "" {
				out[id] = append(out[id], placed{i, b})
			}
		})
	}
	return out
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

// Flex items' margins never collapse, with the container, their
// siblings or their children.
func TestFlexItemMarginsDoNotCollapse(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0} p{margin:20px 0;height:20px}</style>
<div id=row style="display:flex"><div id=r1><p>a</p><p>b</p></div><div id=r2 style="margin-top:10px"><p id=c>c</p></div></div>
<div id=col style="display:flex;flex-direction:column"><div id=c1><p>d</p></div><div id=c2 style="margin:15px 0"><p id=e>e</p></div></div>`, nil)
	b := boxesByID(doc)
	get := func(id string) *layout.Box { return b[id][0].box }
	// Two paragraphs with their margins: 20+20+20+20+20.
	if h := get("r1").H; !near(h, 100) {
		t.Errorf("row item height %v, want 100", h)
	}
	if y := get("c").BorderBoxY(); !near(y, 30) {
		t.Errorf("paragraph in item with margin at %v, want 30", y)
	}
	if h := get("row").H; !near(h, 100) {
		t.Errorf("row container height %v, want 100", h)
	}
	// Column: 60 + 15 + 60 + 15.
	if h := get("col").H; !near(h, 150) {
		t.Errorf("column container height %v, want 150", h)
	}
	if y := get("e").BorderBoxY(); !near(y, get("col").ContentY()+60+15+20) {
		t.Errorf("paragraph e at %v", y)
	}
}

// Items of a column flex container with an auto width are as wide as
// their content unless they are stretched.
func TestFlexColumnItemsFitContent(t *testing.T) {
	doc, _ := render(t, `<style>@page{size:400px 400px;margin:0} body{margin:0;font:10px 'DejaVu Sans'}</style>
<div id=box style="display:flex;flex-direction:column;width:300px">
<div id=start style="align-self:flex-start">short</div>
<div id=center style="align-self:center;padding:5px;border:2px solid">centered</div>
<div id=end style="align-self:flex-end">end</div>
<div id=long style="align-self:flex-start">a long text that has to wrap because it is wider than the container for sure</div>
<div id=stretch>stretch</div>
<div id=half style="align-self:center;width:50%">half</div>
</div>`, nil)
	b := boxesByID(doc)
	get := func(id string) *layout.Box { return b[id][0].box }
	box := get("box")
	for _, id := range []string{"start", "center", "end"} {
		if w := get(id).W; w <= 0 || w > 100 {
			t.Errorf("%s: width %v, want its text width", id, w)
		}
	}
	if x := get("start").X; !near(x, box.ContentX()) {
		t.Errorf("start at %v", x)
	}
	c := get("center")
	if mid := c.X + c.MarginWidth()/2; !near(mid, box.ContentX()+150) {
		t.Errorf("center item centred at %v", mid)
	}
	e := get("end")
	if right := e.X + e.MarginWidth(); !near(right, box.ContentX()+300) {
		t.Errorf("end item ends at %v", right)
	}
	if w := get("long").W; !near(w, 300) {
		t.Errorf("long item width %v, want 300", w)
	}
	if w := get("stretch").W; !near(w, 300) {
		t.Errorf("stretched item width %v, want 300", w)
	}
	if w := get("half").W; !near(w, 150) {
		t.Errorf("half item width %v, want 150", w)
	}
}

// A column flex container with a definite height taller than the page is
// laid out as a flex container and cut into pages: the items keep their
// alignment and absolutely positioned children are placed in the whole
// container.
func TestFlexColumnDefiniteHeightPaginated(t *testing.T) {
	doc, _ := render(t, `<style>@page{size:300px 400px;margin:10px} body{margin:0}
.i{height:100px;width:50px}</style>
<div style="height:30px"></div>
<div id=box style="display:flex;flex-direction:column;height:600px;position:relative;align-items:flex-start">
<div class=i id=one></div><div class=i id=two style="align-self:center"></div>
<div class=i id=three style="align-self:flex-end"></div><div class=i id=four></div>
<div class=i id=five></div><div class=i id=six></div>
<div id=abs style="position:absolute;bottom:0;right:0;width:40px;height:40px"></div>
</div>
<div id=after style="height:30px"></div>`, nil)
	if len(doc.Pages) != 2 {
		t.Fatalf("got %d pages, want 2", len(doc.Pages))
	}
	b := boxesByID(doc)
	frags := b["box"]
	if len(frags) != 2 || frags[0].page != 0 || frags[1].page != 1 {
		t.Fatalf("container fragments %v", frags)
	}
	box := frags[0].box
	// The first fragment fills the page; "four" does not fit and starts
	// the second one.
	if bottom := box.ContentY() + box.H; !near(bottom, 390) {
		t.Errorf("first fragment ends at %v, want 390", bottom)
	}
	want := map[string][3]float64{ // page, x offset, y
		"one":   {0, 0, 40},
		"two":   {0, 115, 140},
		"three": {0, 230, 240},
		"four":  {1, 0, 10},
		"five":  {1, 0, 110},
		"six":   {1, 0, 210},
	}
	for id, w := range want {
		p := b[id]
		if len(p) != 1 {
			t.Errorf("%s: %d fragments", id, len(p))
			continue
		}
		if p[0].page != int(w[0]) || !near(p[0].box.X-box.ContentX(), w[1]) || !near(p[0].box.Y, w[2]) {
			t.Errorf("%s: page %d at (%v, %v), want %v", id, p[0].page, p[0].box.X-box.ContentX(), p[0].box.Y, w)
		}
	}
	// The rest of the content (300px) is in the second fragment, and the
	// absolute box is at its bottom.
	second := frags[1].box
	if !near(second.H, 300) {
		t.Errorf("second fragment height %v, want 300", second.H)
	}
	abs := b["abs"]
	if len(abs) != 1 || abs[0].page != 1 || !near(abs[0].box.Y+abs[0].box.MarginHeight(), second.ContentY()+300) {
		t.Errorf("absolute box %v", abs)
	}
	if a := b["after"]; len(a) != 1 || a[0].page != 1 || !near(a[0].box.Y, 310) {
		t.Errorf("following block %v", a)
	}
}

// Flex and grid containers in the normal flow use their width property.
func TestFlexGridContainerWidth(t *testing.T) {
	doc, _ := render(t, `<style>@page{size:400px 400px;margin:0} body{margin:0}</style>
<div id=flex style="display:flex;width:300px">x</div>
<div id=grid style="display:grid;width:50%">x</div>
<div id=col style="display:flex;flex-direction:column;width:120px;margin:auto">x</div>`, nil)
	b := boxesByID(doc)
	for id, w := range map[string]float64{"flex": 300, "grid": 200, "col": 120} {
		if got := b[id][0].box.W; !near(got, w) {
			t.Errorf("%s: width %v, want %v", id, got, w)
		}
	}
	if x := b["col"][0].box.ContentX(); !near(x, 140) {
		t.Errorf("centred container at %v, want 140", x)
	}
}

// An item with flex: 0 0 0 and a width (height in a column container)
// gets its automatic minimum size: the smaller of its specified size and
// its content's min-content size (CSS Flexbox §4.5), or 0 when it is a
// scroll container or has min-width: 0.
func TestFlexZeroBasisAutomaticMinimum(t *testing.T) {
	doc, _ := render(t, `<style>@page{size:600px 900px;margin:0} body{margin:0;font:12px 'DejaVu Sans'}
.f{display:flex} .i{width:5cm;flex:0 0 0} .c{flex-direction:column;width:100px} .c .i{width:auto;height:5cm}</style>
<div class=f><div class=i id=short>short</div><div>x</div></div>
<div class=f><div class=i id=words>some longer words</div><div>x</div></div>
<div class=f><div class=i id=hidden style="overflow:hidden">clipped</div><div>x</div></div>
<div class=f><div class=i id=min0 style="min-width:0">zero</div><div>x</div></div>
<div class=f><div class=i id=wide>averyveryveryverylongunbreakablewordthatiswiderthanfivecm</div><div>x</div></div>
<div class=f><div class=i id=auto style="flex:0 0 auto">auto</div><div>x</div></div>
<div class="f c"><div class=i id=cshort>short</div><div>x</div></div>
<div class="f c"><div class=i id=cwords>some longer words here and more words to wrap</div><div>x</div></div>
<div class="f c"><div class=i id=chidden style="overflow:hidden">clipped</div><div>x</div></div>
<div class="f c"><div class=i id=cauto style="flex:0 0 auto">auto</div><div>x</div></div>`, nil)
	b := boxesByID(doc)
	get := func(id string) *layout.Box { return b[id][0].box }
	cm5 := 5 * 96 / 2.54
	line := get("cshort").H
	checks := []struct {
		id      string
		got     float64
		min     float64
		max     float64
		comment string
	}{
		{"short", get("short").W, 1, 50, "min-content of one word"},
		{"words", get("words").W, 1, 60, "min-content: longest word"},
		{"hidden", get("hidden").W, 0, 0, "scroll container"},
		{"min0", get("min0").W, 0, 0, "min-width: 0"},
		{"wide", get("wide").W, cm5, cm5, "capped by the width"},
		{"auto", get("auto").W, cm5, cm5, "flex-basis: auto uses the width"},
		{"cwords", get("cwords").H, 2*line + 1, cm5 - 1, "content height"},
		{"chidden", get("chidden").H, 0, 0, "scroll container"},
		{"cauto", get("cauto").H, cm5, cm5, "flex-basis: auto uses the height"},
	}
	if line <= 0 || line > 30 {
		t.Errorf("column item of one line: height %v", line)
	}
	for _, c := range checks {
		if c.got < c.min-0.01 || c.got > c.max+0.01 {
			t.Errorf("%s: %v, want %v to %v (%s)", c.id, c.got, c.min, c.max, c.comment)
		}
	}
}

// Nested multi-column containers whose spanner resumes on a later column
// made no progress: the columns repeated until memory ran out.
func TestMulticolSpannerResumeProgresses(t *testing.T) {
	for _, src := range []string{
		`<div style="columns:2; column-fill:auto; column-gap:0; width:100px; height:100px">
  <div style="columns:2; column-gap:0">
    <div style="column-span:all; height:50px">
      <div style="height:50px"></div><div style="height:70px"></div><div style="height:80px"></div>
    </div>
    <div style="column-span:all; height:10px"></div>
    <div style="height:120px"></div>
  </div>
</div>`,
		`<div style="columns:2; height:100px; width:100px; column-fill:auto; column-gap:0">
  <div style="height:40px"></div>
  <div style="columns:2; width:50px; column-fill:auto; column-gap:0">
    <div style="column-span:all; height:160px">
      <div style="height:40px; width:50px"></div>
      <div style="position:relative; height:120px; width:50px">
        <div style="position:absolute; height:120px; width:50px"></div>
      </div>
    </div>
  </div>
</div>`,
	} {
		done := make(chan *Document, 1)
		go func() {
			doc, _ := render(t, src, nil)
			done <- doc
		}()
		select {
		case doc := <-done:
			if len(doc.Pages) != 1 {
				t.Errorf("%d pages", len(doc.Pages))
			}
		case <-time.After(20 * time.Second):
			t.Fatal("layout does not finish")
		}
	}
}

// Boxes without width or height paint no background (some viewers draw
// empty rectangles as hairlines).
func TestEmptyBackgroundNotPainted(t *testing.T) {
	_, pdf := render(t, `<div style="width:0;height:50px;background:red"></div>
<div style="width:50px;height:0;background:red linear-gradient(red, red)"></div>`, &Options{Uncompressed: true})
	if bytes.Contains(pdf, []byte("1 0 0 rg")) || bytes.Contains(pdf, []byte("/Shading")) {
		t.Error("empty background painted")
	}
}

// Absolutely positioned boxes in table cells, whose containing block is
// outside the table, are laid out.
func TestAbsoluteInTableCell(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div style="display:table"><div id=a style="position:absolute;left:10px;top:20px;width:50px;height:30px"></div></div>
<table><tr><td><div id=b style="position:absolute;left:0;top:100px;width:40px;height:40px"></div></td></tr></table>`, nil)
	b := boxesByID(doc)
	for id, want := range map[string][4]float64{"a": {10, 20, 50, 30}, "b": {0, 100, 40, 40}} {
		p := b[id]
		if len(p) == 0 {
			t.Errorf("%s: not laid out", id)
			continue
		}
		box := p[len(p)-1].box
		if got := [4]float64{box.X, box.Y, box.W, box.H}; got != want {
			t.Errorf("%s: %v, want %v", id, got, want)
		}
	}
}

// Collapsed borders are drawn along the grid lines, a border running
// over several rows as one line.
func TestCollapsedBorderSegments(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<table style="border-collapse:collapse;border-left:10px solid black">
<tr><td style="height:20px;width:30px"></td></tr><tr><td style="height:20px;width:30px"></td></tr></table>`, nil)
	var table *layout.Box
	doc.pages[0].Box.Descendants(func(b *layout.Box) {
		if b.Kind == layout.KTable {
			table = b
		}
	})
	if table == nil {
		t.Fatal("no table")
	}
	segs := table.Collapse.CollapsedSegments(table)
	if len(segs) != 1 {
		t.Fatalf("%d segments: %+v", len(segs), segs)
	}
	s := segs[0]
	if !s.Vertical || s.Width != 10 || s.Y2-s.Y1 < 40 || s.Style != "solid" {
		t.Errorf("segment %+v", s)
	}
}

// Inline tables are shrink-to-fit: their margins are not stretched to the
// end of the line.
func TestInlineTableMargins(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0;font:20px serif}</style>
<div>a <span id=t style="display:inline-table"><span style="display:table-cell">b</span></span> d</div>`, nil)
	b := boxesByID(doc)["t"]
	if len(b) == 0 {
		t.Fatal("no inline table")
	}
	tw := b[0].box
	if tw.MR != 0 || tw.Y != 0 {
		t.Errorf("inline table at y=%v with right margin %v", tw.Y, tw.MR)
	}
}

// An empty list item with an outside marker has a line (like WeasyPrint),
// and the margins before it collapse through empty anonymous blocks.
func TestEmptyListItem(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0} p{margin:0 0 16px;height:10px}</style>
<p></p><div style="display:inline"> <span id=li style="display:list-item;margin-left:50px"></span> </div>`, nil)
	li := boxesByID(doc)["li"][0].box
	if li.Y != 26 || li.H <= 0 {
		t.Errorf("list item at y=%v, height %v; want 26 and a line", li.Y, li.H)
	}
}

// Breaks between elements are allowed by the white-space of their
// nearest common ancestor.
func TestBreakBetweenNowrapElements(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div style="width:30px;font:20px monospace"><span style="white-space:pre">XX</span>&#x200B;<span style="white-space:pre">XX</span></div>
<p style="width:60px">foo <span style="white-space:nowrap">bar baz</span></p>`, nil)
	lines, _ := lineWidths(doc)
	if len(lines) < 2 || len(lines[len(lines)-2]) != 2 || len(lines[len(lines)-1]) != 2 {
		t.Errorf("lines %v, want two lines in each block", lines)
	}
}

// Column groups contain only their columns; columns and column groups
// cover the grid columns they span and the rows, without the outer border
// spacing, like row groups and rows.
func TestTableColumnGeometry(t *testing.T) {
	doc, pdf := render(t, `<style>@page{margin:0} body{margin:0} td{padding:0;width:20px;height:10px}</style>
<table style="border-spacing:4px 2px"><colgroup id=g><col id=c1><col id=c2 span=2 style="background:#00f"></colgroup>
<tbody id=b><tr id=r><td></td><td></td><td></td></tr><tr><td></td><td></td><td></td></tr></tbody></table>`, &Options{Uncompressed: true})
	b := boxesByID(doc)
	get := func(id string) *layout.Box {
		if len(b[id]) == 0 {
			t.Fatalf("%s not found", id)
		}
		return b[id][0].box
	}
	if n := len(get("g").Children); n != 2 {
		t.Errorf("column group has %d children, want 2", n)
	}
	want := map[string][4]float64{
		"g":  {4, 2, 68, 22},
		"c1": {4, 2, 20, 22},
		"c2": {28, 2, 44, 22},
		"b":  {4, 2, 68, 22},
		"r":  {4, 2, 68, 10},
	}
	for id, w := range want {
		box := get(id)
		if got := [4]float64{box.X, box.Y, box.W, box.H}; got != w {
			t.Errorf("%s: %v, want %v", id, got, w)
		}
	}
	if !bytes.Contains(pdf, []byte("0 0 1 rg")) {
		t.Error("column background not painted")
	}
}

// Absolutely positioned boxes in lines: inline-level ones keep their
// position in the line, block-level ones go below the line, at its start.
func TestStaticPositionInLine(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0;font:20px/30px monospace}</style>
<div>aa<span id=i style="position:absolute">x</span><div id=bl style="position:absolute">y</div>bb</div>`, nil)
	b := boxesByID(doc)
	i, bl := b["i"][0].box, b["bl"][0].box
	if i.Y != 0 || i.X <= 0 {
		t.Errorf("inline-level box at %v,%v; want in the line", i.X, i.Y)
	}
	if bl.Y != 30 || bl.X != 0 {
		t.Errorf("block-level box at %v,%v; want 0,30", bl.X, bl.Y)
	}
	// Nothing before it in the line: the top of the line.
	doc, _ = render(t, `<style>@page{margin:0} body{margin:0;font:20px/30px monospace}</style>
<div style="height:50px"></div><div><span><div id=bl style="position:absolute">y</div>aa</span></div>`, nil)
	if bl := boxesByID(doc)["bl"][0].box; bl.Y != 50 {
		t.Errorf("first block-level box at %v, want 50", bl.Y)
	}
}

// White space after the last misparented table part stays outside the
// anonymous table.
func TestAnonymousTableTrailingSpace(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0;font:20px/1 monospace}</style>
<div><span id=s><span style="display:table-cell">a</span> <span style="display:table-cell">b</span> <span id=c>c</span></span></div>`, nil)
	b := boxesByID(doc)
	var table *layout.Box
	doc.pages[0].Box.Descendants(func(bx *layout.Box) {
		if bx.Kind == layout.KTableWrapper {
			table = bx
		}
	})
	if table == nil {
		t.Fatal("no table")
	}
	c := b["c"][0].box
	if end := table.X + table.MarginWidth(); c.X-end < 10 || c.X-end > 14 {
		t.Errorf("text after the table at %v, want a space after %v", c.X, end)
	}
}

// In fixed table layout, cells in columns narrower than their padding
// have the column width.
func TestFixedLayoutNarrowColumnPadding(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0} td{padding:50px 25px}</style>
<table style="border-spacing:0;table-layout:fixed;width:100px"><tr><td id=a></td><td style="width:50%"></td><td id=b></td></tr></table>`, nil)
	b := boxesByID(doc)
	for _, id := range []string{"a", "b"} {
		if w := b[id][0].box.BorderWidth(); w != 0 {
			t.Errorf("%s: border width %v, want 0", id, w)
		}
	}
}

// White space around table parts is dropped even when preserved.
func TestPreservedWhitespaceInTable(t *testing.T) {
	doc, _ := render(t, "<div style=\"display:table;white-space:pre\">\n  <div style=\"display:table-row\">\n    <div style=\"display:table-cell\">a</div>\t <div style=\"display:table-cell\">b</div>\n  </div>\n</div>", nil)
	var rows, cells int
	doc.pages[0].Box.Descendants(func(bx *layout.Box) {
		switch bx.Kind {
		case layout.KRow:
			rows++
		case layout.KCell:
			cells++
		}
	})
	if rows != 1 || cells != 2 {
		t.Errorf("%d rows and %d cells, want 1 and 2", rows, cells)
	}
}

// Multi-column layout: forced column breaks, floats contained in columns,
// positioned containers as containing blocks, and rows that fit in a
// column after a break.
func TestMulticolBreaksFloatsAndPositioning(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0;size:400px 400px} body{margin:0} .mc{columns:3;column-gap:0;width:300px}</style>
<div class=mc style="height:50px;column-fill:auto"><div id=a style="break-after:column;height:10px"></div><div id=b style="height:10px"></div></div>
<div class=mc id=f><div style="float:left;width:10px;height:40px"></div></div>
<div class=mc style="position:relative"><span id=p style="position:absolute;left:5px;top:7px">x</span>y</div>
<p style="margin:0;height:20px"></p>
<div style="columns:2;column-fill:auto;gap:0;width:100px;height:100px"><div style="display:table"><div style="height:60px"></div><div style="height:80px"></div></div></div>`, nil)
	if len(doc.pages) != 1 {
		t.Fatalf("%d pages, want 1", len(doc.pages))
	}
	b := boxesByID(doc)
	if a, bb := b["a"][0].box, b["b"][0].box; bb.X != a.X+100 || bb.Y != a.Y {
		t.Errorf("box after column break at %v,%v; want %v,%v", bb.X, bb.Y, a.X+100, a.Y)
	}
	if h := b["f"][0].box.H; h != 40 {
		t.Errorf("multicol with float has height %v, want 40", h)
	}
	mc := b["f"][0].box
	if p := b["p"][0].box; p.X != 5 || p.Y != mc.Y+mc.H+7 {
		t.Errorf("absolute box at %v,%v; want 5,%v", p.X, p.Y, mc.Y+mc.H+7)
	}
}

// The width and height attributes of svg elements are CSS properties when
// they are CSS lengths or percentages.
func TestSVGSizeAttributesAsCSS(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div style="height:200px"><svg id=a height="50%" width="3em" style="display:block;font-size:10px"></svg><svg id=b width="40" height="20" style="display:block"></svg></div>`, nil)
	b := boxesByID(doc)
	if a := b["a"][0].box; a.W != 30 || a.H != 100 {
		t.Errorf("svg a: %vx%v, want 30x100", a.W, a.H)
	}
	if bb := b["b"][0].box; bb.W != 40 || bb.H != 20 {
		t.Errorf("svg b: %vx%v, want 40x20", bb.W, bb.H)
	}
}

// A box whose top margin collapses with its first child's starts at the
// child's border edge, also through children with a zero height; and a
// percentage height of an indefinite containing block lets bottom margins
// collapse.
func TestMarginCollapseThroughChildren(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0} div{width:50px}</style>
<div style="border-top:1px solid"><div id=p><div style="margin:40px 0;height:0"></div><div style="margin-top:30px;height:20px"></div></div></div>
<div style="border-top:1px solid"><div id=q style="height:100%"><div style="height:10px;margin-bottom:30px"></div></div></div>
<div style="border-top:1px solid"><div id=r style="height:0;margin:20px 0"></div><div id=s style="position:absolute;margin-top:20px"></div></div>`, nil)
	b := boxesByID(doc)
	if p := b["p"][0].box; p.BorderBoxY() != 41 || p.H != 20 {
		t.Errorf("p at %v with height %v, want 41 and 20", p.BorderBoxY(), p.H)
	}
	if q := b["q"][0].box; q.H != 10 {
		t.Errorf("q height %v, want 10 (margin collapsing through)", q.H)
	}
	r, s := b["r"][0].box, b["s"][0].box
	if s.Y != r.BorderBoxY()-r.MT+20 {
		t.Errorf("absolute box after a collapsed-through box at %v, want %v", s.Y, r.BorderBoxY()-r.MT+20)
	}
}

// Images in data URLs with invalid percent escapes are decoded leniently,
// and the max-height of a replaced flex item limits its content width.
func TestDataURLPercentAndReplacedMaxHeight(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div style="display:flex"><img id=a src="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 100 100' width='200'%3E%3Crect width='100%' height='100%' fill='green'/%3E%3C/svg%3E" style="max-height:100px;flex:0 0 auto"></div>`, nil)
	b := boxesByID(doc)
	if len(b["a"]) == 0 {
		t.Fatal("image not loaded")
	}
	if a := b["a"][0].box; a.W != 100 || a.H != 100 {
		t.Errorf("image %vx%v, want 100x100", a.W, a.H)
	}
}

// Default ignorable characters missing from the font are not drawn, even
// when the shaper merges them into the cluster of the preceding character.
func TestIgnorableJoinerNotDrawn(t *testing.T) {
	_, pdf := render(t, `<p>A&#x200D;&#x180E;B</p>`, &Options{Uncompressed: true})
	for _, line := range bytes.Split(pdf, []byte("\n")) {
		if bytes.HasSuffix(line, []byte("TJ")) && bytes.Contains(line, []byte("<0000>")) {
			t.Errorf("missing glyph drawn for a joiner: %s", line)
		}
	}
}

// Positioned descendants of floats are painted in the enclosing stacking
// context: a z-index above a later positioned sibling wins.
func TestPositionedInFloatStacking(t *testing.T) {
	_, pdf := render(t, `<style>div div{width:20px;height:20px}</style><div>
<div style="float:left"><div style="position:relative;z-index:10;background:#00f"></div></div>
<div style="position:relative;background:#f00"></div></div>`, &Options{Uncompressed: true})
	blue, red := bytes.LastIndex(pdf, []byte("0 0 1 rg")), bytes.LastIndex(pdf, []byte("1 0 0 rg"))
	if blue < 0 || red < 0 || blue < red {
		t.Errorf("z-index 10 box painted before the positioned sibling (%d, %d)", blue, red)
	}
}

// A line too wide for the space beside floats goes below them.
func TestLineBelowFloats(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0;width:400px} span{display:inline-block;vertical-align:top;width:200px;height:50px}</style>
<div style="float:left;width:150px;height:75px"></div><div style="float:right;width:300px;height:75px"></div><span></span> <span id=s></span>`, nil)
	if s := boxesByID(doc)["s"][0].box; s.Y != 150 || s.X != 0 {
		t.Errorf("second inline block at %v,%v; want 0,150", s.X, s.Y)
	}
}

// A float that does not fit on a line waits for the line's end, and the
// floats after it are not placed above it; block formatting contexts next
// to floats ignore the margins that fill their line.
func TestFloatOrderAndBFCBesideFloats(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0} .f{float:left;height:20px}</style>
<div style="width:300px"><div class=f id=a style="width:200px"></div> <div class=f id=b style="width:150px"></div> <div class=f id=c style="width:50px"></div></div>
<div style="width:400px;clear:both"><div style="float:left;width:150px;height:75px"></div><div id=d style="overflow:hidden;width:200px;height:50px"></div></div>`, nil)
	b := boxesByID(doc)
	bb, c := b["b"][0].box, b["c"][0].box
	if bb.Y != 20 || c.Y < bb.Y {
		t.Errorf("floats b at %v and c at %v; want b at 20 and c not above", bb.Y, c.Y)
	}
	if d := b["d"][0].box; d.BorderBoxX() != 150 {
		t.Errorf("block formatting context at x=%v; want 150, beside the float", d.BorderBoxX())
	}
}

// Column groups and columns take part in collapsed borders.
func TestCollapsedColumnGroupBorders(t *testing.T) {
	doc, _ := render(t, `<table style="border-collapse:collapse"><colgroup style="border-top:3px solid"><col><col></colgroup>
<tr><td style="width:20px;height:20px"></td><td style="width:20px"></td></tr></table>`, nil)
	var table *layout.Box
	doc.pages[0].Box.Descendants(func(b *layout.Box) {
		if b.Kind == layout.KTable {
			table = b
		}
	})
	n := 0
	for _, s := range table.Collapse.CollapsedSegments(table) {
		if !s.Vertical && s.Width == 3 {
			n++
		}
	}
	if n == 0 {
		t.Error("no border from the column group")
	}
}

// Margins collapse through boxes holding only out-of-flow boxes and
// through intrinsic heights; boxes clipping fixed heights do not break.
func TestMarginsThroughPhantomLinesAndMonolithic(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0;size:400px 350px} body{margin:0}</style>
<div style="border-top:1px solid"><div style="margin-bottom:50px;height:10px"></div>
<div id=b style="margin-top:100px;position:relative"><div style="position:absolute"></div></div><div id=c style="margin-top:150px;height:10px"></div></div>
<div id=d style="height:min-content;border-top:1px solid"><div style="height:10px;margin-bottom:30px"></div></div>
<div style="overflow:hidden;height:100px"><div style="height:400px"></div></div>`, nil)
	b := boxesByID(doc)
	if c := b["c"][0].box; c.BorderBoxY() != 1+10+150 {
		t.Errorf("c at %v, want %v", c.BorderBoxY(), 1+10+150)
	}
	if d := b["d"][0].box; d.H != 10 {
		t.Errorf("min-content height %v, want 10", d.H)
	}
	if len(doc.pages) != 1 {
		t.Errorf("%d pages, want 1 (monolithic box)", len(doc.pages))
	}
}

// Inline tables are vertically aligned with the vertical-align of their
// table.
func TestInlineTableVerticalAlign(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div><span id=t style="display:inline-table;vertical-align:top;border-top:3px solid;width:50px"></span></div>`, nil)
	if tw := boxesByID(doc)["t"]; len(tw) == 0 || tw[0].box.Y != 0 {
		t.Errorf("inline table not at the top of its line: %+v", tw)
	}
}

// Absolutely positioned boxes in flex and grid items whose containing
// block is outside the items are laid out.
func TestAbsoluteInFlexAndGridItems(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div style="display:grid;position:relative;width:100px;height:100px"><div style="display:flex"><div id=a style="position:absolute;top:10px;width:30px;height:20px"></div></div></div>
<div style="display:flex"><div><div id=b style="position:absolute;top:150px;left:5px;width:30px;height:20px"></div></div></div>`, nil)
	b := boxesByID(doc)
	if a := b["a"][len(b["a"])-1].box; a.Y != 10 || a.W != 30 {
		t.Errorf("a at y=%v w=%v, want 10 and 30", a.Y, a.W)
	}
	if bb := b["b"][len(b["b"])-1].box; bb.Y != 150 || bb.X != 5 {
		t.Errorf("b at %v,%v, want 5,150", bb.X, bb.Y)
	}
}

// Line breaks have no width in intrinsic sizes, and lines holding only a
// float are not pushed below it.
func TestBreakIntrinsicWidthAndFloatOnlyLine(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0;font:20px monospace}</style>
<div id=a style="float:left">aaaa<br>aa</div><div style="clear:both;width:0"><span> <div id=f style="float:left;width:50px;height:50px"></div> </span></div>`, nil)
	b := boxesByID(doc)
	a := b["a"][0].box
	if a.W > 4*20*0.61 {
		t.Errorf("float width %v includes the line break", a.W)
	}
	_ = b["f"]
	var parent *layout.Box
	doc.pages[0].Box.Descendants(func(x *layout.Box) {
		if x.Kind == layout.KBlock && x.Style != nil && x.Style.Kw(css.PClear) == "both" {
			parent = x
		}
	})
	if parent == nil || parent.H != 0 {
		t.Errorf("block with only a float has height %v, want 0", parent.H)
	}
}

// Margins collapse through lines holding only floats, but not through
// formatting contexts holding floats.
func TestMarginsAndFloatOnlyContent(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0} div{width:200px}</style>
<div><span><div style="height:20px;margin-bottom:40px"></div></span><div style="float:left;width:80px;height:60px"></div><span><div id=b style="height:20px"></div></span></div>
<div id=r style="display:flow-root"><div style="float:left;height:10px;width:50%"></div> <div style="float:left;height:10px;width:50%"></div></div><div id=n style="height:5px"></div>`, nil)
	b := boxesByID(doc)
	if bb := b["b"][0].box; bb.Y != 60 {
		t.Errorf("second block at %v, want 60", bb.Y)
	}
	r, n := b["r"][0].box, b["n"][0].box
	if r.H != 10 || n.Y != r.Y+10 {
		t.Errorf("flow root height %v and next at %v; want 10 and %v", r.H, n.Y, r.Y+10)
	}
}

// Balanced columns are tall enough for their monolithic content, and flex
// containers whose content fits no column part go to the next one.
func TestColumnBalanceMonolithicFlex(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div id=m style="width:100px;columns:2;column-gap:0"><div style="height:20px"></div><div style="display:flex"><div style="contain:size;height:100px;width:50px"></div></div></div>`, nil)
	if m := boxesByID(doc)["m"][0].box; m.H < 100 {
		t.Errorf("balanced multicol height %v, want at least 100 (monolithic item)", m.H)
	}
}

// Leading collapsible spaces after a forced break are not in the
// max-content width; spaces before the end of a block hang only when they
// do not fit.
func TestMaxContentLeadingSpaceAndConditionalHang(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0;font:20px monospace}</style>
<div id=f style="float:left"><span style="white-space:pre">ab&#10;</span><span> cd</span></div>
<div style="clear:both;white-space:pre-wrap"><span id=s style="display:inline-block;text-align:right">x </span></div>`, nil)
	b := boxesByID(doc)
	if f := b["f"][0].box; f.W > 2*20*0.61 {
		t.Errorf("float width %v includes a leading space", f.W)
	}
	s := b["s"][0].box
	var tx float64 = -1
	s.Descendants(func(d *layout.Box) {
		if d.Kind == layout.KText && tx < 0 {
			tx = d.X
		}
	})
	if tx != s.ContentX() {
		t.Errorf("text at %v, want %v (the space does not hang)", tx, s.ContentX())
	}
}

// Tables with auto horizontal margins are centered (also when other
// margins are specified), in both directions.
func TestTableAutoMarginsCenter(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0;size:200px} body{margin:0} table{border-spacing:0} td{padding:0;width:50px;height:10px}</style>
<table id=a style="margin:0 auto"><tr><td></td></tr></table>
<table id=b style="margin:0 auto;direction:rtl"><tr><td></td></tr></table>
<div dir=rtl><table id=c style="margin:0 10px 0 0"><tr><td></td></tr></table></div>`, nil)
	b := boxesByID(doc)
	for _, id := range []string{"a", "b"} {
		if x := b[id][0].box.Children[0].BorderBoxX(); !near(x, 75) {
			t.Errorf("table %s at x=%v, want 75 (centered)", id, x)
		}
	}
	if x := b["c"][0].box.Children[0].BorderBoxX(); !near(x, 140) {
		t.Errorf("right-to-left table at x=%v, want 140", x)
	}
}

// Auto margins of flex items take the free space, on both axes, and
// nested flex containers keep the margins given by the flex algorithm.
func TestFlexAutoMargins(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0;size:200px} body{margin:0} .f{display:flex;height:50px} .f div{width:20px;height:10px}</style>
<div class=f><div id=a style="margin:auto"></div></div>
<div class=f><div></div><div id=b style="margin-left:auto"></div></div>
<div class=f style="flex-direction:column"><div id=c style="margin:0 auto"></div></div>
<div class=f style="justify-content:space-between"><span>x</span><nav id=n style="display:flex;width:40px"></nav></div>`, nil)
	b := boxesByID(doc)
	if a := b["a"][0].box; !near(a.BorderBoxX(), 90) || !near(a.BorderBoxY(), 20) {
		t.Errorf("item a at (%v, %v), want (90, 20)", a.BorderBoxX(), a.BorderBoxY())
	}
	if x := b["b"][0].box.BorderBoxX(); !near(x, 180) {
		t.Errorf("item b at x=%v, want 180", x)
	}
	if c := b["c"][0].box; !near(c.BorderBoxX(), 90) || !near(c.W, 20) {
		t.Errorf("column item c at x=%v width %v, want 90 and 20", c.BorderBoxX(), c.W)
	}
	if n := b["n"][0].box; !near(n.BorderBoxX(), 160) {
		t.Errorf("nested flex container at x=%v, want 160 (end of the line)", n.BorderBoxX())
	}
}

// A float that does not fit on a page continues on the next one, also in
// nested formatting contexts, and a box clearing it follows it.
func TestFloatSplitAcrossPages(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0;size:100px 40px} body{margin:0;font:20px/1 monospace} section{display:flow-root}</style>
<section><div id=f style="float:left;width:50px">a b c d e f</div><p id=p style="clear:left;margin:0">x</p></section>`, nil)
	b := boxesByID(doc)
	if n := len(b["f"]); n != 2 {
		t.Fatalf("float in %d fragments, want 2", n)
	}
	if p := b["p"][0]; p.page != 1 || !near(p.box.Y, 20) {
		t.Errorf("cleared paragraph on page %d at y=%v, want page 1 at 20", p.page, p.box.Y)
	}
}

// Rows that do not fit are split, unless nothing of their cells fits;
// continued tables with collapsed borders start with half the border above
// their first row.
func TestTableRowSplit(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0;size:100px 60px} body{margin:0;font:10px/1 monospace} table{border-collapse:collapse;border-spacing:0} td{padding:0;border:2px solid}</style>
<table><tr><td style="height:30px">a</td></tr><tr><td id=c>b<br>c<br>d<br>e</td></tr></table>
<table style="break-before:page"><tr><td style="height:46px">a</td></tr><tr><td id=d style="height:10px">b</td></tr></table>`, nil)
	b := boxesByID(doc)
	c := b["c"]
	if len(c) != 2 || c[0].page != 0 {
		t.Fatalf("cell in %d fragments starting on page %d, want 2 starting on page 0", len(c), c[0].page)
	}
	if d := b["d"][0]; d.page != 3 || !near(d.box.Y, 1) {
		t.Errorf("moved row on page %d at y=%v, want page 3 at 1 (half of the border)", d.page, d.box.Y)
	}
}

// Hard color stops and stops at the same position make sharp edges.
func TestGradientHardStops(t *testing.T) {
	render(t, `<style>@page{size:9px 5px;margin:0;background:linear-gradient(to right,blue 3px,blue 3px,red 3px,red 3px)}</style>`, nil)
	render(t, `<style>@page{size:6px;margin:0;background:radial-gradient(red -30%,blue -10%)}</style>`, nil)
	render(t, `<style>@page{size:9px 5px;margin:0;background:repeating-linear-gradient(to right,black 3px,black 3px,purple 3px,purple 3px)}</style>`, nil)
}

// Margin boxes with an empty content are generated; the overflow of the
// body is applied to the viewport (the body does not clip), and
// absolutely positioned boxes taller than the page continue on the next.
func TestPageBoxesAndViewport(t *testing.T) {
	doc, _ := render(t, `<style>@page{size:100px;margin:20px;@top-left{content:'';background:red}}
body{overflow:hidden;margin:0;font:10px/1 monospace} div{position:absolute;top:0;width:20px}</style>
<p>x</p><div id=a>a<br>a<br>a<br>a<br>a<br>a<br>a<br>a<br>a<br>a</div>`, nil)
	margins := 0
	var root *layout.Box
	for _, ch := range doc.pages[0].Box.Children {
		if ch.Kind == layout.KMargin {
			margins++
		} else {
			root = ch
		}
	}
	if margins != 1 {
		t.Errorf("%d margin boxes, want 1", margins)
	}
	if root == nil || !root.ViewportClip {
		t.Errorf("the root is not clipped by the page area")
	}
	if a := boxesByID(doc)["a"]; len(a) != 2 || a[1].page != 1 {
		t.Errorf("absolutely positioned box in %d fragments, want 2 on two pages", len(a))
	}
}

// aspect-ratio gives the auto size from the other one, with the content
// as minimum (unless the box clips), transferred min/max sizes and the
// box-sizing box (the content box for "auto && ratio").
func TestAspectRatio(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0;size:400px} body{margin:0} div div{width:100px}</style>
<div id=a style="width:200px;aspect-ratio:2/1"></div>
<div id=b style="height:50px;aspect-ratio:2;float:left"></div>
<div id=c style="width:100px;aspect-ratio:1;clear:both"><div style="height:150px"></div></div>
<div id=d style="width:100px;aspect-ratio:1;overflow:hidden"><div style="height:150px"></div></div>
<div id=e style="height:20px;aspect-ratio:1;position:absolute"><div></div></div>
<div id=f style="aspect-ratio:1;max-height:30px"></div>
<div id=g style="width:100px;aspect-ratio:1;box-sizing:border-box;padding-left:50px"></div>
<div id=h style="width:100px;aspect-ratio:auto 1;box-sizing:border-box;padding-left:50px"></div>`, nil)
	b := boxesByID(doc)
	for _, c := range []struct {
		id   string
		w, h float64
	}{{"a", 200, 100}, {"b", 100, 50}, {"c", 100, 150}, {"d", 100, 100}, {"e", 100, 20}, {"f", 30, 30}, {"g", 50, 100}, {"h", 50, 50}} {
		x := b[c.id][0].box
		if !near(x.W, c.w) || !near(x.H, c.h) {
			t.Errorf("box %s is %vx%v, want %vx%v", c.id, x.W, x.H, c.w, c.h)
		}
	}
}

// The @font-face rules of SVG images are loaded for their text.
func TestSVGFontFace(t *testing.T) {
	font, err := filepath.Abs("internal/fonts/testdata/sub.ttf")
	if err != nil {
		t.Fatal(err)
	}
	_, pdf := render(t, `<svg width="200" height="40" xmlns="http://www.w3.org/2000/svg"><style>
@font-face { font-family: SubFont; src: url(file://`+filepath.ToSlash(font)+`) } text { font-family: SubFont }
</style><text x="0" y="20">Hello</text></svg>`, &Options{Uncompressed: true})
	if !bytes.Contains(pdf, []byte("DejaVuSans")) {
		t.Errorf("the font of the SVG @font-face rule is not used")
	}
}

// On the first line, ::first-letter inherits from ::first-line: "inherit"
// gives the first line's value.
func TestFirstLetterInheritsFirstLine(t *testing.T) {
	doc, _ := render(t, `<style>p::first-line { color: blue } p::first-letter { color: inherit; font-size: 20px }</style><p>Hello</p>`, nil)
	var found bool
	for _, p := range doc.pages {
		p.Box.Descendants(func(b *layout.Box) {
			if b.Pseudo == "first-letter" {
				found = true
				if c := b.Style.Color(css.PColor); c.R != 0 || c.G != 0 || c.B != 1 {
					t.Errorf("first letter color is %v, want blue", c)
				}
			}
		})
	}
	if !found {
		t.Fatal("no first-letter box")
	}
}
