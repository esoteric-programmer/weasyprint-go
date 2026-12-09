package weasyprint

import (
	"net/url"
	"strings"
	"testing"

	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
)

func svgURI(attrs string) string {
	return "data:image/svg+xml," + url.PathEscape(`<svg xmlns="http://www.w3.org/2000/svg" `+attrs+`><rect width="200" height="100"/></svg>`)
}

// An SVG image with a viewBox but no width or height has an intrinsic
// ratio but no intrinsic size: with an auto width and height, it is as
// wide as a block in normal flow, and its height follows the ratio.
func TestSVGViewBoxOnlySize(t *testing.T) {
	vb := svgURI(`viewBox="0 0 200 100"`)
	src := `<style>@page{size:400px 900px;margin:10px} body{margin:0} div{border:1px solid}</style>
<div><img src="VB"></div>
<div style="width:200px"><img src="VB" style="display:block"></div>
<div><img src="VB" style="height:30px"></div>
<div style="width:100px"><img src="VB" style="display:block;margin-left:10px;padding:5px;border:2px solid"></div>
<div style="width:200px"><img src="VB" style="min-width:300px"></div>
<div><img src="VB" style="max-width:100px"></div>
<div style="float:left"><img src="VB"></div>
<div style="clear:both"><img src="W"><img src="H"><img src="N"></div>
<div><img src="VB" style="position:absolute;left:200px;top:800px"></div>`
	src = strings.NewReplacer("VB", vb, `"W"`, `"`+svgURI(`width="80" viewBox="0 0 200 100"`)+`"`,
		`"H"`, `"`+svgURI(`height="40" viewBox="0 0 200 100"`)+`"`, `"N"`, `"`+svgURI(``)+`"`).Replace(src)
	doc, _ := render(t, src, nil)
	var got [][2]float64
	for _, p := range doc.pages {
		p.Box.Descendants(func(b *layout.Box) {
			if b.Kind == layout.KReplaced {
				got = append(got, [2]float64{b.W, b.H})
			}
		})
	}
	want := [][2]float64{
		{378, 189}, // the width of the line
		{200, 100}, // the width of the block
		{60, 30},   // specified height
		{76, 38},   // 100 - margin - padding - border
		{300, 150}, // min-width, height from the ratio
		{100, 50},  // max-width
		{300, 150}, // float: shrink-to-fit uses the 300×150 default size
		{80, 40},   // width only
		{80, 40},   // height only
		{300, 150}, // no size and no ratio
		{180, 90},  // absolute: the room right of its left offset
	}
	if len(got) != len(want) {
		t.Fatalf("got %d images: %v", len(got), got)
	}
	for i := range want {
		if !near(got[i][0], want[i][0]) || !near(got[i][1], want[i][1]) {
			t.Errorf("image %d: %v×%v, want %v×%v", i, got[i][0], got[i][1], want[i][0], want[i][1])
		}
	}
}

// An SVG image with only a width or a height (and no viewBox) has that
// intrinsic size and no ratio: the other dimension is the default one.
func TestSVGSingleDimension(t *testing.T) {
	src := `<style>@page{size:600px 600px;margin:0} body{margin:0}</style>
<div><img src="` + svgURI(`height="50"`) + `"></div><div><img src="` + svgURI(`width="80"`) + `"></div>`
	doc, _ := render(t, src, nil)
	var got [][2]float64
	doc.pages[0].Box.Descendants(func(b *layout.Box) {
		if b.Kind == layout.KReplaced {
			got = append(got, [2]float64{b.W, b.H})
		}
	})
	want := [][2]float64{{300, 50}, {80, 150}}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("sizes %v, want %v", got, want)
	}
}
