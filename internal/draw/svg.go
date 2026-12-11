package draw

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
	"github.com/esoteric-programmer/weasyprint-go/internal/fetch"
	"github.com/esoteric-programmer/weasyprint-go/internal/html"
	"github.com/esoteric-programmer/weasyprint-go/internal/images"
	"github.com/esoteric-programmer/weasyprint-go/internal/pdf"
	"github.com/esoteric-programmer/weasyprint-go/internal/text"
)

var svgInherited = map[string]bool{
	"fill": true, "fill-opacity": true, "fill-rule": true, "stroke": true,
	"stroke-width": true, "stroke-opacity": true, "stroke-linecap": true,
	"stroke-linejoin": true, "stroke-miterlimit": true, "stroke-dasharray": true,
	"stroke-dashoffset": true, "font-family": true, "font-size": true,
	"font-weight": true, "font-style": true, "text-anchor": true, "color": true,
	"visibility": true, "letter-spacing": true, "word-spacing": true,
	"dominant-baseline": true, "font": true, "text-decoration": true, "clip-rule": true,
	"marker": true, "marker-start": true, "marker-mid": true, "marker-end": true,
	"direction": true,
}

var svgProps = map[string]bool{
	"fill": true, "fill-opacity": true, "fill-rule": true, "stroke": true,
	"stroke-width": true, "stroke-opacity": true, "stroke-linecap": true,
	"stroke-linejoin": true, "stroke-miterlimit": true, "stroke-dasharray": true,
	"stroke-dashoffset": true, "font-family": true, "font-size": true,
	"font-weight": true, "font-style": true, "text-anchor": true, "color": true,
	"visibility": true, "display": true, "opacity": true, "stop-color": true,
	"stop-opacity": true, "clip-path": true, "letter-spacing": true,
	"dominant-baseline": true, "transform": false, "clip-rule": true,
	"marker": true, "marker-start": true, "marker-mid": true, "marker-end": true,
	"mask": true, "filter": true, "mask-type": true, "overflow": true,
	"direction": true,
}

type svgRenderer struct {
	cv    *canvas
	svg   *images.SVG
	depth int
	vw    float64 // viewport width/height for percentages
	vh    float64
	// initial is the style the root element inherits from.
	initial svgStyle
}

type svgStyle map[string]string

func (sr *svgRenderer) style(n *html.Node, parent svgStyle) svgStyle {
	st := svgStyle{}
	for k, v := range parent {
		if svgInherited[k] {
			st[k] = v
		}
	}
	for _, a := range n.Attrs {
		name := strings.ToLower(a.Name)
		if name == "font" {
			sr.expandFont(st, strings.TrimSpace(a.Value))
		} else if svgProps[name] {
			st[name] = strings.TrimSpace(a.Value)
		}
	}
	// <style> rules, by specificity then order.
	type match struct {
		spec  css.Specificity
		order int
		decls []css.Declaration
	}
	var matches []match
	for _, r := range sr.svg.Rules {
		for _, sel := range r.Selectors {
			if sel.PseudoElement == "" && sel.Match(n) {
				matches = append(matches, match{sel.Specificity, r.Order, r.Decls})
			}
		}
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].spec != matches[j].spec {
			return matches[i].spec.Less(matches[j].spec)
		}
		return matches[i].order < matches[j].order
	})
	apply := func(decls []css.Declaration) {
		for _, d := range decls {
			v := strings.TrimSpace(css.Serialize(d.Value))
			if d.Name == "font" {
				sr.expandFont(st, v)
				continue
			}
			st[d.Name] = v
		}
	}
	for _, m := range matches {
		apply(m.decls)
	}
	if s, ok := n.Attr("style"); ok {
		decls, _ := css.ParseDeclarations(css.Tokenize(s))
		apply(decls)
	}
	for k, v := range st {
		if v == "inherit" {
			st[k] = parent[k]
		}
	}
	return st
}

func (sr *svgRenderer) expandFont(st svgStyle, v string) {
	parts := strings.Fields(v)
	for i, p := range parts {
		if l, ok := images.ParseLength(strings.Split(p, "/")[0], 0, 16); ok && (strings.ContainsAny(p, "0123456789")) {
			st["font-size"] = fmt.Sprint(l)
			st["font-family"] = strings.Join(parts[i+1:], " ")
			return
		}
		switch p {
		case "bold", "bolder":
			st["font-weight"] = "bold"
		case "italic", "oblique":
			st["font-style"] = "italic"
		}
	}
}

