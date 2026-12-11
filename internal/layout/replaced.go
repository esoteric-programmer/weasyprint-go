package layout

import (
	"math"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
)

// replacedWidthHeight sets the used width and height of a replaced box.
// box.W / box.H hold the specified values (NaN for auto).
func (c *Context) replacedWidthHeight(box *Box, cbi cbInfo) {
	c.replacedWidthHeightIn(box, cbi, cbi.W)
}

// replacedWidthHeightIn is replacedWidthHeight where an image with an
// intrinsic ratio but no intrinsic size fills the width avail.
func (c *Context) replacedWidthHeightIn(box *Box, cbi cbInfo, avail float64) {
	iw, ih, hasSize := box.Image.IntrinsicSize()
	if res, ok := box.Style.Get(css.PImageResolution).(css.Number); ok && res > 0 && box.Image.SVG == nil {
		iw, ih = iw/float64(res), ih/float64(res)
	}
	ratio, explicit := replacedRatio(box)
	// Sizes transferred through the ratio (the ratio of aspect-ratio
	// applies to the box-sizing box).
	toH := func(w float64) float64 { return w / ratio }
	toW := func(h float64) float64 { return h * ratio }
	if explicit {
		toH = func(w float64) float64 { return ratioHeight(box, w, ratio) }
		toW = func(h float64) float64 { return ratioWidth(box, h, ratio) }
	}
	if explicit && hasSize && iw > 0 {
		// aspect-ratio overrides the natural ratio.
		ih = toH(iw)
	}
	w, h := box.W, box.H
	wAuto, hAuto := math.IsNaN(w), math.IsNaN(h)
	switch {
	case wAuto && hAuto:
		switch {
		case hasSize && iw > 0:
			w, h = iw, ih
		case iw > 0 && ratio > 0:
			w, h = iw, toH(iw)
		case ih > 0 && ratio > 0:
			w, h = toW(ih), ih
		case ratio > 0:
			// An intrinsic ratio without an intrinsic size (an SVG image
			// with only a viewBox): the width of a block in normal flow
			// (CSS 2.1 §10.3.2), auto margins being 0.
			w = math.Max(0, avail-nanTo0(box.ML)-nanTo0(box.MR)-box.PL-box.PR-box.BL-box.BR)
			h = toH(w)
		case iw > 0:
			w, h = iw, 150
		case ih > 0:
			w, h = 300, ih
		default:
			w, h = 300, 150
		}
	case wAuto:
		if ratio > 0 {
			w = toW(h)
		} else if hasSize {
			w = iw
		} else {
			w = 300
		}
	case hAuto:
		if ratio > 0 {
			h = toH(w)
		} else if hasSize {
			h = ih
		} else {
			h = 150
		}
	}
	// Min/max constraints (CSS 2.1 §10.4).
	minW, maxW := minMaxWidth(box, cbi.W)
	minH, maxH := minMaxHeight(box, cbi)
	if wAuto && hAuto && ratio > 0 {
		w, h = constrainRatio(w, h, minW, maxW, minH, maxH)
	} else {
		w = math.Max(minW, math.Min(maxW, w))
		h = math.Max(minH, math.Min(maxH, h))
		if wAuto && !hAuto && ratio > 0 {
			w = math.Max(minW, math.Min(maxW, toW(h)))
		}
		if hAuto && !wAuto && ratio > 0 {
			h = math.Max(minH, math.Min(maxH, toH(w)))
		}
	}
	box.W, box.H = w, h
}

func constrainRatio(w, h, minW, maxW, minH, maxH float64) (float64, float64) {
	// CSS 2.1 §10.4: no maximum is infinite, and a zero size is replaced
	// by a tiny one to keep the ratio (like WeasyPrint).
	if w == 0 {
		w = 1e-6
	}
	if h == 0 {
		h = 1e-6
	}
	maxW = math.Max(minW, maxW)
	maxH = math.Max(minH, maxH)
	switch {
	case w > maxW && h > maxH:
		if maxW/w <= maxH/h {
			return maxW, math.Max(minH, maxW*h/w)
		}
		return math.Max(minW, maxH*w/h), maxH
	case w < minW && h < minH:
		if minW/w <= minH/h {
			return math.Min(maxW, minH*w/h), minH
		}
		return minW, math.Min(maxH, minW*h/w)
	case w < minW && h > maxH:
		return minW, maxH
	case w > maxW && h < minH:
		return maxW, minH
	case w > maxW:
		return maxW, math.Max(maxW*h/w, minH)
	case w < minW:
		return minW, math.Min(minW*h/w, maxH)
	case h > maxH:
		return math.Max(maxH*w/h, minW), maxH
	case h < minH:
		return math.Min(minH*w/h, maxW), minH
	}
	return w, h
}

func (c *Context) blockReplacedLayout(box *Box, cbi cbInfo) *Box {
	box.W = specifiedWidth(box, cbi.W)
	box.H = specifiedHeight(box, cbi)
	c.replacedWidthHeight(box, cbi)
	// Margins (CSS 2.1 §10.3.4).
	w := box.W
	blockLevelWidth(box, cbi.W, false, cbi.Style)
	box.W = w
	box.Baseline = box.MarginHeight()
	return box
}
