package draw

import (
	"math"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
)

func rgbToHSV(c css.Color) (float64, float64, float64) {
	mx := math.Max(c.R, math.Max(c.G, c.B))
	mn := math.Min(c.R, math.Min(c.G, c.B))
	v := mx
	if mx == mn {
		return 0, 0, v
	}
	s := (mx - mn) / mx
	rc, gc, bc := (mx-c.R)/(mx-mn), (mx-c.G)/(mx-mn), (mx-c.B)/(mx-mn)
	var h float64
	switch {
	case c.R == mx:
		h = bc - gc
	case c.G == mx:
		h = 2 + rc - bc
	default:
		h = 4 + gc - rc
	}
	h = math.Mod(h/6, 1)
	if h < 0 {
		h++
	}
	return h, s, v
}

func hsvToRGB(h, s, v float64, a float64) css.Color {
	if s == 0 {
		return css.Color{R: v, G: v, B: v, A: a}
	}
	i := math.Floor(h * 6)
	f := h*6 - i
	p, q, t := v*(1-s), v*(1-s*f), v*(1-s*(1-f))
	switch int(i) % 6 {
	case 0:
		return css.Color{R: v, G: t, B: p, A: a}
	case 1:
		return css.Color{R: q, G: v, B: p, A: a}
	case 2:
		return css.Color{R: p, G: v, B: t, A: a}
	case 3:
		return css.Color{R: p, G: q, B: v, A: a}
	case 4:
		return css.Color{R: t, G: p, B: v, A: a}
	}
	return css.Color{R: v, G: p, B: q, A: a}
}

// darken and lighten follow WeasyPrint's HSV-based 3D border colors.
func darken(c css.Color) css.Color {
	h, s, v := rgbToHSV(c)
	return hsvToRGB(h, s/1.25, v/1.5, c.A)
}

func lighten(c css.Color) css.Color {
	h, s, v := rgbToHSV(c)
	v = 1 - (1-v)/1.5
	if s != 0 {
		s = 1 - (1-s)/1.25
	}
	return hsvToRGB(h, s, v, c.A)
}

type sideInfo struct {
	width float64
	style string
	color css.Color
}

func (cv *canvas) fillRing(outer rect, or [4][2]float64, w [4]float64) {
	inner := rect{outer.x + w[3], outer.y + w[0], outer.w - w[1] - w[3], outer.h - w[0] - w[2]}
	pathRounded(cv.c, outer, or)
	if inner.w > 0 && inner.h > 0 {
		pathRounded(cv.c, inner, shrinkRadii(or, w[0], w[1], w[2], w[3]))
	}
	cv.c.FillEvenOdd()
}

func (cv *canvas) drawBorders(b *layout.Box) {
	if b.Style == nil {
		return
	}
	if b.Style.Kw(css.PVisibility) != "visible" {
		return
	}
	// A border image replaces the border.
	if k, ok := b.Style.Get(css.PBorderImageSource).(css.Keyword); !(ok && k == "none") {
		if cv.drawBorderImage(b, borderImage) {
			return
		}
	}
	widths := [4]float64{b.BT, b.BR, b.BB, b.BL}
	if widths == [4]float64{} {
		return
	}
	var sides [4]sideInfo
	for i := 0; i < 4; i++ {
		sides[i] = sideInfo{widths[i], b.Style.BorderStyle(i), b.Style.BorderColor(i)}
	}
	cv.drawBorderSides(borderRect(b), outerRadii(b), sides)
}

// drawBorderSides paints the borders of a box like WeasyPrint's
// draw_border: rounded rings for simple uniform borders, stroked lines
// for uniform dotted and dashed borders without radii, and otherwise each
// side clipped to its segment.
func (cv *canvas) drawBorderSides(outer rect, or [4][2]float64, sides [4]sideInfo) {
	var widths [4]float64
	styles := [4]string{}
	any := false
	for i, s := range sides {
		widths[i] = s.width
		if s.style == "none" || s.style == "hidden" {
			widths[i] = 0
		}
		if widths[i] > 0 {
			any = true
		}
		styles[i] = s.style
		if s.color.IsTransparent() {
			styles[i] = ""
		}
	}
	if !any {
		return
	}
	sameStyle, sameColor, sameWidth, four := true, true, true, true
	for i := 0; i < 4; i++ {
		if styles[i] != styles[0] {
			sameStyle = false
		}
		if sides[i].color != sides[0].color {
			sameColor = false
		}
		if widths[i] != widths[0] {
			sameWidth = false
		}
		if widths[i] == 0 {
			four = false
		}
	}
	if sameStyle && sameColor && four && (styles[0] == "solid" || styles[0] == "double") {
		cv.c.Save()
		cv.drawRoundedBorder(outer, or, widths, styles[0], [2]css.Color{sides[0].color})
		cv.c.Restore()
		return
	}
	if sameStyle && sameColor && four && sameWidth && !hasRadii(or) && (styles[0] == "dotted" || styles[0] == "dashed") {
		cv.c.Save()
		cv.drawDottedDashed(outer, styles[0], widths[0], sides[0].color)
		cv.c.Restore()
		return
	}
	// Sides are drawn one by one, in WeasyPrint's order.
	for _, i := range []int{2, 3, 1, 0} {
		if widths[i] <= 0 || styles[i] == "" {
			continue
		}
		cv.c.Save()
		clipBorderSegment(cv.c, styles[i], widths[i], i, outer, widths, or)
		cv.drawRoundedBorder(outer, or, widths, styles[i], styledColor(styles[i], sides[i].color, i))
		cv.c.Restore()
	}
}