func (st svgStyle) num(name string, def float64) float64 {
	v, ok := st[name]
	if !ok || v == "" {
		return def
	}
	if strings.HasSuffix(v, "%") {
		f, err := strconv.ParseFloat(strings.TrimSuffix(v, "%"), 64)
		if err == nil {
			return f / 100
		}
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func (sr *svgRenderer) fontSize(st svgStyle) float64 {
	if v, ok := st["font-size"]; ok {
		if l, ok := images.ParseLength(v, 16, 16); ok {
			return l
		}
	}
	return 16
}

func (sr *svgRenderer) length(st svgStyle, v string, ref float64) float64 {
	l, _ := images.ParseLength(v, ref, sr.fontSize(st))
	return l
}

func (sr *svgRenderer) color(st svgStyle, v string) (css.Color, bool) {
	v = strings.TrimSpace(v)
	if v == "" || v == "none" || v == "transparent" {
		return css.Color{}, false
	}
	c, cur, ok := css.ParseColor(v)
	if cur {
		if col, ok := st["color"]; ok && !strings.EqualFold(col, "currentcolor") {
			return sr.color(st, col)
		}
		return css.Color{A: 1}, true
	}
	return c, ok
}

// ---------------------------------------------------------------- entry

func (cv *canvas) drawSVG(s *images.SVG, x, y, w, h float64) {
	sr := &svgRenderer{cv: cv, svg: s}
	cv.c.Save()
	cv.c.Rect(x, y, w, h)
	cv.c.Clip()
	cv.c.Transform(1, 0, 0, 1, x, y)
	sr.vw, sr.vh = w, h
	if s.HasViewBox && s.ViewBox[2] > 0 && s.ViewBox[3] > 0 {
		sr.viewBoxTransform(s.ViewBox, w, h, images.Attr(s.Root, "preserveAspectRatio"))
		sr.vw, sr.vh = s.ViewBox[2], s.ViewBox[3]
	} else if s.Width > 0 && s.Height > 0 {
		cv.c.Transform(w/s.Width, 0, 0, h/s.Height, 0, 0)
		sr.vw, sr.vh = s.Width, s.Height
	}
	root := svgStyle{"fill": "black", "stroke": "none", "font-size": "16", "font-family": "sans-serif"}
	sr.initial = root
	st := sr.style(s.Root, root)
	sr.children(s.Root, st)
	cv.c.Restore()
}

func (sr *svgRenderer) viewBoxTransform(vb [4]float64, w, h float64, par string) {
	m := viewBoxMatrix(vb, w, h, par)
	sr.cv.c.Transform(m[0], m[1], m[2], m[3], m[4], m[5])
}

// viewBoxMatrix returns the matrix mapping a viewBox to a w×h viewport.
func viewBoxMatrix(vb [4]float64, w, h float64, par string) []float64 {
	par = strings.TrimSpace(par)
	sx, sy := w/vb[2], h/vb[3]
	align := "xmidymid"
	slice := false
	if par != "" {
		f := strings.Fields(strings.ToLower(par))
		align = f[0]
		if len(f) > 1 && f[1] == "slice" {
			slice = true
		}
	}
	tx, ty := -vb[0]*sx, -vb[1]*sy
	if align != "none" {
		s := math.Min(sx, sy)
		if slice {
			s = math.Max(sx, sy)
		}
		sx, sy = s, s
		tx, ty = -vb[0]*s, -vb[1]*s
		ex, ey := w-vb[2]*s, h-vb[3]*s
		if strings.Contains(align, "xmid") {
			tx += ex / 2
		} else if strings.Contains(align, "xmax") {
			tx += ex
		}
		if strings.Contains(align, "ymid") {
			ty += ey / 2
		} else if strings.Contains(align, "ymax") {
			ty += ey
		}
	}
	return []float64{sx, 0, 0, sy, tx, ty}
}

func (sr *svgRenderer) children(n *html.Node, st svgStyle) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			sr.node(c, st)
		}
	}
}

// parseTransform parses an SVG transform attribute into a matrix.
func parseTransform(s string) []float64 {
	m := []float64{1, 0, 0, 1, 0, 0}
	mul := func(t []float64) {
		a := m
		m = []float64{
			t[0]*a[0] + t[1]*a[2], t[0]*a[1] + t[1]*a[3],
			t[2]*a[0] + t[3]*a[2], t[2]*a[1] + t[3]*a[3],
			t[4]*a[0] + t[5]*a[2] + a[4], t[4]*a[1] + t[5]*a[3] + a[5],
		}
	}
	for {
		s = strings.TrimLeft(s, " ,\t\n")
		open := strings.IndexByte(s, '(')
		if open < 0 {
			break
		}
		close := strings.IndexByte(s, ')')
		if close < open {
			break
		}
		name := strings.ToLower(strings.TrimSpace(s[:open]))
		// Arguments, with optional units (CSS transform functions).
		var args []float64
		for _, a := range strings.FieldsFunc(s[open+1:close], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
			unit := strings.TrimLeft(a, "+-.0123456789eE")
			num := strings.TrimSuffix(a, unit)
			if strings.HasPrefix(unit, "e") || strings.HasPrefix(unit, "E") {
				unit, num = "", a
			}
			v, err := strconv.ParseFloat(num, 64)
			if err != nil {
				continue
			}
			switch strings.ToLower(unit) {
			case "grad":
				v = v * 360 / 400
			case "rad":
				v = v * 180 / math.Pi
			case "turn":
				v *= 360
			}
			args = append(args, v)
		}
		s = s[close+1:]
		arg := func(i int, d float64) float64 {
			if i < len(args) {
				return args[i]
			}
			return d
		}
		switch name {
		case "matrix":
			if len(args) == 6 {
				mul(args)
			}
		case "translate":
			mul([]float64{1, 0, 0, 1, arg(0, 0), arg(1, 0)})
		case "translatex":
			mul([]float64{1, 0, 0, 1, arg(0, 0), 0})
		case "translatey":
			mul([]float64{1, 0, 0, 1, 0, arg(0, 0)})
		case "scale":
			sx := arg(0, 1)
			mul([]float64{sx, 0, 0, arg(1, sx), 0, 0})
		case "scalex":
			mul([]float64{arg(0, 1), 0, 0, 1, 0, 0})
		case "scaley":
			mul([]float64{1, 0, 0, arg(0, 1), 0, 0})
		case "skew":
			mul([]float64{1, math.Tan(arg(1, 0) * math.Pi / 180), math.Tan(arg(0, 0) * math.Pi / 180), 1, 0, 0})
		case "rotate":
			a := arg(0, 0) * math.Pi / 180
			cx, cy := arg(1, 0), arg(2, 0)
			mul([]float64{1, 0, 0, 1, cx, cy})
			mul([]float64{math.Cos(a), math.Sin(a), -math.Sin(a), math.Cos(a), 0, 0})
			mul([]float64{1, 0, 0, 1, -cx, -cy})
		case "skewx":
			mul([]float64{1, 0, math.Tan(arg(0, 0) * math.Pi / 180), 1, 0, 0})
		case "skewy":
			mul([]float64{1, math.Tan(arg(0, 0) * math.Pi / 180), 0, 1, 0, 0})
		}
	}
	return m
}

