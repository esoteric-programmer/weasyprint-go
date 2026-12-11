package layout

import (
	"math"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
)

func clearMatches(clear, float string) bool {
	return clear == float || clear == "both"
}

// getClearance returns the clearance of a box, if any.
func (c *Context) getClearance(box *Box, collapsedMargin float64) (float64, bool) {
	if box.Style == nil || box.Kind == KLine || box.Kind == KText {
		return 0, false
	}
	clear := box.Style.Kw(css.PClear)
	if clear == "none" || clear == "" {
		return 0, false
	}
	found := false
	clearance := 0.0
	hyp := box.Y + collapsedMargin
	// Boxes clearing a float broken on this page go after its end, on a
	// next page.
	for _, bf := range c.brokenFloats {
		if clearMatches(clear, bf.frag.Style.Kw(css.PFloat)) && containsBox(c.excluded, bf.frag) && !math.IsInf(c.PageBottom, 1) {
			clearance = math.Max(clearance, c.PageBottom+1-hyp)
			found = true
		}
	}
	for _, s := range c.excluded {
		if clearMatches(clear, s.Style.Kw(css.PFloat)) {
			y, h := s.Y, s.MarginHeight()
			if hyp < y+h {
				clearance = math.Max(clearance, y+h-hyp)
				found = true
			}
		}
	}
	return clearance, found
}

func containsBox(boxes []*Box, b *Box) bool {
	for _, x := range boxes {
		if x == b {
			return true
		}
	}
	return false
}

// avoidCollisions finds a position for box avoiding floats.
func (c *Context) avoidCollisions(box *Box, cbi cbInfo, cb *Box, outer bool) (float64, float64, float64) {
	posY := box.Y
	if !outer {
		posY = box.BorderBoxY()
	}
	boxW, boxH := box.BorderWidth(), box.BorderHeight()
	if outer {
		boxW, boxH = box.MarginWidth(), box.MarginHeight()
	}
	cbX := 0.0
	if cb != nil {
		cbX = cb.ContentX()
	}
	if box.BorderHeight() == 0 && box.IsFloated() {
		return 0, posY, cbi.W
	}
	var maxLeft, maxRight float64
	for {
		var colliding []*Box
		for _, s := range c.excluded {
			sy, sh := s.Y, s.MarginHeight()
			if (sy < posY && posY < sy+sh) || (sy < posY+boxH && posY+boxH < sy+sh) || (sy >= posY && sy+sh <= posY+boxH) {
				colliding = append(colliding, s)
			}
		}
		maxLeft = cbX
		maxRight = cbX + cbi.W
		if !outer {
			// The specified margins: used ones may fill the line.
			maxLeft += specifiedMargin(box, css.PMarginLeft, cbi.W)
			maxRight -= specifiedMargin(box, css.PMarginRight, cbi.W)
		}
		hasBounds := false
		for _, s := range colliding {
			switch s.Style.Kw(css.PFloat) {
			case "left":
				maxLeft = math.Max(maxLeft, s.X+s.MarginWidth())
				hasBounds = true
			case "right":
				maxRight = math.Min(maxRight, s.X)
				hasBounds = true
			}
		}
		if hasBounds && boxW > maxRight-maxLeft+1e-9 {
			newY := math.Inf(1)
			for _, s := range colliding {
				newY = math.Min(newY, s.Y+s.MarginHeight())
			}
			if newY > posY {
				posY = newY
				continue
			}
		}
		break
	}
	posX := maxLeft
	rtl := box.Style != nil && box.Kind != KLine && !box.IsFloated() && cbi.Style != nil && cbi.Style.Kw(css.PDirection) == "rtl"
	if rtl {
		posX = maxRight - boxW
	}
	avail := maxRight - maxLeft
	if !outer {
		// (The bounds include the specified margins: the used ones, like
		// auto margins centering a table, are kept from the box.)
		if rtl {
			posX -= nanTo0(box.ML) + nanTo0(box.MR) - specifiedMargin(box, css.PMarginRight, cbi.W)
		} else {
			posX -= specifiedMargin(box, css.PMarginLeft, cbi.W)
		}
		posY -= nanTo0(box.MT)
	}
	return posX, posY, avail
}

// specifiedMargin returns a horizontal margin of box as specified (0 for
// auto).
func specifiedMargin(box *Box, id css.PropID, cbW float64) float64 {
	if box.Style == nil || box.Kind == KLine {
		return 0
	}
	if v, ok := lengthOrAuto(box.Style, id, cbW); ok {
		return v
	}
	return 0
}