// styledColor returns the colors of inset, outset, ridge and groove
// borders (two colors, inner half first, for ridge and groove).
func styledColor(style string, c css.Color, side int) [2]css.Color {
	topLeft := side == 0 || side == 3
	switch style {
	case "inset", "outset":
		if topLeft != (style == "inset") {
			return [2]css.Color{lighten(c)}
		}
		return [2]css.Color{darken(c)}
	case "ridge", "groove":
		if topLeft != (style == "ridge") {
			return [2]css.Color{lighten(c), darken(c)}
		}
		return [2]css.Color{darken(c), lighten(c)}
	}
	return [2]css.Color{c}
}

// drawRoundedBorder fills the border ring (WeasyPrint's draw_rounded_box).
func (cv *canvas) drawRoundedBorder(outer rect, or [4][2]float64, w [4]float64, style string, colors [2]css.Color) {
	ratio := func(f float64) (rect, [4][2]float64) {
		t, r, b, l := w[0]*f, w[1]*f, w[2]*f, w[3]*f
		return rect{outer.x + l, outer.y + t, outer.w - l - r, outer.h - t - b}, shrinkRadii(or, t, r, b, l)
	}
	padding, pr := ratio(1)
	if style == "ridge" || style == "groove" {
		half, hr := ratio(0.5)
		cv.setFill(colors[0])
		pathRounded(cv.c, padding, pr)
		pathRounded(cv.c, half, hr)
		cv.c.FillEvenOdd()
		cv.setFill(colors[1])
		pathRounded(cv.c, half, hr)
		pathRounded(cv.c, outer, or)
		cv.c.FillEvenOdd()
		return
	}
	cv.setFill(colors[0])
	pathRounded(cv.c, padding, pr)
	if style == "double" {
		a, ar := ratio(1.0 / 3)
		b, br := ratio(2.0 / 3)
		pathRounded(cv.c, a, ar)
		pathRounded(cv.c, b, br)
	}
	pathRounded(cv.c, outer, or)
	cv.c.FillEvenOdd()
}

// drawDottedDashed strokes a uniform dotted or dashed border without
// rounded corners, with dots or dashes on each corner.
func (cv *canvas) drawDottedDashed(outer rect, style string, width float64, col css.Color) {
	half := width / 2
	inset := 0.0
	if style == "dotted" {
		inset = half
	}
	dash := func(length float64) []float64 {
		if style == "dotted" {
			count := math.Max(2, math.Floor(length/(2*width))+1)
			return []float64{0, (length - width) / (count - 1)}
		}
		count := math.Floor(length/(6*width)) + 1
		d := length / (2*count - 1)
		return []float64{d, d}
	}
	cv.setStroke(col)
	cv.c.SetLineWidth(width)
	if style == "dotted" {
		cv.c.SetLineCap(1)
	} else {
		cv.c.SetLineCap(0)
	}
	x, y, w, h := outer.x, outer.y, outer.w, outer.h
	for _, s := range [][5]float64{
		{x + inset, y + half, x + w - inset, y + half, w},
		{x + w - half, y + inset, x + w - half, y + h - inset, h},
		{x + inset, y + h - half, x + w - inset, y + h - half, w},
		{x + half, y + inset, x + half, y + h - inset, h},
	} {
		cv.c.SetDash(dash(s[4]), 0)
		cv.c.MoveTo(s[0], s[1])
		cv.c.LineTo(s[2], s[3])
		cv.c.Stroke()
	}
}