func (sr *svgRenderer) node(n *html.Node, parent svgStyle) {
	tag := strings.ToLower(n.Tag)
	switch tag {
	case "defs", "symbol", "clippath", "lineargradient", "radialgradient", "style", "title",
		"desc", "metadata", "mask", "pattern", "marker", "script", "filter":
		return
	}
	st := sr.style(n, parent)
	if st["display"] == "none" {
		return
	}
	sr.depth++
	defer func() { sr.depth-- }()
	if sr.depth > 64 {
		return
	}
	c := sr.cv.c
	c.Save()
	defer c.Restore()
	if t := images.Attr(n, "transform"); t != "" {
		m := parseTransform(t)
		// transform-origin moves the origin of the transformation.
		ox, oy := 0.0, 0.0
		if o := images.Attr(n, "transform-origin"); o != "" {
			parts := strings.Fields(strings.ReplaceAll(o, ",", " "))
			if len(parts) > 0 {
				ox = sr.length(st, parts[0], sr.vw)
			}
			if len(parts) > 1 {
				oy = sr.length(st, parts[1], sr.vh)
			}
		}
		c.Transform(1, 0, 0, 1, ox, oy)
		c.Transform(m[0], m[1], m[2], m[3], m[4], m[5])
		c.Transform(1, 0, 0, 1, -ox, -oy)
	}
	op := st.num("opacity", 1)
	if op <= 0 {
		return
	}
	if f := st["filter"]; strings.HasPrefix(f, "url(") {
		sr.applyFilter(f, n, st)
	}
	if m := st["mask"]; strings.HasPrefix(m, "url(") {
		sr.applyMask(m, n, st)
	}
	grouped := op < 1
	if grouped {
		sr.cv.pushGroup()
	}
	if cp := st["clip-path"]; strings.HasPrefix(cp, "url(") {
		sr.applyClip(cp, n, st)
	}
	switch tag {
	case "g", "a", "switch":
		sr.children(n, st)
	case "svg":
		sr.nestedSVG(n, st)
	case "use":
		sr.use(n, st)
	case "image":
		sr.image(n, st)
	case "text":
		sr.text(n, st)
	default:
		if segs := sr.shape(n, st); segs != nil {
			sr.paintPath(segs, st, tag != "line" && tag != "polyline" || true)
			switch tag {
			case "path", "line", "polyline", "polygon":
				sr.drawMarkers(segs, st)
			}
		}
	}
	if grouped {
		name := sr.cv.popGroup([4]float64{-1e5, -1e5, 1e5, 1e5})
		c.SetState(sr.cv.alphaState(op, op))
		c.DrawXObject(name)
	}
}

func (sr *svgRenderer) attrLen(n *html.Node, st svgStyle, name string, ref float64) float64 {
	return sr.length(st, images.Attr(n, name), ref)
}

// shape returns the path of a basic shape element.
func (sr *svgRenderer) shape(n *html.Node, st svgStyle) []images.PathSeg {
	tag := strings.ToLower(n.Tag)
	W, H := sr.vw, sr.vh
	switch tag {
	case "path":
		return images.ParsePath(images.Attr(n, "d"))
	case "rect":
		x, y := sr.attrLen(n, st, "x", W), sr.attrLen(n, st, "y", H)
		w, h := sr.attrLen(n, st, "width", W), sr.attrLen(n, st, "height", H)
		if w <= 0 || h <= 0 {
			return nil
		}
		rxs, rys := images.Attr(n, "rx"), images.Attr(n, "ry")
		rx, ry := sr.length(st, rxs, W), sr.length(st, rys, H)
		if rxs == "" {
			rx = ry
		}
		if rys == "" {
			ry = rx
		}
		rx, ry = math.Min(rx, w/2), math.Min(ry, h/2)
		if rx <= 0 || ry <= 0 {
			return []images.PathSeg{{Op: 'M', Pts: []float64{x, y}}, {Op: 'L', Pts: []float64{x + w, y}},
				{Op: 'L', Pts: []float64{x + w, y + h}}, {Op: 'L', Pts: []float64{x, y + h}}, {Op: 'Z'}}
		}
		k := kappa
		return []images.PathSeg{
			{Op: 'M', Pts: []float64{x + rx, y}},
			{Op: 'L', Pts: []float64{x + w - rx, y}},
			{Op: 'C', Pts: []float64{x + w - rx + rx*k, y, x + w, y + ry - ry*k, x + w, y + ry}},
			{Op: 'L', Pts: []float64{x + w, y + h - ry}},
			{Op: 'C', Pts: []float64{x + w, y + h - ry + ry*k, x + w - rx + rx*k, y + h, x + w - rx, y + h}},
			{Op: 'L', Pts: []float64{x + rx, y + h}},
			{Op: 'C', Pts: []float64{x + rx - rx*k, y + h, x, y + h - ry + ry*k, x, y + h - ry}},
			{Op: 'L', Pts: []float64{x, y + ry}},
			{Op: 'C', Pts: []float64{x, y + ry - ry*k, x + rx - rx*k, y, x + rx, y}},
			{Op: 'Z'},
		}
	case "circle", "ellipse":
		cx, cy := sr.attrLen(n, st, "cx", W), sr.attrLen(n, st, "cy", H)
		var rx, ry float64
		if tag == "circle" {
			r := sr.attrLen(n, st, "r", math.Hypot(W, H)/math.Sqrt2)
			rx, ry = r, r
		} else {
			rx, ry = sr.attrLen(n, st, "rx", W), sr.attrLen(n, st, "ry", H)
		}
		if rx <= 0 || ry <= 0 {
			return nil
		}
		k := kappa
		return []images.PathSeg{
			{Op: 'M', Pts: []float64{cx + rx, cy}},
			{Op: 'C', Pts: []float64{cx + rx, cy + ry*k, cx + rx*k, cy + ry, cx, cy + ry}},
			{Op: 'C', Pts: []float64{cx - rx*k, cy + ry, cx - rx, cy + ry*k, cx - rx, cy}},
			{Op: 'C', Pts: []float64{cx - rx, cy - ry*k, cx - rx*k, cy - ry, cx, cy - ry}},
			{Op: 'C', Pts: []float64{cx + rx*k, cy - ry, cx + rx, cy - ry*k, cx + rx, cy}},
			{Op: 'Z'},
		}
	case "line":
		return []images.PathSeg{
			{Op: 'M', Pts: []float64{sr.attrLen(n, st, "x1", W), sr.attrLen(n, st, "y1", H)}},
			{Op: 'L', Pts: []float64{sr.attrLen(n, st, "x2", W), sr.attrLen(n, st, "y2", H)}},
		}
	case "polyline", "polygon":
		pts := images.ParseNumbers(images.Attr(n, "points"))
		if len(pts) < 4 {
			return nil
		}
		segs := []images.PathSeg{{Op: 'M', Pts: pts[:2]}}
		for i := 2; i+1 < len(pts); i += 2 {
			segs = append(segs, images.PathSeg{Op: 'L', Pts: pts[i : i+2]})
		}
		if tag == "polygon" {
			segs = append(segs, images.PathSeg{Op: 'Z'})
		}
		return segs
	}
	return nil
}