// floatLayout lays out a floating box and adds it to the exclusions.
// brokenFloat is a float broken at the end of a page: frag is its laid out
// part, box the float to continue at resume on the next page.
type brokenFloat struct {
	frag, box *Box
	cb        *Box
	ctx       *Box // original box establishing its formatting context (nil: page root)
	abs       bool // an absolutely positioned box, not a float
	cbi       cbInfo
	resume    Skip
}

// forgetBrokenFloats drops the broken floats in boxes (when their layout
// is undone).
func (c *Context) forgetBrokenFloats(boxes []*Box) {
	if len(c.brokenFloats) == 0 {
		return
	}
	rm := map[*Box]bool{}
	for _, b := range boxes {
		rm[b] = true
		b.Descendants(func(d *Box) { rm[d] = true })
	}
	kept := c.brokenFloats[:0]
	for _, bf := range c.brokenFloats {
		if !rm[bf.frag] {
			kept = append(kept, bf)
		}
	}
	c.brokenFloats = kept
}

func (c *Context) floatLayout(box *Box, cb *Box, cbi cbInfo, abs, fixed *absList, bottomSpace float64) *Box {
	return c.floatLayoutSkip(box, cb, cbi, abs, fixed, bottomSpace, nil)
}

// floatLayoutSkip lays out a float from skip (its part continued on a new
// page). Floats of the root formatting context that do not fit on their
// page are broken and continued on the next page (like WeasyPrint).
func (c *Context) floatLayoutSkip(box *Box, cb *Box, cbi cbInfo, abs, fixed *absList, bottomSpace float64, skip Skip) *Box {
	defer c.lineBarrier()()
	resolvePercentages(box, cbi.W)
	box.ML, box.MR, box.MT, box.MB = nanTo0(box.ML), nanTo0(box.MR), nanTo0(box.MT), nanTo0(box.MB)
	if clr, ok := c.getClearance(box, 0); ok {
		box.Y += clr
	}
	box.W = specifiedWidth(box, cbi.W)
	box.H = specifiedHeight(box, cbi)
	var nb *Box
	switch box.Kind {
	case KReplaced:
		c.replacedWidthHeight(box, cbi)
		nb = box
	default:
		if math.IsNaN(box.W) && box.Kind != KTableWrapper {
			box.W = c.shrinkToFit(box, cbi.W-box.ML-box.MR-box.PL-box.PR-box.BL-box.BR)
		}
		if box.Kind != KTableWrapper {
			mn, mx := minMaxWidth(box, cbi.W)
			box.W = math.Max(mn, math.Min(mx, box.W))
		}
		if box.Kind == KTableWrapper {
			c.tableWrapperWidth(box, cbi)
		}
		var res blockResult
		switch box.Kind {
		case KFlex:
			res = c.flexLayout(box, bottomSpace, skip, cb, cbi, true, abs, fixed)
		case KGrid:
			res = c.gridLayout(box, bottomSpace, skip, cb, cbi, true, abs, fixed)
		default:
			res = c.blockContainerLayout(box, bottomSpace, skip, true, abs, fixed, nil, false, cbi)
		}
		nb = res.box
		if nb == nil {
			nb = box
		} else if res.resume != nil && c.opaqueBFC == 0 && c.fn.inColumn == 0 && !math.IsInf(c.PageBottom, 1) {
			nb.NoEndDecor = true
			var ctx *Box
			if c.curBFC != nil {
				ctx = c.curBFC.Original()
			}
			c.brokenFloats = append(c.brokenFloats, &brokenFloat{frag: nb, box: box, cb: cb, cbi: cbi, ctx: ctx, resume: res.resume})
		}
	}
	nb = c.findFloatPosition(nb, cbi, cb)
	c.excluded = append(c.excluded, nb)
	return nb
}

func (c *Context) findFloatPosition(box *Box, cbi cbInfo, cb *Box) *Box {
	if n := len(c.excluded); n > 0 {
		highest := c.excluded[n-1].Y
		if box.Y < highest {
			box.Translate(0, highest-box.Y)
		}
	}
	x, y, avail := c.avoidCollisions(box, cbi, cb, true)
	if box.Style.Kw(css.PFloat) == "right" {
		x += avail - box.MarginWidth()
	}
	box.Translate(x-box.X, y-box.Y)
	return box
}

// unexclude removes a placed float from the exclusions.
func (c *Context) unexclude(f *Box) {
	for i, e := range c.excluded {
		if e == f {
			c.excluded = append(c.excluded[:i:i], c.excluded[i+1:]...)
			return
		}
	}
}
