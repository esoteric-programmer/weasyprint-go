package draw

import (
	"github.com/esoteric-programmer/weasyprint-go/internal/bidi"
	"math"
	"unicode"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
	"github.com/esoteric-programmer/weasyprint-go/internal/fonts"
	"github.com/esoteric-programmer/weasyprint-go/internal/images"
	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
	"github.com/esoteric-programmer/weasyprint-go/internal/pdf"
	"github.com/esoteric-programmer/weasyprint-go/internal/text"
)

type glyphRun struct {
	face   *fonts.Face
	size   float64
	x, y   float64 // start, y relative to the baseline (down)
	offset bool    // a single offset glyph
	actual string  // ActualText of a single glyph
	mapped bool    // glyphs of a mapped cluster
	items  []any
	text   []string
}

// glyphText returns the text of glyph i for text extraction: the text of
// its cluster, or its own character in clusters of several glyphs.
func glyphText(runes []rune, glyphs []text.Glyph, i int) string {
	g := glyphs[i]
	same := func(j int) bool {
		return j >= 0 && j < len(glyphs) && glyphs[j].Start == g.Start && glyphs[j].End == g.End
	}
	if !same(i-1) && !same(i+1) {
		return string(runes[g.Start:g.End])
	}
	if g.Char != 0 {
		return string(g.Char)
	}
	return ""
}

func (cv *canvas) fontName(f *fonts.Font) (string, *fontEntry) {
	e := cv.r.fm.get(f)
	cv.fonts[e.name] = e.ref
	return e.name, e
}

// drawGlyphs draws glyphs starting at x on baseline y. advances gives the
// desired advance of each glyph (or nil to use the natural ones).
func (cv *canvas) drawGlyphs(runes []rune, glyphs []text.Glyph, advances []float64, x, y float64, color css.Color) float64 {
	var runs []*glyphRun
	var cur *glyphRun
	type colorGlyph struct {
		im      *images.Image
		x, size float64
		font    *fonts.Font
		id      uint16
	}
	var colored []colorGlyph
	for i, g := range glyphs {
		if g.Face == nil || (g.ID == 0 && clusterIgnorable(runes, g)) {
			if advances != nil {
				x += advances[i]
			} else {
				x += g.Advance
			}
			continue
		}
		_, e := cv.fontName(g.Face.Font)
		text := glyphText(runes, glyphs, i)
		actual := ""
		// Glyphs of mapped characters (emulated small caps: "ß" drawn as
		// "SS") stand for their own character; the cluster gets the
		// original text as ActualText, in a run of its own.
		inMapped := g.Mapped && i > 0 && glyphs[i-1].Mapped && glyphs[i-1].Start == g.Start && cur != nil && cur.mapped
		if g.Mapped {
			text = ""
			if g.Char != 0 {
				text = string(g.Char)
			}
			if !inMapped {
				actual = string(runes[g.Start:g.End])
			}
		} else if prev := e.used[g.ID]; prev != "" && text != "" && prev != text {
			// A glyph already mapped to another text (alternates...)
			// gets its text as ActualText.
			actual = text
		}
		// Glyphs offset from their pen position (attached marks) and
		// glyphs with ActualText get a run of their own.
		offset := g.XOff != 0 || g.YOff != 0
		isolate := offset || actual != ""
		if inMapped && !offset && cur.face == g.Face && cur.size == g.Size {
			// Same run as the previous glyph of the cluster.
		} else if cur == nil || cur.face != g.Face || cur.size != g.Size || isolate || cur.offset {
			cur = &glyphRun{face: g.Face, size: g.Size, x: x + g.XOff, y: -g.YOff, offset: isolate, actual: actual, mapped: g.Mapped && !offset}
			runs = append(runs, cur)
		}
		natural := g.Face.Font.Advance(g.ID) * g.Size / g.Face.Font.UnitsPerEm
		want := g.Advance
		if advances != nil {
			want = advances[i]
		}
		if g.Face.Font.HasColorBitmaps() {
			if im := cv.r.colorGlyph(g.Face.Font, g.ID); im != nil {
				colored = append(colored, colorGlyph{im, x + g.XOff, g.Size, g.Face.Font, g.ID})
			}
		}
		cur.items = append(cur.items, e.code(g.ID, text))
		if d := want - natural; math.Abs(d) > 1e-6 && (!isolate || cur.mapped) {
			cur.items = append(cur.items, -d*1000/g.Size)
		}
		x += want
	}
	if len(runs) == 0 {
		return x
	}
	cv.c.Save()
	cv.setFill(color)
	cv.c.BeginText()
	for _, r := range runs {
		name, _ := cv.fontName(r.face.Font)
		cv.c.SetFont(name, r.size)
		skew := 0.0
		if r.face.SynthItalic {
			skew = -0.2
		}
		cv.c.SetTextMatrix(1, 0, skew, -1, r.x, y+r.y)
		if r.face.SynthBold {
			cv.c.SetTextRender(2)
			cv.c.SetStrokeRGB(color.R, color.G, color.B)
			cv.c.SetLineWidth(r.size * 0.035)
		} else {
			cv.c.SetTextRender(0)
		}
		if r.actual != "" {
			cv.c.Op("/Span <</ActualText " + pdf.TextString(r.actual) + ">> BDC")
			cv.c.ShowGlyphs(r.items)
			cv.c.Op("EMC")
		} else {
			cv.c.ShowGlyphs(r.items)
		}
	}
	cv.c.EndText()
	cv.c.Restore()
	// Color bitmap glyphs are drawn as images, placed as WeasyPrint does:
	// the height is the advance of the glyph and the top is at the
	// baseline plus the ascent (in ems) minus the font size.
	for _, cg := range colored {
		f := cg.font
		d := f.Advance(cg.id) / f.UnitsPerEm
		if d <= 0 || cg.im.Height == 0 {
			continue
		}
		a := float64(cg.im.Width) / float64(cg.im.Height) * d
		top := y + f.Ascent/f.UnitsPerEm - cg.size
		cv.paintImage(cg.im, cg.x, top, a*cg.size, d*cg.size)
	}
	return x
}