func addPath(c *pdf.Content, segs []images.PathSeg) {
	for _, s := range segs {
		switch s.Op {
		case 'M':
			c.MoveTo(s.Pts[0], s.Pts[1])
		case 'L':
			c.LineTo(s.Pts[0], s.Pts[1])
		case 'C':
			c.CurveTo(s.Pts[0], s.Pts[1], s.Pts[2], s.Pts[3], s.Pts[4], s.Pts[5])
		case 'Z':
			c.ClosePath()
		}
	}
}

func pathBBox(segs []images.PathSeg) [4]float64 {
	bb := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, s := range segs {
		for i := 0; i+1 < len(s.Pts); i += 2 {
			bb[0] = math.Min(bb[0], s.Pts[i])
			bb[1] = math.Min(bb[1], s.Pts[i+1])
			bb[2] = math.Max(bb[2], s.Pts[i])
			bb[3] = math.Max(bb[3], s.Pts[i+1])
		}
	}
	if math.IsInf(bb[0], 1) {
		return [4]float64{}
	}
	return bb
}

func (sr *svgRenderer) paintPath(segs []images.PathSeg, st svgStyle, fillable bool) {
	if len(segs) == 0 || st["visibility"] == "hidden" {
		return
	}
	c := sr.cv.c
	fill := st["fill"]
	evenOdd := st["fill-rule"] == "evenodd"
	if fill != "none" && fillable {
		if p := sr.ref(fill); p != nil && strings.ToLower(p.Tag) == "pattern" {
			sr.paintPattern(p, segs, st, false)
		} else if strings.HasPrefix(fill, "url(") {
			sr.paintGradient(fill, segs, st, evenOdd, st.num("fill-opacity", 1))
		} else if col, ok := sr.color(st, fill); ok {
			col.A *= st.num("fill-opacity", 1)
			c.Save()
			sr.cv.setFill(col)
			addPath(c, segs)
			if evenOdd {
				c.FillEvenOdd()
			} else {
				c.Fill()
			}
			c.Restore()
		}
	}
	stroke := st["stroke"]
	if stroke != "" && stroke != "none" {
		if sr.strokeWidth(st) <= 0 {
			return
		}
		if p := sr.ref(stroke); p != nil && strings.ToLower(p.Tag) == "pattern" {
			sr.paintPattern(p, segs, st, true)
			return
		}
		col, ok := sr.color(st, stroke)
		if strings.HasPrefix(stroke, "url(") {
			// Gradient strokes are approximated by their first stop.
			col, ok = sr.gradientFirstColor(stroke, st)
		}
		if !ok {
			return
		}
		col.A *= st.num("stroke-opacity", 1)
		c.Save()
		sr.cv.setStroke(col)
		sr.setStrokeParams(st)
		addPath(c, segs)
		c.Stroke()
		c.Restore()
	}
}

// strokeWidth returns the stroke width of a style.
func (sr *svgRenderer) strokeWidth(st svgStyle) float64 {
	if v, ok := st["stroke-width"]; ok {
		return sr.length(st, v, math.Hypot(sr.vw, sr.vh)/math.Sqrt2)
	}
	return 1
}

// setStrokeParams sets the line width, caps, joins and dashes of a style.
func (sr *svgRenderer) setStrokeParams(st svgStyle) {
	c := sr.cv.c
	{
		c.SetLineWidth(sr.strokeWidth(st))
		switch st["stroke-linecap"] {
		case "round":
			c.Op("1 J")
		case "square":
			c.Op("2 J")
		}
		switch st["stroke-linejoin"] {
		case "round":
			c.Op("1 j")
		case "bevel":
			c.Op("2 j")
		}
		if ml, ok := st["stroke-miterlimit"]; ok {
			if v, err := strconv.ParseFloat(ml, 64); err == nil && v >= 1 {
				c.Op(pdf.FormatNumber(v) + " M")
			}
		}
		if da := st["stroke-dasharray"]; da != "" && da != "none" {
			var dashes []float64
			for _, p := range strings.FieldsFunc(da, func(r rune) bool { return r == ',' || r == ' ' }) {
				dashes = append(dashes, sr.length(st, p, sr.vw))
			}
			if len(dashes)%2 == 1 {
				dashes = append(dashes, dashes...)
			}
			sum := 0.0
			for _, d := range dashes {
				sum += d
			}
			if sum > 0 {
				c.SetDash(dashes, st.num("stroke-dashoffset", 0))
			}
		}
	}
}

func (sr *svgRenderer) ref(v string) *html.Node {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "url(")
	v = strings.TrimSuffix(v, ")")
	v = strings.Trim(v, "\"' ")
	if i := strings.IndexByte(v, '#'); i >= 0 {
		v = v[i+1:]
	}
	return sr.svg.IDs[v]
}

type gradStop struct {
	off   float64
	color css.Color
}

func (sr *svgRenderer) gradientStops(g *html.Node, depth int) []gradStop {
	var stops []gradStop
	for c := g.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || strings.ToLower(c.Tag) != "stop" {
			continue
		}
		st := sr.style(c, svgStyle{})
		off := 0.0
		if o := images.Attr(c, "offset"); o != "" {
			if strings.HasSuffix(o, "%") {
				v, _ := strconv.ParseFloat(strings.TrimSuffix(o, "%"), 64)
				off = v / 100
			} else {
				off, _ = strconv.ParseFloat(o, 64)
			}
		}
		col, ok := sr.color(st, st["stop-color"])
		if _, has := st["stop-color"]; !has {
			col, ok = css.Color{A: 1}, true
		}
		if !ok {
			col = css.Color{}
		}
		col.A *= st.num("stop-opacity", 1)
		off = math.Max(0, math.Min(1, off))
		if len(stops) > 0 && off < stops[len(stops)-1].off {
			off = stops[len(stops)-1].off
		}
		stops = append(stops, gradStop{off, col})
	}
	if len(stops) == 0 && depth < 5 {
		if href := images.Attr(g, "href"); href != "" {
			if ref := sr.ref(href); ref != nil {
				return sr.gradientStops(ref, depth+1)
			}
		}
		if href := images.Attr(g, "xlink:href"); href != "" {
			if ref := sr.ref(href); ref != nil {
				return sr.gradientStops(ref, depth+1)
			}
		}
	}
	return stops
}

