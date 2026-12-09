package weasyprint

import (
	"bytes"
	"math"
	"testing"
	"time"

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