func (cv *canvas) drawText(b *layout.Box, decos []decoration) {
	if b.Shaped == nil || b.Style.Kw(css.PVisibility) != "visible" {
		return
	}
	color := b.Style.Color(css.PColor)
	sh := b.Shaped
	glyphs := sh.GlyphsInRange(b.Start, b.End)
	advances := make([]float64, len(glyphs))
	total := 0.0
	tabs := 0
	for i, g := range glyphs {
		advances[i] = g.Advance
		for k := g.Start; k < g.End; k++ {
			switch sh.Runes[k] {
			case ' ', 0xa0:
				advances[i] += b.JustifySpacing
			case '\t':
				tabs++
			case '\n':
				advances[i] = 0
			}
		}
		total += advances[i]
	}
	var hsh *text.Shaped
	if b.Hyphen != "" {
		hsh = cv.r.shaper.Shape(b.Hyphen, b.Spec)
	}
	if tabs > 0 {
		tw := layout.TabWidths(b)
		k := 0
		for i, g := range glyphs {
			if sh.Runes[g.Start] == '\t' && k < len(tw) {
				advances[i] = tw[k]
				k++
			}
		}
	}
	runes := sh.Runes
	if b.BlockEllipsis != "" && !b.Spec.RTL {
		glyphs, advances, runes = cv.blockEllipsize(b, glyphs, advances, hsh != nil)
		hsh = nil
	}
	if cv.ellipsisRight != 0 && b.X+total > cv.ellipsisRight+1e-6 && !b.Spec.RTL {
		glyphs, advances, runes = cv.ellipsize(b, glyphs, advances, cv.ellipsisRight-b.X)
	}
	glyphs, advances = visualOrder(b, glyphs, advances)
	baseline := b.Y + b.Baseline
	// Text shadows.
	if shadows, ok := b.Style.Get(css.PTextShadow).([]css.Shadow); ok {
		for i := len(shadows) - 1; i >= 0; i-- {
			s := shadows[i]
			col := b.Style.ResolveColor(s.Color)
			cv.drawGlyphs(runes, glyphs, advances, b.X+s.X.V, baseline+s.Y.V, col)
		}
	}
	// Underlines and overlines are drawn below the text, line-through above.
	cv.drawDecorations(b, decos, baseline, false)
	x := cv.drawGlyphs(runes, glyphs, advances, b.X, baseline, color)
	if hsh != nil {
		cv.drawGlyphs(hsh.Runes, hsh.Glyphs, nil, x, baseline, color)
	}
	cv.drawDecorations(b, decos, baseline, true)
}

func (cv *canvas) drawDecorations(b *layout.Box, decos []decoration, baseline float64, through bool) {
	for _, d := range decos {
		if (d.line == "line-through") != through || d.line == "blink" {
			continue
		}
		m := b.Metrics
		if m.UnderlineThick == 0 {
			m = cv.r.shaper.PrimaryMetrics(b.Spec)
		}
		thick := m.UnderlineThick
		if l, ok := d.thickness.(css.Length); ok {
			thick = l.Resolve(b.Spec.Size)
		}
		if thick <= 0 {
			thick = b.Spec.Size / 16
		}
		var y float64
		switch d.line {
		case "underline":
			y = baseline + m.UnderlinePos + thick/2
			if l, ok := d.src.Get(css.PTextUnderlineOffset).(css.Length); ok {
				y = baseline + l.Resolve(b.Spec.Size) + thick/2
			}
		case "overline":
			y = baseline - m.Ascent + thick/2
		case "line-through":
			y = baseline - m.StrikeoutPos
			if m.StrikeoutThick > 0 && d.thickness == css.Keyword("auto") {
				thick = m.StrikeoutThick
			}
		}
		cv.drawDecorationLine(b.X, b.X+b.W, y, thick, d.style, d.color, b.X-cv.lineX)
	}
}