func (sr *svgRenderer) gradientFirstColor(v string, st svgStyle) (css.Color, bool) {
	g := sr.ref(v)
	if g == nil {
		return css.Color{}, false
	}
	stops := sr.gradientStops(g, 0)
	if len(stops) == 0 {
		return css.Color{}, false
	}
	return stops[0].color, true
}

func (sr *svgRenderer) gradAttr(g *html.Node, name string) string {
	for i := 0; i < 5 && g != nil; i++ {
		if v := images.Attr(g, name); v != "" {
			return v
		}
		href := images.Attr(g, "href")
		if href == "" {
			href = images.Attr(g, "xlink:href")
		}
		if href == "" {
			break
		}
		g = sr.ref(href)
	}
	return ""
}

func (sr *svgRenderer) paintGradient(v string, segs []images.PathSeg, st svgStyle, evenOdd bool, opacity float64) {
	g := sr.ref(v)
	if g == nil {
		// Fallback color after the URL.
		if i := strings.IndexByte(v, ')'); i >= 0 {
			if col, ok := sr.color(st, v[i+1:]); ok {
				sr.cv.c.Save()
				sr.cv.setFill(col)
				addPath(sr.cv.c, segs)
				sr.cv.c.Fill()
				sr.cv.c.Restore()
			}
		}
		return
	}
	stops := sr.gradientStops(g, 0)
	if len(stops) == 0 {
		return
	}
	c := sr.cv.c
	c.Save()
	defer c.Restore()
	addPath(c, segs)
	if evenOdd {
		c.ClipEvenOdd()
	} else {
		c.Clip()
	}
	if len(stops) == 1 {
		col := stops[0].color
		col.A *= opacity
		sr.cv.setFill(col)
		bb := pathBBox(segs)
		c.Rect(bb[0], bb[1], bb[2]-bb[0], bb[3]-bb[1])
		c.Fill()
		return
	}
	userSpace := sr.gradAttr(g, "gradientUnits") == "userSpaceOnUse"
	bb := pathBBox(segs)
	// m maps gradient coordinates to user space.
	m := [6]float64{1, 0, 0, 1, 0, 0}
	if !userSpace {
		w, h := bb[2]-bb[0], bb[3]-bb[1]
		if w <= 0 || h <= 0 {
			return
		}
		c.Transform(w, 0, 0, h, bb[0], bb[1])
		m = [6]float64{w, 0, 0, h, bb[0], bb[1]}
	}
	if t := sr.gradAttr(g, "gradientTransform"); t != "" {
		gt := parseTransform(t)
		c.Transform(gt[0], gt[1], gt[2], gt[3], gt[4], gt[5])
		m = mulMatrix([6]float64{gt[0], gt[1], gt[2], gt[3], gt[4], gt[5]}, m)
	}
	// The corners of the painted area, in gradient coordinates.
	var corners [][2]float64
	if inv, ok := invertMatrix(m); ok {
		for _, p := range [][2]float64{{bb[0], bb[1]}, {bb[2], bb[1]}, {bb[0], bb[3]}, {bb[2], bb[3]}} {
			corners = append(corners, [2]float64{inv[0]*p[0] + inv[2]*p[1] + inv[4], inv[1]*p[0] + inv[3]*p[1] + inv[5]})
		}
	}
	val := func(name string, def string, ref float64) float64 {
		s := sr.gradAttr(g, name)
		if s == "" {
			s = def
		}
		if !userSpace {
			if strings.HasSuffix(s, "%") {
				f, _ := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
				return f / 100
			}
			f, _ := strconv.ParseFloat(s, 64)
			return f
		}
		return sr.length(st, s, ref)
	}
	spread := sr.gradAttr(g, "spreadMethod")
	var coords []float64
	shType := 2
	tMin, tMax := 0.0, 1.0
	if strings.ToLower(g.Tag) == "radialgradient" {
		shType = 3
		diag := math.Hypot(sr.vw, sr.vh) / math.Sqrt2
		cx, cy := val("cx", "50%", sr.vw), val("cy", "50%", sr.vh)
		r := val("r", "50%", diag)
		fx, fy := cx, cy
		if sr.gradAttr(g, "fx") != "" {
			fx = val("fx", "50%", sr.vw)
		}
		if sr.gradAttr(g, "fy") != "" {
			fy = val("fy", "50%", sr.vh)
		}
		fr := val("fr", "0%", diag)
		if r <= 0 {
			// A zero radius paints the last stop color.
			col := stops[len(stops)-1].color
			col.A *= opacity
			sr.cv.setFill(col)
			c.Rect(bb[0], bb[1], bb[2]-bb[0], bb[3]-bb[1])
			c.Fill()
			return
		}
		if spread == "repeat" || spread == "reflect" {
			// Extend the circles until they cover the painted area.
			covers := func(t float64) bool {
				x, y, rad := fx+t*(cx-fx), fy+t*(cy-fy), fr+t*(r-fr)
				for _, p := range corners {
					if math.Hypot(p[0]-x, p[1]-y) > rad {
						return false
					}
				}
				return true
			}
			if r > fr {
				for tMax < 1000 && !covers(tMax) {
					tMax++
				}
				// The colors repeat inside the focal circle too.
				tMin = -fr / (r - fr)
			}
		}
		coords = []float64{fx + tMin*(cx-fx), fy + tMin*(cy-fy), math.Max(0, fr+tMin*(r-fr)), fx + tMax*(cx-fx), fy + tMax*(cy-fy), fr + tMax*(r-fr)}
	} else {
		x1, y1 := val("x1", "0%", sr.vw), val("y1", "0%", sr.vh)
		x2, y2 := val("x2", "100%", sr.vw), val("y2", "0%", sr.vh)
		dx, dy := x2-x1, y2-y1
		if d := dx*dx + dy*dy; d > 0 && (spread == "repeat" || spread == "reflect") && len(corners) > 0 {
			tMin, tMax = math.Inf(1), math.Inf(-1)
			for _, p := range corners {
				t := ((p[0]-x1)*dx + (p[1]-y1)*dy) / d
				tMin, tMax = math.Min(tMin, t), math.Max(tMax, t)
			}
			tMin, tMax = math.Floor(tMin), math.Ceil(tMax)
			if tMax-tMin > 1000 {
				tMax = tMin + 1000
			}
			if tMax <= tMin {
				tMax = tMin + 1
			}
		}
		coords = []float64{x1 + tMin*dx, y1 + tMin*dy, x1 + tMax*dx, y1 + tMax*dy}
	}
	// The colors are padded to the [0, 1] domain, segments between stops
	// at the same offset are hard color changes.
	if stops[0].off > 0 {
		stops = append([]gradStop{{0, stops[0].color}}, stops...)
	}
	if last := stops[len(stops)-1]; last.off < 1 {
		stops = append(stops, gradStop{1, last.color})
	}
	stops = append([]gradStop{}, stops...)
	for i := range stops {
		stops[i].color = sr.cv.filterColor(stops[i].color)
	}
	// function returns the stitching function of the stops, with the
	// colors given by col.
	function := func(col func(css.Color) []float64) any {
		var fns pdf.Array
		var bounds, encode []float64
		for k := math.Floor(tMin); k < tMax; k++ {
			period := stops
			if spread == "reflect" && int(math.Abs(k))%2 == 1 {
				period = make([]gradStop, len(stops))
				for i, st := range stops {
					period[len(stops)-1-i] = gradStop{1 - st.off, st.color}
				}
			}
			for i := 0; i+1 < len(period); i++ {
				a0, b0 := k+period[i].off, k+period[i+1].off
				a, b := math.Max(a0, tMin), math.Min(b0, tMax)
				if b-a < 1e-9 {
					continue
				}
				if len(fns) > 0 {
					bounds = append(bounds, a)
				}
				fns = append(fns, pdf.Dict{"FunctionType": 2, "Domain": []float64{0, 1}, "C0": col(period[i].color), "C1": col(period[i+1].color), "N": 1})
				encode = append(encode, (a-a0)/(b0-a0), (b-a0)/(b0-a0))
			}
		}
		if len(fns) == 1 {
			f := fns[0].(pdf.Dict)
			f["Domain"] = []float64{tMin, tMax}
			// (A single partial segment keeps its encoding.)
			e0, e1 := encode[0], encode[1]
			f["C0"], f["C1"] = mix(f["C0"].([]float64), f["C1"].([]float64), e0), mix(f["C0"].([]float64), f["C1"].([]float64), e1)
			return f
		}
		return pdf.Dict{"FunctionType": 3, "Domain": []float64{tMin, tMax}, "Functions": fns, "Bounds": bounds, "Encode": encode}
	}
	domain := []float64{tMin, tMax}
	sr.cv.r.rgbColors = true
	sh := pdf.Dict{"ShadingType": shType, "ColorSpace": pdf.Name("DeviceRGB"), "Coords": coords,
		"Function": function(func(c css.Color) []float64 { return []float64{c.R, c.G, c.B} }), "Extend": pdf.Array{true, true}, "Domain": domain}
	sameAlpha := true
	for _, s := range stops {
		if s.color.A != stops[0].color.A {
			sameAlpha = false
		}
	}
	if sameAlpha {
		if a := stops[0].color.A * opacity; a < 1 {
			c.SetState(sr.cv.alphaState(a, 1))
		}
	} else {
		// Stop opacities vary: a soft mask with the same geometry.
		mask := pdf.Dict{"ShadingType": shType, "ColorSpace": pdf.Name("DeviceGray"), "Coords": coords,
			"Function": function(func(c css.Color) []float64 { return []float64{c.A} }), "Extend": pdf.Array{true, true}, "Domain": domain}
		c.SetState(sr.cv.softMask(mask))
		if opacity < 1 {
			c.SetState(sr.cv.alphaState(opacity, 1))
		}
	}
	name := fmt.Sprintf("Sh%d", sr.cv.r.nextID())
	sr.cv.shadings[name] = sr.cv.r.doc.Add(sh)
	c.ShFill(name)
}