func (cv *canvas) drawOutline(b *layout.Box) {
	s := b.Style
	st := s.Kw(css.POutlineStyle)
	w := s.Px(css.POutlineWidth, 0)
	if st == "none" || st == "hidden" || w <= 0 || s.Kw(css.PVisibility) != "visible" {
		return
	}
	if st == "auto" {
		st = "solid"
	}
	off := s.Px(css.POutlineOffset, 0)
	br := borderRect(b)
	outer := rect{br.x - off - w, br.y - off - w, br.w + 2*(off+w), br.h + 2*(off+w)}
	col := s.Color(css.POutlineColor)
	var sides [4]sideInfo
	for i := range sides {
		sides[i] = sideInfo{w, st, col}
	}
	cv.drawBorderSides(outer, [4][2]float64{}, sides)
}

// roundedBox is a rectangle with corner radii (top-left, top-right,
// bottom-right, bottom-left).
type roundedBox struct {
	rc rect
	r  [4][2]float64
}

// spreadBox moves and grows a rounded box like WeasyPrint's _spread_box.
func spreadBox(box roundedBox, spread, tx, ty float64) roundedBox {
	if spread == 0 && tx == 0 && ty == 0 {
		return box
	}
	out := roundedBox{rc: rect{box.rc.x + tx - spread, box.rc.y + ty - spread,
		math.Max(0, box.rc.w+2*spread), math.Max(0, box.rc.h+2*spread)}}
	for i, r := range box.r {
		if r[0] >= -spread && r[1] >= -spread && r[0] != 0 && r[1] != 0 {
			out.r[i] = [2]float64{r[0] + spread, r[1] + spread}
		}
	}
	return out
}

// drawBoxShadows draws box shadows like WeasyPrint: blur is drawn with
// gradients on the sides and corners of the shadow.
func (cv *canvas) drawBoxShadows(b *layout.Box, inset bool) {
	shadows, ok := b.Style.Get(css.PBoxShadow).([]css.Shadow)
	if !ok {
		return
	}
	box := roundedBox{borderRect(b), outerRadii(b)}
	for i := len(shadows) - 1; i >= 0; i-- {
		sh := shadows[i]
		if sh.Inset != inset {
			continue
		}
		col := b.Style.ResolveColor(sh.Color)
		spread := sh.Spread.V
		if inset {
			spread = -spread
		}
		cv.c.Save()
		cv.drawBoxShadow(box, sh.X.V, sh.Y.V, sh.Blur.V, spread, col, inset)
		cv.c.Restore()
	}
}

func (cv *canvas) drawBoxShadow(box roundedBox, tx, ty, blur, spread float64, col css.Color, inset bool) {
	c := cv.c
	cv.setFill(col)
	shadow := spreadBox(box, spread, tx, ty)
	inner := spreadBox(box, spread-blur, tx, ty)
	outer := spreadBox(box, spread+blur, tx, ty)
	path := func(rb roundedBox) { pathRounded(c, rb.rc, rb.r) }
	// Mask the original box.
	if !inset {
		path(outer)
	}
	path(box)
	c.ClipEvenOdd()
	if blur == 0 {
		if inset {
			path(box)
		}
		path(shadow)
		c.FillEvenOdd()
		return
	}
	if inset {
		path(box)
		path(outer)
		c.FillEvenOdd()
	} else {
		path(inner)
		c.Fill()
	}
	transparent := col
	transparent.A = 0
	in, out := css.Value(col), css.Value(transparent)
	if inset {
		in, out = out, in
	}
	x, y, w, h := inner.rc.x, inner.rc.y, inner.rc.w, inner.rc.h
	tl, tr, br, bl := inner.r[0], inner.r[1], inner.r[2], inner.r[3]
	px := func(v float64) *css.Length { l := css.Px(v); return &l }
	// Sides.
	sides := []struct{ angle, x, y, w, h float64 }{
		{0, x + tl[0], y - 2*blur, w - tl[0] - tr[0], 2 * blur},
		{math.Pi / 2, x + w, y + tr[1], 2 * blur, h - tr[1] - br[1]},
		{math.Pi, x + bl[0], y + h, w - bl[0] - br[0], 2 * blur},
		{3 * math.Pi / 2, x - 2*blur, y + tl[1], 2 * blur, h - tl[1] - bl[1]},
	}
	for _, sd := range sides {
		g := &css.Gradient{Angle: sd.angle, Stops: []css.ColorStop{{Color: in}, {Color: out, Hint: px(blur * 1.25)}}}
		cv.drawGradient(g, rect{sd.x, sd.y, sd.w, sd.h})
	}
	// Corners.
	c.Save()
	path(inner)
	path(outer)
	c.ClipEvenOdd()
	corners := []struct{ left, top, x, y, cx, cy float64 }{
		{100, 100, x - 2*blur, y - 2*blur, tl[0], tl[1]},
		{0, 100, x + w - tr[0], y - 2*blur, tr[0], tr[1]},
		{0, 0, x + w - br[0], y + h - br[1], br[0], br[1]},
		{100, 0, x - 2*blur, y + h - bl[1], bl[0], bl[1]},
	}
	for _, cr := range corners {
		cw, ch := 2*blur+cr.cx, 2*blur+cr.cy
		g := &css.Gradient{Radial: true, Shape: "ellipse", SizeIsLen: true,
			SizeLen:  [2]css.Length{css.Px(cw), css.Px(ch)},
			Position: css.Position{X: css.Percent(cr.left), Y: css.Percent(cr.top)},
			Stops:    []css.ColorStop{{Color: in, Pos: px(cr.cx)}, {Color: out, Hint: px(cr.cx + blur*1.25)}}}
		cv.drawGradient(g, rect{cr.x, cr.y, cw, ch})
	}
	c.Restore()
}