// drawDecorationLine draws a text decoration like WeasyPrint's draw_line;
// offset is the distance from the start of the line box, so that patterns
// continue between boxes.
func (cv *canvas) drawDecorationLine(x0, x1, y, thick float64, style string, color css.Color, offset float64) {
	if x1 <= x0 {
		return
	}
	c := cv.c
	c.Save()
	cv.setStroke(color)
	switch style {
	case "dashed":
		c.SetDash([]float64{5 * thick}, offset)
	case "dotted":
		c.SetLineCap(1)
		c.SetDash([]float64{0, 2 * thick}, offset)
	}
	switch style {
	case "double":
		c.SetLineWidth(thick / 3)
		c.MoveTo(x0, y-thick/3)
		c.LineTo(x1, y-thick/3)
		c.MoveTo(x0, y+thick/3)
		c.LineTo(x1, y+thick/3)
	case "wavy":
		r := 0.75 * thick
		c.Rect(x0, y-2*r, x1-x0, 4*r)
		c.Clip()
		c.SetLineWidth(thick)
		x := x0 - offset
		c.MoveTo(x, y)
		up := 1.0
		for x < x1 {
			c.CurveTo(x+r/2, y+up*r, x+3*r/2, y+up*r, x+2*r, y)
			x += 2 * r
			up = -up
		}
	default:
		c.SetLineWidth(thick)
		c.MoveTo(x0, y)
		c.LineTo(x1, y)
	}
	c.Stroke()
	c.Restore()
}

func (cv *canvas) drawLeader(b *layout.Box) {
	if b.W <= 0 || b.Leader == "" || b.Style.Kw(css.PVisibility) != "visible" {
		return
	}
	spec := layout.SpecFor(b.Style)
	sh := cv.r.shaper.Shape(b.Leader, spec)
	w := sh.Pos[len(sh.Runes)]
	if w <= 0 {
		return
	}
	// Leader patterns are aligned on the end of the line, and only whole
	// patterns are drawn.
	anchor := b.X + b.W + b.LeaderAnchor
	start := anchor - math.Floor((anchor-b.X)/w+1e-9)*w
	color := b.Style.Color(css.PColor)
	m := cv.r.shaper.PrimaryMetrics(spec)
	lh := b.Style.LineHeight(m.Ascent + m.Descent)
	baseline := b.Y + b.MT + (b.H+(lh-(m.Ascent+m.Descent)))/2
	baseline = b.Y + b.Baseline
	for x := start; x+w <= b.X+b.W+1e-6; x += w {
		cv.drawGlyphs(sh.Runes, sh.Glyphs, nil, x, baseline, color)
	}
}

// clusterIgnorable reports whether the missing glyph g is for a default
// ignorable character: its own when it starts the cluster, or one merged
// into the cluster of the preceding character (a joiner), which is hidden.
func clusterIgnorable(runes []rune, g text.Glyph) bool {
	if isIgnorable(runes[g.Start]) {
		return true
	}
	if g.Char != 0 {
		return isIgnorable(g.Char)
	}
	if g.Advance != 0 {
		return false
	}
	for i := g.Start + 1; i < g.End && i < len(runes); i++ {
		if isIgnorable(runes[i]) {
			return true
		}
	}
	return false
}

// isIgnorable reports whether r is a line break or a default ignorable
// character (not drawn when the font has no glyph for it).
func isIgnorable(r rune) bool {
	switch {
	case r == '\n', r == '\r', r == 0x00ad, r == 0x034f, r == 0x061c, r == 0x115f, r == 0x1160,
		r == 0x17b4, r == 0x17b5, r >= 0x180b && r <= 0x180f,
		r >= 0x200b && r <= 0x200f, r >= 0x202a && r <= 0x202e,
		r >= 0x2060 && r <= 0x206f, r == 0x3164, r >= 0xfe00 && r <= 0xfe0f,
		r == 0xfeff, r == 0xffa0, r >= 0xfff0 && r <= 0xfff8:
		return true
	}
	return false
}