func (sr *svgRenderer) applyClip(v string, n *html.Node, st svgStyle) {
	cp := sr.ref(v)
	if cp == nil {
		return
	}
	c := sr.cv.c
	any := false
	var bb [4]float64
	for ch := cp.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != html.ElementNode {
			continue
		}
		cst := sr.style(ch, st)
		segs := sr.shape(ch, cst)
		if segs == nil {
			continue
		}
		if t := images.Attr(ch, "transform"); t != "" {
			segs = transformSegs(segs, parseTransform(t))
		}
		addPath(c, segs)
		b := pathBBox(segs)
		if !any {
			bb = b
		}
		any = true
	}
	_ = bb
	if any {
		c.Clip()
	}
}

func transformSegs(segs []images.PathSeg, m []float64) []images.PathSeg {
	out := make([]images.PathSeg, len(segs))
	for i, s := range segs {
		pts := make([]float64, len(s.Pts))
		for j := 0; j+1 < len(s.Pts); j += 2 {
			x, y := s.Pts[j], s.Pts[j+1]
			pts[j] = m[0]*x + m[2]*y + m[4]
			pts[j+1] = m[1]*x + m[3]*y + m[5]
		}
		out[i] = images.PathSeg{Op: s.Op, Pts: pts}
	}
	return out
}