// drawCollapsedBorders draws the borders of a table in the collapsing
// border model.
func (cv *canvas) drawCollapsedBorders(t *layout.Box) {
	if t.Style.Kw(css.PVisibility) != "visible" || t.Collapse == nil {
		return
	}
	// Segments along the grid lines, like WeasyPrint.
	for _, seg := range t.Collapse.CollapsedSegments(t) {
		style := seg.Style
		switch style {
		case "inset":
			style = "ridge"
		case "outset":
			style = "groove"
		}
		side := 0
		if seg.Vertical {
			side = 3
		}
		cv.c.Save()
		cv.drawLine(seg.X1, seg.Y1, seg.X2, seg.Y2, seg.Width, style, styledColor(style, seg.Color, side))
		cv.c.Restore()
	}
}

// drawLine strokes a horizontal or vertical border line (WeasyPrint's
// draw_line).
func (cv *canvas) drawLine(x1, y1, x2, y2, width float64, style string, colors [2]css.Color) {
	vertical := x1 == x2
	line := func(off float64) {
		if vertical {
			cv.c.MoveTo(x1+off, y1)
			cv.c.LineTo(x2+off, y2)
		} else {
			cv.c.MoveTo(x1, y1+off)
			cv.c.LineTo(x2, y2+off)
		}
	}
	if style == "solid" {
		// The rectangle of the stroke: filled rectangles are rendered
		// the same way as backgrounds at fractional positions.
		cv.setFill(colors[0])
		if vertical {
			cv.c.Rect(x1-width/2, math.Min(y1, y2), width, math.Abs(y2-y1))
		} else {
			cv.c.Rect(math.Min(x1, x2), y1-width/2, math.Abs(x2-x1), width)
		}
		cv.c.Fill()
		return
	}
	if style != "ridge" && style != "groove" {
		cv.setStroke(colors[0])
	}
	switch style {
	case "dashed":
		cv.c.SetDash([]float64{5 * width}, 0)
	case "dotted":
		cv.c.SetLineCap(1)
		cv.c.SetDash([]float64{0, 2 * width}, 0)
	}
	switch style {
	case "double":
		cv.c.SetLineWidth(width / 3)
		line(-width / 3)
		line(width / 3)
	case "ridge", "groove":
		cv.c.SetLineWidth(width / 2)
		cv.setStroke(colors[0])
		line(width / 4)
		cv.c.Stroke()
		cv.setStroke(colors[1])
		line(-width / 4)
	default:
		cv.c.SetLineWidth(width)
		line(0)
	}
	cv.c.Stroke()
}

// drawColumnRules draws column rules between the columns of a multi-column
// container.
func (cv *canvas) drawColumnRules(b *layout.Box) {
	s := b.Style
	st := s.Kw(css.PColumnRuleStyle)
	w := s.Px(css.PColumnRuleWidth, 0)
	if st == "none" || st == "hidden" || w <= 0 || len(b.Children) < 2 {
		return
	}
	col := s.Color(css.PColumnRuleColor)
	for i := 1; i < len(b.Children); i++ {
		prev, cur := b.Children[i-1], b.Children[i]
		if !prev.IsColumn || !cur.IsColumn {
			continue
		}
		x := (prev.X + prev.MarginWidth() + cur.X) / 2
		top, h := b.ContentY(), b.H
		var sides [4]sideInfo
		sides[3] = sideInfo{w, st, col}
		cv.drawBorderSides(rect{x - w/2, top, w, h}, [4][2]float64{}, sides)
	}
}