// visualOrder reorders the glyphs of a text box for display with the
// Unicode bidirectional algorithm, the base direction being the direction
// of the box (as Pango does for each WeasyPrint text box), and mirrors
// glyphs on right-to-left levels.
func visualOrder(b *layout.Box, glyphs []text.Glyph, advances []float64) ([]text.Glyph, []float64) {
	if len(glyphs) == 0 {
		return glyphs, advances
	}
	runes := b.Shaped.Runes[b.Start:b.End]
	base := 0
	if b.Style.Kw(css.PDirection) == "rtl" {
		base = 1
	}
	if base == 0 && !bidi.HasRTL(runes) {
		return glyphs, advances
	}
	levels := bidi.Levels(runes, base)
	gl := make([]uint8, len(glyphs))
	for i, g := range glyphs {
		if k := g.Start - b.Start; k >= 0 && k < len(levels) {
			gl[i] = levels[k]
		}
	}
	order := bidi.Reorder(gl)
	og := make([]text.Glyph, len(glyphs))
	oa := make([]float64, len(glyphs))
	for v, l := range order {
		g := glyphs[l]
		if gl[l]%2 == 1 && g.Face != nil && g.End-g.Start == 1 {
			if m, ok := bidi.Mirror(b.Shaped.Runes[g.Start]); ok {
				if id := g.Face.Font.GlyphIndex(m); id != 0 {
					g.ID = id
				}
			}
		}
		og[v] = g
		oa[v] = advances[l]
	}
	return og, oa
}

type colorGlyphKey struct {
	font *fonts.Font
	id   uint16
}

// colorGlyph returns the decoded color bitmap of a glyph, or nil.
func (r *Renderer) colorGlyph(f *fonts.Font, id uint16) *images.Image {
	k := colorGlyphKey{f, id}
	if im, ok := r.colorGlyphs[k]; ok {
		return im
	}
	var im *images.Image
	if data := f.GlyphPNG(id); data != nil {
		im, _ = images.Decode(data, "image/png", "")
	}
	r.colorGlyphs[k] = im
	return im
}

// blockEllipsize appends the block-ellipsis of b, removing words at its end
// until the text and the ellipsis fit before b.EllipsisRight, like
// WeasyPrint. A hyphenated last word is removed.
func (cv *canvas) blockEllipsize(b *layout.Box, glyphs []text.Glyph, advances []float64, hyphenated bool) ([]text.Glyph, []float64, []rune) {
	rs := b.Shaped.Runes
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) }
	lastWordEnd := func(end int) int {
		for p := end - 1; p > b.Start; p-- {
			if isWord(rs[p-1]) && !isWord(rs[p]) {
				return p
			}
		}
		return -1
	}
	ell := cv.r.shaper.Shape(b.BlockEllipsis, b.Spec)
	ew := ell.Pos[len(ell.Runes)]
	width := b.EllipsisRight - b.X
	end := b.End
	if hyphenated {
		if e := lastWordEnd(end); e >= 0 {
			end = e
		}
	}
	widthTo := func(end int) float64 {
		w := 0.0
		for i, g := range glyphs {
			if g.End <= end {
				w += advances[i]
			}
		}
		return w
	}
	for widthTo(end)+ew > width+1e-6 {
		e := lastWordEnd(end)
		if e < 0 {
			break
		}
		end = e
	}
	var out []text.Glyph
	var outAdv []float64
	for i, g := range glyphs {
		if g.End <= end {
			out = append(out, g)
			outAdv = append(outAdv, advances[i])
		}
	}
	runes := append(append([]rune{}, rs[:end]...), ell.Runes...)
	for _, g := range ell.Glyphs {
		g.Start, g.End = g.Start+end, g.End+end
		out = append(out, g)
		outAdv = append(outAdv, g.Advance)
	}
	return out, outAdv, runes
}

// ellipsize cuts the end of the text so that it and a "…" fit in width, like
// Pango's end ellipsization used by WeasyPrint for text-overflow: ellipsis.
func (cv *canvas) ellipsize(b *layout.Box, glyphs []text.Glyph, advances []float64, width float64) ([]text.Glyph, []float64, []rune) {
	ell := cv.r.shaper.Shape("\u2026", b.Spec)
	ew := ell.Pos[len(ell.Runes)]
	used := 0.0
	n := 0
	for n < len(glyphs) && used+advances[n]+ew <= width+1e-6 {
		used += advances[n]
		n++
	}
	// Keep whole clusters.
	for n > 0 && n < len(glyphs) && glyphs[n].Start == glyphs[n-1].Start {
		n--
	}
	out := append([]text.Glyph{}, glyphs[:n]...)
	outAdv := append([]float64{}, advances[:n]...)
	end := b.End
	runes := append(append([]rune{}, b.Shaped.Runes[:end]...), '\u2026')
	for _, g := range ell.Glyphs {
		g.Start, g.End = end, end+1
		out = append(out, g)
		outAdv = append(outAdv, g.Advance)
	}
	return out, outAdv, runes
}