func (sr *svgRenderer) nestedSVG(n *html.Node, st svgStyle) {
	x, y := sr.attrLen(n, st, "x", sr.vw), sr.attrLen(n, st, "y", sr.vh)
	w, h := sr.vw, sr.vh
	if v := images.Attr(n, "width"); v != "" {
		w = sr.length(st, v, sr.vw)
	}
	if v := images.Attr(n, "height"); v != "" {
		h = sr.length(st, v, sr.vh)
	}
	c := sr.cv.c
	c.Transform(1, 0, 0, 1, x, y)
	c.Rect(0, 0, w, h)
	c.Clip()
	saved := [2]float64{sr.vw, sr.vh}
	sr.vw, sr.vh = w, h
	if vb := images.ParseNumbers(images.Attr(n, "viewBox")); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
		sr.viewBoxTransform([4]float64{vb[0], vb[1], vb[2], vb[3]}, w, h, images.Attr(n, "preserveAspectRatio"))
		sr.vw, sr.vh = vb[2], vb[3]
	}
	sr.children(n, st)
	sr.vw, sr.vh = saved[0], saved[1]
}

func (sr *svgRenderer) use(n *html.Node, st svgStyle) {
	href := images.Attr(n, "href")
	if href == "" {
		href = images.Attr(n, "xlink:href")
	}
	target := sr.ref(href)
	if target == nil {
		return
	}
	x, y := sr.attrLen(n, st, "x", sr.vw), sr.attrLen(n, st, "y", sr.vh)
	sr.cv.c.Transform(1, 0, 0, 1, x, y)
	if strings.ToLower(target.Tag) == "symbol" {
		w, h := sr.vw, sr.vh
		if v := images.Attr(n, "width"); v != "" {
			w = sr.length(st, v, sr.vw)
		}
		if v := images.Attr(n, "height"); v != "" {
			h = sr.length(st, v, sr.vh)
		}
		tst := sr.style(target, st)
		saved := [2]float64{sr.vw, sr.vh}
		if vb := images.ParseNumbers(images.Attr(target, "viewBox")); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
			sr.viewBoxTransform([4]float64{vb[0], vb[1], vb[2], vb[3]}, w, h, images.Attr(target, "preserveAspectRatio"))
			sr.vw, sr.vh = vb[2], vb[3]
		}
		sr.children(target, tst)
		sr.vw, sr.vh = saved[0], saved[1]
		return
	}
	sr.node(target, st)
}

func (sr *svgRenderer) image(n *html.Node, st svgStyle) {
	href := images.Attr(n, "href")
	if href == "" {
		href = images.Attr(n, "xlink:href")
	}
	if href == "" {
		return
	}
	url := fetch.Resolve(sr.svg.URL, href)
	im := sr.svg.Fetch(url)
	if im == nil {
		return
	}
	x, y := sr.attrLen(n, st, "x", sr.vw), sr.attrLen(n, st, "y", sr.vh)
	iw, ih, _ := im.IntrinsicSize()
	w, h := iw, ih
	if v := images.Attr(n, "width"); v != "" {
		w = sr.length(st, v, sr.vw)
	}
	if v := images.Attr(n, "height"); v != "" {
		h = sr.length(st, v, sr.vh)
	}
	if w <= 0 || h <= 0 {
		return
	}
	// preserveAspectRatio (xMidYMid meet by default).
	dw, dh := w, h
	if iw > 0 && ih > 0 && !strings.HasPrefix(strings.ToLower(images.Attr(n, "preserveAspectRatio")), "none") {
		s := math.Min(w/iw, h/ih)
		dw, dh = iw*s, ih*s
	}
	sr.cv.paintImage(im, x+(w-dw)/2, y+(h-dh)/2, dw, dh)
}

func (sr *svgRenderer) text(n *html.Node, st svgStyle) {
	x, y := 0.0, 0.0
	var runs []run
	var collect func(m *html.Node, ms svgStyle)
	collect = func(m *html.Node, ms svgStyle) {
		start := len(runs)
		for c := m.FirstChild; c != nil; c = c.NextSibling {
			switch c.Type {
			case html.TextNode:
				// (xml:space="default": newlines are removed, tabs become
				// spaces and spaces collapse.)
				d := strings.ReplaceAll(strings.ReplaceAll(c.Data, "\n", ""), "\t", " ")
				t := strings.Join(strings.Fields(d), " ")
				if strings.HasPrefix(d, " ") && len(runs) > 0 && t != "" && !strings.HasSuffix(runs[len(runs)-1].text, " ") {
					t = " " + t
				}
				if strings.HasSuffix(d, " ") && t != "" {
					t += " "
				}
				if t != "" {
					runs = append(runs, run{text: t, st: ms})
				}
			case html.ElementNode:
				if strings.ToLower(c.Tag) == "tspan" {
					cs := sr.style(c, ms)
					if cs["display"] == "none" {
						continue
					}
					collect(c, cs)
				}
			}
		}
		runs = sr.positionRuns(m, ms, runs, start)
	}
	collect(n, st)
	// The text has no leading and trailing spaces.
	for len(runs) > 0 {
		last := &runs[len(runs)-1]
		last.text = strings.TrimRight(last.text, " ")
		if last.text != "" {
			break
		}
		runs = runs[:len(runs)-1]
	}
	if len(runs) == 0 || st["visibility"] == "hidden" {
		return
	}
	type shapedRun struct {
		sh  *text.Shaped
		col css.Color
		ok  bool
		r   run
	}
	var shaped []shapedRun
	for _, r := range runs {
		spec := text.Spec{Families: splitFamilies(r.st["font-family"]), Weight: 400, Size: sr.fontSize(r.st), Stretch: 5}
		if fw := r.st["font-weight"]; fw == "bold" || fw == "bolder" {
			spec.Weight = 700
		} else if v, err := strconv.Atoi(fw); err == nil {
			spec.Weight = v
		}
		if fs := r.st["font-style"]; fs == "italic" || fs == "oblique" {
			spec.Italic = true
		}
		sh := sr.cv.r.shaper.Shape(r.text, spec)
		col, ok := sr.color(r.st, r.st["fill"])
		col.A *= r.st.num("fill-opacity", 1)
		shaped = append(shaped, shapedRun{sh, col, ok, r})
	}
	// Place the runs, then shift the text chunks (started by elements
	// with x or y) for text-anchor like WeasyPrint: the first chunk by
	// the width of the whole text, the others by their own width.
	type placed struct{ x, y, w float64 }
	pos := make([]placed, len(shaped))
	for i, s := range shaped {
		if s.r.x != nil {
			x = *s.r.x
		}
		if s.r.y != nil {
			y = *s.r.y
		}
		x += s.r.dx
		y += s.r.dy
		w := s.sh.Pos[len(s.sh.Runes)]
		pos[i] = placed{x, y, w}
		x += w
	}
	extent := func(from, to int) float64 {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, p := range pos[from:to] {
			lo, hi = math.Min(lo, p.x), math.Max(hi, p.x+p.w)
		}
		if lo > hi {
			return 0
		}
		return hi - lo
	}
	// (Each chunk is anchored with the text-anchor of the element
	// starting it; in right-to-left text, the start is on the right.)
	for i := 0; i < len(shaped); {
		j := i + 1
		for j < len(shaped) && !shaped[j].r.chunk {
			j++
		}
		cst := shaped[i].r.st
		if i == 0 && !shaped[0].r.chunk {
			cst = st
		}
		anchor := cst["text-anchor"]
		if cst["direction"] == "rtl" {
			switch anchor {
			case "end":
				anchor = "start"
			case "middle":
			default:
				anchor = "end"
			}
		}
		if anchor == "middle" || anchor == "end" {
			w := extent(i, j)
			if i == 0 && !shaped[0].r.chunk {
				// Text of the <text> element itself.
				w = extent(0, len(shaped))
			}
			shift := w
			if anchor == "middle" {
				shift = w / 2
			}
			for k := i; k < j; k++ {
				pos[k].x -= shift
			}
		}
		i = j
	}
	for i, s := range shaped {
		if s.ok {
			sr.cv.drawGlyphs(s.sh.Runes, s.sh.Glyphs, nil, pos[i].x, pos[i].y, s.col)
		}
	}
}

