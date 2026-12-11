package draw

import (
	"fmt"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
	"github.com/esoteric-programmer/weasyprint-go/internal/pdf"
)

// hasMask reports whether a box has a mask-image.
func hasMask(b *layout.Box) bool {
	return b.Style != nil && b.Kind != layout.KText && b.Kind != layout.KLine && b.Style.HasMask()
}

// paintMasked draws what paint draws for the box b with its mask-image, as
// a PDF soft mask (so gradients stay vector graphics). The content is a
// group: the soft masks used inside would replace the one of the box.
func (cv *canvas) paintMasked(b *layout.Box, paint func()) {
	if !hasMask(b) {
		paint()
		return
	}
	cv.pushGroup()
	paint()
	content := cv.popGroup([4]float64{-1e5, -1e5, 1e5, 1e5})

	// The mask layers are not changed by the filters of the content.
	filters, blur := cv.filters, cv.blur
	cv.filters, cv.blur = nil, 0
	cv.pushGroup()
	cv.drawMaskLayers(b)
	group := cv.popGroup([4]float64{-1e5, -1e5, 1e5, 1e5})
	cv.filters, cv.blur = filters, blur

	// All layers use the mode of the first one. Images and gradients are
	// alpha masks by default.
	modes, _ := b.Style.Get(css.PMaskMode).([]string)
	mode := pdf.Name("Alpha")
	if layerValue(modes, 0) == "luminance" {
		mode = pdf.Name("Luminosity")
	}
	cv.r.transparency = true
	ref := cv.xobjects[group]
	delete(cv.xobjects, group) // only used by the graphics state
	name := fmt.Sprintf("MI%d", cv.r.nextID())
	cv.states[name] = cv.r.doc.Add(pdf.Dict{"Type": pdf.Name("ExtGState"),
		"SMask": pdf.Dict{"Type": pdf.Name("Mask"), "S": mode, "G": ref}, "ca": 1, "AIS": false})
	cv.c.Save()
	cv.c.SetState(name)
	cv.c.DrawXObject(content)
	cv.c.Restore()
}

// drawMaskLayers draws the mask layers of a box, like background layers.
func (cv *canvas) drawMaskLayers(b *layout.Box) {
	s := b.Style
	clips, _ := s.Get(css.PMaskClip).([]string)
	cv.drawLayers(s, b, layerProps{css.PMaskImage, css.PMaskOrigin, css.PMaskRepeat, css.PMaskPosition, css.PMaskSize}, nil,
		func(i int) (rect, [4][2]float64) {
			which := layerValue(clips, i)
			if which == "no-clip" {
				// Tiles cover the overflow within a margin of the size
				// of a page around the box.
				r := borderRect(b)
				mx, my := 0.0, 0.0
				if cv.pageBox != nil {
					mx, my = cv.pageBox.MarginWidth(), cv.pageBox.MarginHeight()
				}
				return rect{r.x - mx, r.y - my, r.w + 2*mx, r.h + 2*my}, [4][2]float64{}
			}
			return boxRect(b, which), radiiFor(b, which)
		})
}
