package weasyprint

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
)

// rasterize renders a one-page document at one pixel per CSS px.
func rasterize(t *testing.T, src string) image.Image {
	t.Helper()
	tool, err := exec.LookPath("pdftoppm")
	if err != nil {
		t.Skip("pdftoppm not found")
	}
	_, data := render(t, src, nil)
	dir := t.TempDir()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(tool, "-r", "96", "-png", "-singlefile", in, filepath.Join(dir, "out")).CombinedOutput(); err != nil {
		t.Fatalf("pdftoppm: %v %s", err, out)
	}
	f, err := os.Open(filepath.Join(dir, "out.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close() //nolint:errcheck // only read
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func checkPixel(t *testing.T, img image.Image, what string, x, y int, want [3]int) {
	t.Helper()
	c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	got := [3]int{int(c.R), int(c.G), int(c.B)}
	for i := range got {
		if d := got[i] - want[i]; d > 4 || d < -4 {
			t.Errorf("%s: pixel %d,%d is %v, want %v", what, x, y, got, want)
			return
		}
	}
}

// squareImage is a PNG image with an opaque square of the given color in
// the middle of transparent pixels.
func squareImage(c color.NRGBA) string {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40))
	for y := 10; y < 30; y++ {
		for x := 10; x < 30; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

const effectsPage = `<style>@page{size:100px 100px;margin:0} body{margin:0} div{width:40px;height:40px} img{display:block}</style>`

func TestFilterColors(t *testing.T) {
	red := squareImage(color.NRGBA{255, 0, 0, 255})
	for _, c := range []struct {
		filter string
		want   [3]int
	}{
		{"none", [3]int{255, 0, 0}},
		{"invert(1)", [3]int{0, 255, 255}},
		{"brightness(50%)", [3]int{128, 0, 0}},
		{"grayscale(1)", [3]int{54, 54, 54}},
		{"sepia(1)", [3]int{100, 89, 69}},
		{"opacity(.5)", [3]int{255, 128, 128}},
		{"hue-rotate(180deg)", [3]int{0, 109, 109}},
		// Functions are applied in order.
		{"brightness(0) invert(1)", [3]int{255, 255, 255}},
		{"invert(1) brightness(0)", [3]int{0, 0, 0}},
	} {
		img := rasterize(t, effectsPage+`<div style="background:red;filter:`+c.filter+`"></div><img src="`+red+`" style="filter:`+c.filter+`">`)
		checkPixel(t, img, c.filter+" on a background", 20, 20, c.want)
		checkPixel(t, img, c.filter+" on an image", 20, 60, c.want)
	}
	// The filters of an element apply to the result of those inside.
	img := rasterize(t, effectsPage+`<div style="filter:invert(1)"><div style="background:red;filter:brightness(0)"></div></div>`)
	checkPixel(t, img, "nested filters", 20, 20, [3]int{255, 255, 255})
}

func TestFilterShadowAndBlur(t *testing.T) {
	red := squareImage(color.NRGBA{255, 0, 0, 255})
	img := rasterize(t, effectsPage+`<div style="background:red;filter:drop-shadow(20px 20px 0 rgba(0,0,255,.5))"></div>`)
	checkPixel(t, img, "box", 30, 30, [3]int{255, 0, 0})
	checkPixel(t, img, "shadow of box", 50, 50, [3]int{128, 128, 255})
	checkPixel(t, img, "outside", 50, 10, [3]int{255, 255, 255})

	// The transparent pixels have no shadow, and the edge of a blurred
	// shadow has half of its opacity.
	img = rasterize(t, effectsPage+`<img src="`+red+`" style="filter:drop-shadow(40px 40px 4px blue)">`)
	checkPixel(t, img, "image", 20, 20, [3]int{255, 0, 0})
	checkPixel(t, img, "middle of blurred shadow", 60, 60, [3]int{0, 0, 255})
	checkPixel(t, img, "transparent part", 42, 42, [3]int{255, 255, 255})
	c := color.NRGBAModel.Convert(img.At(50, 60)).(color.NRGBA)
	if c.R < 80 || c.R > 170 || c.B < 250 {
		t.Errorf("edge of blurred shadow is %v", c)
	}

	// A blurred image bleeds out of its box.
	img = rasterize(t, effectsPage+`<div style="padding:20px"><img src="`+red+`" style="width:80px;height:80px;margin:-20px;filter:blur(3px)"></div>`)
	checkPixel(t, img, "middle of blurred image", 40, 40, [3]int{255, 0, 0})
	if c := color.NRGBAModel.Convert(img.At(17, 40)).(color.NRGBA); c.G < 130 || c.G > 254 {
		t.Errorf("edge of blurred image is %v", c)
	}
}

// Blurs that cannot be drawn are reported, and the element is kept.
func TestBlurWarning(t *testing.T) {
	var warnings []string
	render(t, `<p style="filter:blur(2px)">a</p>`, &Options{Warn: func(s string) { warnings = append(warnings, s) }})
	if len(warnings) != 1 || !strings.Contains(warnings[0], "blur()") {
		t.Errorf("warnings %q, want one about blur()", warnings)
	}
}

func TestMaskImage(t *testing.T) {
	red := squareImage(color.NRGBA{255, 255, 255, 255})
	white, blue := [3]int{255, 255, 255}, [3]int{0, 0, 255}
	half := [3]int{128, 128, 255}
	for _, c := range []struct {
		style           string
		topLeft, middle [3]int
	}{
		{"mask-image:none", blue, blue},
		{"mask-image:linear-gradient(transparent,transparent)", white, white},
		{"mask-image:linear-gradient(rgba(0,0,0,.5),rgba(0,0,0,.5))", half, half},
		{"mask-image:url(" + red + ")", white, blue},
		{"-webkit-mask-image:url(" + red + ")", white, blue},
		{"mask:url(" + red + ") -10px -10px no-repeat", blue, white},
		{"mask:url(" + red + ") center / 80px 80px no-repeat", blue, blue},
		// Opaque black is transparent in luminance masks.
		{"mask:linear-gradient(black,black) luminance", white, white},
		{"mask:linear-gradient(white,white) luminance", blue, blue},
		// Outside of the painting area, nothing is shown.
		{"mask:linear-gradient(black,black) content-box;padding:10px;box-sizing:border-box", white, blue},
		// Soft masks inside (a gradient with transparency) are kept.
		{"background:linear-gradient(rgba(0,0,255,.5),rgba(0,0,255,.50001));mask-image:url(" + red + ")", white, half},
	} {
		img := rasterize(t, effectsPage+`<div style="background:blue;`+c.style+`"></div>`)
		name := c.style[:min(len(c.style), 60)]
		checkPixel(t, img, name, 3, 3, c.topLeft)
		checkPixel(t, img, name, 25, 25, c.middle)
	}
}

// Auto heights of absolutely positioned flex and grid containers given by
// top and bottom are definite.
func TestAbsoluteFlexAndGridStretch(t *testing.T) {
	for _, display := range []string{"display:flex;flex-direction:column;justify-content:center", "display:flex;align-items:center",
		"display:grid;align-content:center", "display:grid;align-items:center"} {
		doc, _ := render(t, `<style>@page{margin:0;size:400px} body{margin:0} #cb{position:relative;height:300px}</style>
<div id=cb><div id=abs style="position:absolute;top:20px;bottom:40px;padding:5px;margin:3px;`+display+`"><div id=item style="height:50px;width:50px"></div></div></div>`, nil)
		b := boxesByID(doc)
		if len(b["abs"]) != 1 || len(b["item"]) != 1 {
			t.Fatalf("%s: boxes missing", display)
		}
		if h := b["abs"][0].box.H; !near(h, 300-20-40-16) {
			t.Errorf("%s: container height %v, want 224", display, h)
		}
		if y := b["item"][0].box.BorderBoxY(); !near(y, 28+(224-50)/2) {
			t.Errorf("%s: item at %v, want 115", display, y)
		}
	}
	doc, _ := render(t, `<div style="float:left;width:100px;display:grid;grid-template-columns:1fr 1fr"><i id=a>a</i><i id=b>b</i></div>`, nil)
	b := boxesByID(doc)
	if a, c := b["a"][0].box, b["b"][0].box; !near(a.Y, c.Y) || !near(c.X-a.X, 50) {
		t.Errorf("floated grid: items at %v,%v and %v,%v", a.X, a.Y, c.X, c.Y)
	}
}

func TestFlexBaseline(t *testing.T) {
	line := func(b *layout.Box) float64 {
		y := -1.0
		b.Descendants(func(d *layout.Box) {
			if d.Kind == layout.KLine && y < 0 {
				y = d.Y + d.Baseline
			}
		})
		return y
	}
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div id=row style="display:flex;align-items:baseline"><div id=a style="font-size:10px">a</div><div id=b style="font-size:40px;padding-top:7px">b</div>
<div id=c style="height:12px;width:5px"></div><div id=d style="align-self:flex-start">d</div></div>`, nil)
	b := boxesByID(doc)
	get := func(id string) *layout.Box { return b[id][0].box }
	want := line(get("b"))
	if y := line(get("a")); !near(y, want) {
		t.Errorf("baseline of a at %v, want %v", y, want)
	}
	if c := get("c"); !near(c.Y+12, want) {
		t.Errorf("bottom of the empty item at %v, want %v", c.Y+12, want)
	}
	if y := get("d").Y; !near(y, 0) {
		t.Errorf("flex-start item at %v, want 0", y)
	}
	if h := get("row").H; !near(h, get("b").MarginHeight()) {
		t.Errorf("row height %v, want %v", h, get("b").MarginHeight())
	}
}

func TestPDFXWarnings(t *testing.T) {
	for _, c := range []struct {
		src, variant string
		want         []string
	}{
		{`<p>a</p>`, "pdf/x-4", []string{"output intent", "RGB"}},
		{`<p style="color:device-cmyk(0 0 0 1)">a</p>`, "pdf/x-4", []string{"output intent"}},
		{`<p style="color:device-cmyk(0 0 0 1);opacity:.5">a</p>`, "pdf/x-1a", []string{"output intent", "transparency"}},
		{`<p>a</p>`, "pdf/a-3b", nil},
	} {
		var got []string
		opts := &Options{Warn: func(s string) {
			if strings.HasPrefix(s, "PDF/X") {
				got = append(got, s)
			}
		}}
		opts.Variant = c.variant
		render(t, c.src, opts)
		if len(got) != len(c.want) {
			t.Errorf("%s %s: warnings %q, want %q", c.variant, c.src, got, c.want)
			continue
		}
		for i, w := range c.want {
			if !strings.Contains(got[i], w) {
				t.Errorf("%s %s: warning %q, want %q", c.variant, c.src, got[i], w)
			}
		}
	}
}

func TestGridContentDistribution(t *testing.T) {
	for _, c := range []struct {
		align  string
		y1, y2 float64
	}{{"normal", 0, 20}, {"center", 30, 50}, {"end", 60, 80}, {"space-between", 0, 80}, {"space-around", 15, 65}, {"space-evenly", 20, 60}} {
		doc, _ := render(t, `<style>@page{margin:0} body{margin:0} p{margin:0}</style>
<div style="display:grid;width:100px;height:100px;grid-template:20px 20px/20px 20px;align-content:`+c.align+`;justify-content:`+c.align+`"><p id=a></p><p></p><p></p><p id=b></p></div>`, nil)
		b := boxesByID(doc)
		for id, want := range map[string]float64{"a": c.y1, "b": c.y2} {
			if x, y := b[id][0].box.X, b[id][0].box.Y; !near(x, want) || !near(y, want) {
				t.Errorf("%s: item %s at %v,%v, want %v", c.align, id, x, y, want)
			}
		}
	}
}

// Filtered and masked elements are still clipped by their ancestors.
func TestFilterClippedByAncestors(t *testing.T) {
	blue, white := [3]int{0, 0, 255}, [3]int{255, 255, 255}
	for _, style := range []string{"filter:invert(1)", "background:blue;mask-image:linear-gradient(black,black)", "filter:invert(1) drop-shadow(5px 5px 0 blue)"} {
		for _, outer := range []string{"", "position:relative", "filter:brightness(1)", "float:left"} {
			img := rasterize(t, effectsPage+`<div style="overflow:hidden;border-radius:10px;`+outer+`"><div style="width:80px;height:80px;background:yellow;`+style+`"></div></div>`)
			checkPixel(t, img, style+" in "+outer, 20, 20, blue)
			checkPixel(t, img, style+" in "+outer, 60, 20, white)
			checkPixel(t, img, style+" in "+outer, 1, 1, white)
		}
	}
	// Other units of the same clipping box are painted as before.
	img := rasterize(t, effectsPage+`<div style="overflow:hidden"><div style="background:blue;filter:brightness(1)"><div style="width:80px;background:blue"></div></div></div><div style="background:blue"></div>`)
	checkPixel(t, img, "after the clip", 20, 60, blue)
}

func TestMaskNoClip(t *testing.T) {
	for _, mask := range []string{"mask-image:linear-gradient(black,black);mask-clip:no-clip", "mask:linear-gradient(black,black) no-clip"} {
		img := rasterize(t, effectsPage+`<div style="`+mask+`"><div style="width:80px;background:blue"></div></div>`)
		checkPixel(t, img, mask, 60, 20, [3]int{0, 0, 255})
	}
}

// The baseline of an item can be outside of it.
func TestFlexBaselineOutside(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style>
<div id=row style="display:flex;align-items:baseline"><div style="height:100px"><div style="margin-top:200px">a</div></div></div>`, nil)
	b := boxesByID(doc)
	if h := b["row"][0].box.H; !near(h, 100) {
		t.Errorf("row height %v, want 100", h)
	}
}