func splitFamilies(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		f = strings.Trim(strings.TrimSpace(f), "\"'")
		if f != "" {
			out = append(out, f)
		}
	}
	if len(out) == 0 {
		out = []string{"sans-serif"}
	}
	return out
}

// run is a piece of SVG text with the same style. x and y are absolute
// positions, dx and dy shifts applied before it.
type run struct {
	text   string
	st     svgStyle
	x, y   *float64
	dx, dy float64
	// dxSet and dySet are set when a descendant gave the shifts, which
	// then win over the ancestors' ones.
	dxSet, dySet bool
	// chunk is set on the first run of a tspan with x or y.
	chunk bool
}

// positionRuns applies the x, y, dx and dy attributes of m to the
// characters of runs[start:], one value per character, splitting runs
// when lists give several values.
func (sr *svgRenderer) positionRuns(m *html.Node, ms svgStyle, runs []run, start int) []run {
	list := func(name string, ref float64) []float64 {
		v := images.Attr(m, name)
		if v == "" {
			return nil
		}
		var out []float64
		for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
			out = append(out, sr.length(ms, f, ref))
		}
		return out
	}
	xs, ys := list("x", sr.vw), list("y", sr.vh)
	dxs, dys := list("dx", sr.vw), list("dy", sr.vh)
	nChars := max(len(xs), len(ys), len(dxs), len(dys))
	if nChars == 0 || start >= len(runs) {
		return runs
	}
	if (len(xs) > 0 || len(ys) > 0) && strings.EqualFold(m.Tag, "tspan") {
		runs[start].chunk = true
	}
	// Split the first nChars characters into runs of their own when
	// several values are given.
	var out []run
	out = append(out, runs[:start]...)
	k := 0
	for _, r := range runs[start:] {
		if k >= nChars || nChars == 1 {
			if k == 0 {
				r = setPos(r, 0, xs, ys, dxs, dys)
			}
			k += len([]rune(r.text))
			out = append(out, r)
			continue
		}
		rs := []rune(r.text)
		for i := 0; i < len(rs); i++ {
			if k >= nChars {
				rest := r
				rest.text = string(rs[i:])
				rest.x, rest.y, rest.dx, rest.dy, rest.dxSet, rest.dySet, rest.chunk = nil, nil, 0, 0, false, false, false
				out = append(out, rest)
				k += len(rs) - i
				break
			}
			one := r
			one.text = string(rs[i])
			if i > 0 {
				one.x, one.y, one.dx, one.dy, one.dxSet, one.dySet, one.chunk = nil, nil, 0, 0, false, false, false
			}
			out = append(out, setPos(one, k, xs, ys, dxs, dys))
			k++
		}
	}
	return out
}

func setPos(r run, k int, xs, ys, dxs, dys []float64) run {
	if k < len(xs) && r.x == nil {
		v := xs[k]
		r.x = &v
	}
	if k < len(ys) && r.y == nil {
		v := ys[k]
		r.y = &v
	}
	if k < len(dxs) && !r.dxSet {
		r.dx, r.dxSet = dxs[k], true
	}
	if k < len(dys) && !r.dySet {
		r.dy, r.dySet = dys[k], true
	}
	return r
}

// mulMatrix returns the matrix applying a then b.
func mulMatrix(a, b [6]float64) [6]float64 {
	return [6]float64{
		a[0]*b[0] + a[1]*b[2], a[0]*b[1] + a[1]*b[3],
		a[2]*b[0] + a[3]*b[2], a[2]*b[1] + a[3]*b[3],
		a[4]*b[0] + a[5]*b[2] + b[4], a[4]*b[1] + a[5]*b[3] + b[5],
	}
}

// invertMatrix returns the inverse of an affine matrix.
func invertMatrix(m [6]float64) ([6]float64, bool) {
	det := m[0]*m[3] - m[1]*m[2]
	if math.Abs(det) < 1e-12 {
		return m, false
	}
	return [6]float64{
		m[3] / det, -m[1] / det, -m[2] / det, m[0] / det,
		(m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det,
	}, true
}

// mix interpolates two colors.
func mix(a, b []float64, t float64) []float64 {
	out := make([]float64, len(a))
	for i := range a {
		out[i] = a[i] + (b[i]-a[i])*t
	}
	return out
}
