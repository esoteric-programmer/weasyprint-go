package layout

import (
	"math"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
)

// aspectRatio returns the preferred aspect ratio (width / height) given
// by the aspect-ratio property of a non-replaced box, or 0 (CSS Sizing 4
// §5.1). Inline boxes and table parts have none.
func aspectRatio(b *Box) float64 {
	switch {
	case b.Style == nil || b.Anonymous:
		return 0
	case b.Kind == KBlock, b.Kind == KInlineBlock, b.Kind == KFlex, b.Kind == KGrid:
	default:
		return 0
	}
	ar, _ := b.Style.Get(css.PAspectRatio).(css.AspectRatio)
	return ar.Ratio
}

// replacedRatio returns the aspect ratio of a replaced box: its natural
// ratio, unless aspect-ratio gives a ratio without auto (or with auto
// and the image has no natural ratio). explicit is true for the ratio
// of the property.
func replacedRatio(b *Box) (ratio float64, explicit bool) {
	ratio = b.Image.Ratio()
	if b.Style == nil {
		return ratio, false
	}
	ar, _ := b.Style.Get(css.PAspectRatio).(css.AspectRatio)
	if ar.Ratio > 0 && (!ar.Auto || ratio <= 0) {
		return ar.Ratio, !ar.Auto
	}
	return ratio, false
}

// ratioBoxSizing returns the sizes added to the content box to get the
// box the aspect ratio applies to: the box-sizing box for a ratio, the
// content box for "auto && ratio" (like natural ratios).
func ratioBoxSizing(b *Box) (float64, float64) {
	if ar, _ := b.Style.Get(css.PAspectRatio).(css.AspectRatio); ar.Auto {
		return 0, 0
	}
	return boxSizingWidthStyle(b.Style), boxSizingHeightStyle(b.Style)
}

// ratioHeight returns the content height of a box with the aspect ratio
// r and the content width w.
func ratioHeight(b *Box, w, r float64) float64 {
	bw, bh := ratioBoxSizing(b)
	return math.Max(0, (w+bw)/r-bh)
}

// ratioWidth returns the content width of a box with the aspect ratio r
// and the content height h.
func ratioWidth(b *Box, h, r float64) float64 {
	bw, bh := ratioBoxSizing(b)
	return math.Max(0, (h+bh)*r-bw)
}

// transferredWidthLimits returns the min and max content widths given by
// the min and max heights of a box with an aspect ratio and auto sizes.
func transferredWidthLimits(b *Box, cbi cbInfo) (float64, float64) {
	r := aspectRatio(b)
	if r <= 0 {
		return 0, math.Inf(1)
	}
	mnH, mxH := minMaxHeight(b, cbi)
	mn, mx := 0.0, math.Inf(1)
	if mnH > 0 {
		mn = ratioWidth(b, mnH, r)
	}
	if !math.IsInf(mxH, 1) {
		mx = ratioWidth(b, mxH, r)
	}
	return mn, mx
}

// definiteRatioWidth returns the content width given by the aspect ratio
// of a box with an auto width and a definite height (a length, or a
// percentage of the definite height cbH), clamped by its min and max
// widths; ok is false otherwise. With min-width: auto, the width is at
// least the min-content width of the content (its automatic minimum
// size, CSS Sizing 4 §5.2), unless the box is a scroll container.
func (c *Context) definiteRatioWidth(b *Box, cbW, cbH float64) (float64, bool) {
	r := aspectRatio(b)
	if r <= 0 || b == c.ratioSkip || !b.Style.IsAuto(css.PWidth) {
		return 0, false
	}
	h := b.H
	if math.IsNaN(h) {
		l, ok := b.Style.Get(css.PHeight).(css.Length)
		if !ok || (l.IsPercent() && math.IsNaN(cbH)) {
			return 0, false
		}
		h = math.Max(0, l.Resolve(cbH)-boxSizingHeightStyle(b.Style))
		hcb := cbInfo{H: cbH, HAuto: math.IsNaN(cbH)}
		mnH, mxH := minMaxHeight(b, hcb)
		h = math.Max(mnH, math.Min(mxH, h))
	}
	w := ratioWidth(b, h, r)
	mn, mx := 0.0, math.Inf(1)
	if !math.IsNaN(cbW) {
		mn, mx = minMaxWidth(b, cbW)
	} else {
		mn, mx = minMaxWidth(b, 0)
		if l, ok := b.Style.Get(css.PMaxWidth).(css.Length); ok && l.IsPercent() {
			mx = math.Inf(1)
		}
	}
	if b.Style.IsAuto(css.PMinWidth) && !isScrollContainer(b) {
		saved := c.ratioSkip
		c.ratioSkip = b
		mn = math.Max(mn, math.Min(c.minContent(b, false), mx))
		c.ratioSkip = saved
	}
	return math.Max(mn, math.Min(mx, w)), true
}
