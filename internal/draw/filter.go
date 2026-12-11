package draw

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"math"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
	"github.com/esoteric-programmer/weasyprint-go/internal/images"
	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
)

// The filter property. PDF has no filters, so they are applied while
// drawing, without rasterizing the element:
//
//   - Color functions change each color that is written (text, borders,
//     gradient stops, vector images) and the pixels of raster images.
//   - drop-shadow() draws the element a second time below itself, moved and
//     with all colors replaced by the one of the shadow.
//   - Blurring needs pixels: blur() and blurred shadows are supported for
//     raster images without background, border or box-shadow. Other
//     elements are drawn without them, with a warning.

// colorFilter is a filter applied to the colors being drawn.
type colorFilter struct {
	key string // identifies the filter, to share filtered images
	f   func(c [4]float64) [4]float64
}

// matrixFilter returns the filter multiplying RGB colors by m.
func matrixFilter(key string, m [9]float64) colorFilter {
	return colorFilter{key, func(c [4]float64) [4]float64 {
		return [4]float64{
			m[0]*c[0] + m[1]*c[1] + m[2]*c[2],
			m[3]*c[0] + m[4]*c[1] + m[5]*c[2],
			m[6]*c[0] + m[7]*c[1] + m[8]*c[2],
			c[3],
		}
	}}
}

// linearFilter returns the filter computing slope*v + intercept.
func linearFilter(key string, slope, intercept float64) colorFilter {
	return colorFilter{key, func(c [4]float64) [4]float64 {
		for i := 0; i < 3; i++ {
			c[i] = slope*c[i] + intercept
		}
		return c
	}}
}

// newColorFilter returns the filter of a color function (Filter Effects 1
// §8 and the matrices of SVG's feColorMatrix).
func newColorFilter(f css.FilterFunc) (colorFilter, bool) {
	a := f.Amount
	key := fmt.Sprintf("%s(%g)", f.Name, a)
	saturate := func(s float64) colorFilter {
		return matrixFilter(key, [9]float64{
			0.213 + 0.787*s, 0.715 - 0.715*s, 0.072 - 0.072*s,
			0.213 - 0.213*s, 0.715 + 0.285*s, 0.072 - 0.072*s,
			0.213 - 0.213*s, 0.715 - 0.715*s, 0.072 + 0.928*s,
		})
	}
	switch f.Name {
	case "brightness":
		return linearFilter(key, a, 0), true
	case "contrast":
		return linearFilter(key, a, 0.5-0.5*a), true
	case "invert":
		return linearFilter(key, 1-2*a, a), true
	case "saturate":
		return saturate(a), true
	case "grayscale":
		g := 1 - a
		return matrixFilter(key, [9]float64{
			0.2126 + 0.7874*g, 0.7152 - 0.7152*g, 0.0722 - 0.0722*g,
			0.2126 - 0.2126*g, 0.7152 + 0.2848*g, 0.0722 - 0.0722*g,
			0.2126 - 0.2126*g, 0.7152 - 0.7152*g, 0.0722 + 0.9278*g,
		}), true
	case "sepia":
		g := 1 - a
		return matrixFilter(key, [9]float64{
			0.393 + 0.607*g, 0.769 - 0.769*g, 0.189 - 0.189*g,
			0.349 - 0.349*g, 0.686 + 0.314*g, 0.168 - 0.168*g,
			0.272 - 0.272*g, 0.534 - 0.534*g, 0.131 + 0.869*g,
		}), true
	case "hue-rotate":
		c, s := math.Cos(a), math.Sin(a)
		return matrixFilter(key, [9]float64{
			0.213 + c*0.787 - s*0.213, 0.715 - c*0.715 - s*0.715, 0.072 - c*0.072 + s*0.928,
			0.213 - c*0.213 + s*0.143, 0.715 + c*0.285 + s*0.140, 0.072 - c*0.072 - s*0.283,
			0.213 - c*0.213 - s*0.787, 0.715 - c*0.715 + s*0.715, 0.072 + c*0.928 + s*0.072,
		}), true
	}
	return colorFilter{}, false
}

// silhouette returns the filter replacing colors by col, keeping only
// their opacity.
func silhouette(col css.Color) colorFilter {
	return colorFilter{fmt.Sprintf("silhouette(%g %g %g)", col.R, col.G, col.B), func(c [4]float64) [4]float64 {
		return [4]float64{col.R, col.G, col.B, c[3]}
	}}
}

// applyFilters applies the current filters to an RGBA color. The filters
// of inner elements and the first functions of a list, added last, are
// applied first. Like browsers, each function clamps its result.
func (cv *canvas) applyFilters(c [4]float64) [4]float64 {
	for i := len(cv.filters) - 1; i >= 0; i-- {
		c = cv.filters[i].f(c)
		for j := range c {
			c[j] = math.Max(0, math.Min(1, c[j]))
		}
	}
	return c
}

// filterColor applies the current filters to a color. Filters work in
// sRGB: colors in other color spaces are converted.
func (cv *canvas) filterColor(col css.Color) css.Color {
	if len(cv.filters) == 0 {
		return col
	}
	c := cv.applyFilters([4]float64{col.R, col.G, col.B, col.A})
	return css.Color{R: c[0], G: c[1], B: c[2], A: c[3]}
}

// filterGradient returns the gradient with filtered stops.
func (cv *canvas) filterGradient(g *css.Gradient) *css.Gradient {
	out := *g
	out.Stops = append([]css.ColorStop{}, g.Stops...)
	for i, s := range out.Stops {
		c, ok := s.Color.(css.Color)
		if !ok {
			c = css.Color{A: 1}
		}
		out.Stops[i].Color = cv.filterColor(c)
	}
	return &out
}

// filterKey identifies the current filters.
func (cv *canvas) filterKey() string {
	key := ""
	for _, f := range cv.filters {
		key += f.key + " "
	}
	return key
}

// rgbSamples returns the RGB samples and alpha channel (nil if opaque) of
// a raster image.
func rgbSamples(im *images.Image) (pix, alpha []byte, ok bool) {
	n := im.Width * im.Height
	if im.JPEG != nil {
		img, err := jpeg.Decode(bytes.NewReader(im.JPEG))
		if err != nil {
			return nil, nil, false
		}
		b := img.Bounds()
		if b.Dx() != im.Width || b.Dy() != im.Height {
			return nil, nil, false
		}
		pix = make([]byte, 0, 3*n)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				pix = append(pix, byte(r>>8), byte(g>>8), byte(b>>8))
			}
		}
		return pix, nil, true
	}
	if im.Pixels == nil || im.Stencil {
		return nil, nil, false
	}
	switch im.Components {
	case 3:
		return im.Pixels, im.Alpha, true
	case 1:
		pix = make([]byte, 0, 3*n)
		for _, v := range im.Pixels {
			pix = append(pix, v, v, v)
		}
		return pix, im.Alpha, true
	case 4:
		pix = make([]byte, 0, 3*n)
		for i := 0; i+3 < len(im.Pixels); i += 4 {
			p := im.Pixels[i : i+4]
			k := 255 - int(p[3])
			for _, v := range p[:3] {
				pix = append(pix, byte((255-int(v))*k/255))
			}
		}
		return pix, im.Alpha, true
	}
	return nil, nil, false
}

// filteredQuality is the quality of JPEG images encoded again after
// filtering.
const filteredQuality = 95

// filteredImage returns a raster image with the current filters applied to
// its pixels.
func (cv *canvas) filteredImage(im *images.Image) *images.Image {
	if len(cv.filters) == 0 {
		return im
	}
	return cv.r.derivedImage(im, cv.filterKey(), func() *images.Image {
		src, srcAlpha, ok := rgbSamples(im)
		if !ok {
			cv.r.warn("Filters are not supported for image " + im.URL)
			return im
		}
		out := &images.Image{URL: im.URL, Width: im.Width, Height: im.Height, Components: 3,
			Pixels: make([]byte, len(src)), Alpha: srcAlpha}
		// Neighboring pixels often have the same color.
		var last, res [3]byte
		for i := 0; i+2 < len(src); i += 3 {
			p := [3]byte{src[i], src[i+1], src[i+2]}
			if i == 0 || p != last {
				// No color filter depends on the opacity or changes it.
				c := cv.applyFilters([4]float64{float64(p[0]) / 255, float64(p[1]) / 255, float64(p[2]) / 255, 1})
				last, res = p, [3]byte{toByte(c[0]), toByte(c[1]), toByte(c[2])}
			}
			copy(out.Pixels[i:], res[:])
		}
		if im.JPEG == nil {
			return out
		}
		// Photos stay JPEG images, which are much smaller.
		img := image.NewRGBA(image.Rect(0, 0, im.Width, im.Height))
		for i, j := 0, 0; j < len(img.Pix); i, j = i+3, j+4 {
			copy(img.Pix[j:], out.Pixels[i:i+3])
			img.Pix[j+3] = 255
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: filteredQuality}); err == nil {
			out.JPEG, out.Pixels = buf.Bytes(), nil
		}
		return out
	})
}

// derivedImage returns the image computed by f from im, once for each key.
func (r *Renderer) derivedImage(im *images.Image, key string, f func() *images.Image) *images.Image {
	k := derivedKey{im, key}
	if d, ok := r.derived[k]; ok {
		return d
	}
	d := f()
	if r.derived == nil {
		r.derived = map[derivedKey]*images.Image{}
	}
	r.derived[k] = d
	return d
}

type derivedKey struct {
	im  *images.Image
	key string
}

func toByte(v float64) byte { return byte(math.Round(255 * math.Max(0, math.Min(1, v)))) }

// paintFiltered calls paint, which draws the box b, with filter functions.
func (cv *canvas) paintFiltered(b *layout.Box, fs []css.FilterFunc, paint func()) {
	if len(fs) == 0 {
		paint()
		return
	}
	// The last function applies to the result of the others.
	last, rest := fs[len(fs)-1], fs[:len(fs)-1]
	inner := func() { cv.paintFiltered(b, rest, paint) }
	switch last.Name {
	case "opacity":
		if last.Amount < 1 {
			cv.paintGroup(last.Amount, inner)
			return
		}
		inner()
	case "blur":
		sigma := last.Blur.V
		if sigma > 0 && !blurrable(b) {
			cv.r.warn("Ignored filter blur(): only supported for raster images without background, border and box-shadow")
			sigma = 0
		}
		cv.withBlur(sigma, inner)
	case "drop-shadow":
		sh := last.Shadow
		// The blur radius is twice the standard deviation.
		sigma := sh.Blur.V / 2
		if sigma > 0 && !blurrable(b) {
			cv.r.warn("Ignored filter drop-shadow() with a blur radius: only supported for raster images without background, border and box-shadow")
			inner()
			return
		}
		col := b.Style.ResolveColor(sh.Color)
		if col.A > 0 {
			cv.artifact(func() {
				saved := cv.shadow
				cv.shadow = true
				cv.c.Save()
				cv.c.Transform(1, 0, 0, 1, sh.X.V, sh.Y.V)
				cv.paintGroup(col.A, func() {
					cv.withFilter(silhouette(col), func() { cv.withBlur(sigma, inner) })
				})
				cv.c.Restore()
				cv.shadow = saved
			})
		}
		inner()
	default:
		f, ok := newColorFilter(last)
		if !ok {
			inner()
			return
		}
		cv.withFilter(f, inner)
	}
}

// withFilter calls f with a color filter applied after the ones f adds.
func (cv *canvas) withFilter(cf colorFilter, f func()) {
	saved := cv.filters
	cv.filters = append(saved[:len(saved):len(saved)], cf)
	f()
	cv.filters = saved
}

// withBlur calls f with a Gaussian blur, combined with the current one.
func (cv *canvas) withBlur(sigma float64, f func()) {
	saved := cv.blur
	cv.blur = math.Hypot(saved, sigma)
	f()
	cv.blur = saved
}

// paintGroup draws what f draws as a group with an opacity.
func (cv *canvas) paintGroup(opacity float64, f func()) {
	if opacity >= 1 {
		f()
		return
	}
	cv.pushGroup()
	f()
	name := cv.popGroup([4]float64{-1e5, -1e5, 1e5, 1e5})
	cv.c.Save()
	cv.c.SetState(cv.alphaState(opacity, opacity))
	cv.c.DrawXObject(name)
	cv.c.Restore()
}

// blurrable reports whether a box only draws a raster image.
func blurrable(b *layout.Box) bool {
	if b.Kind != layout.KReplaced || b.Image == nil || b.Image.SVG != nil || b.Image.EPS != nil {
		return false
	}
	if _, ok := b.Style.Get(css.PBoxShadow).([]css.Shadow); ok {
		return false
	}
	return !hasBackground(b.Style) && b.BT == 0 && b.BR == 0 && b.BB == 0 && b.BL == 0
}

// blurResolution is the number of pixels per standard deviation of blurred
// images, which have no finer details.
const blurResolution = 8

// paintBlurred draws a raster image, scaled to the rectangle dst and
// clipped by the rounded rectangle clip, with the current filters and blur.
func (cv *canvas) paintBlurred(im *images.Image, dst, clip rect, radii [4][2]float64) {
	if dst.w <= 0 || dst.h <= 0 || clip.w <= 0 || clip.h <= 0 {
		return
	}
	// The resolution of the image, if it is not finer than needed.
	res := func(native float64) float64 {
		return math.Max(2/cv.blur, math.Min(native, blurResolution/cv.blur))
	}
	nx := gridSize(clip.w, res(float64(im.Width)/dst.w))
	ny := gridSize(clip.h, res(float64(im.Height)/dst.h))
	dx, dy := clip.w/float64(nx), clip.h/float64(ny) // pixel size
	padX, padY := int(math.Ceil(3*cv.blur/dx)), int(math.Ceil(3*cv.blur/dy))

	// The position is relative: the shadows of images repeated on several
	// pages are shared.
	key := fmt.Sprintf("%sblur(%.4f) %.3f %.3f %.3f %.3f %.3f %.3f %.3f", cv.filterKey(), cv.blur,
		dst.x-clip.x, dst.y-clip.y, dst.w, dst.h, clip.w, clip.h, radii)
	blurred := cv.r.derivedImage(im, key, func() *images.Image {
		src := cv.filteredImage(im)
		pix, alpha, ok := rgbSamples(src)
		if !ok {
			return nil
		}
		w, h := nx+2*padX, ny+2*padY
		// Premultiplied samples on the grid, with the padding.
		xs := coverage(w, padX, dx, dst.x-clip.x, dst.w, im.Width, nx)
		ys := coverage(h, padY, dy, dst.y-clip.y, dst.h, im.Height, ny)
		rows := make([]float32, 4*w*im.Height)
		parallel(im.Height, func(y int) {
			for x, spans := range xs {
				var s [4]float32
				for _, sp := range spans {
					i := y*im.Width + sp.index
					a := sp.weight
					if alpha != nil {
						a *= float32(alpha[i]) / 255
					}
					s[0] += a * float32(pix[3*i])
					s[1] += a * float32(pix[3*i+1])
					s[2] += a * float32(pix[3*i+2])
					s[3] += a * 255
				}
				copy(rows[4*(y*w+x):], s[:])
			}
		})
		grid := combineRows(rows, ys, w)
		if hasRadii(radii) {
			clipGrid(grid, w, padX, padY, nx, ny, dx, dy, clip, radii)
		}
		// Gaussian blur: along the rows, then along the columns.
		kx, ky := gaussian(cv.blur/dx, padX), gaussian(cv.blur/dy, padY)
		tmp := make([]float32, len(grid))
		parallel(h, func(y int) {
			for x := 0; x < w; x++ {
				var s [4]float32
				for k, weight := range kx {
					if i := x + k - padX; i >= 0 && i < w {
						for c := range s {
							s[c] += weight * grid[4*(y*w+i)+c]
						}
					}
				}
				copy(tmp[4*(y*w+x):], s[:])
			}
		})
		spans := make([][]span, h)
		for y := range spans {
			for k, weight := range ky {
				if i := y + k - padY; i >= 0 && i < h {
					spans[y] = append(spans[y], span{i, weight})
				}
			}
		}
		grid = combineRows(tmp, spans, w)
		out := &images.Image{URL: im.URL, Width: w, Height: h, Components: 3,
			Pixels: make([]byte, 3*w*h), Alpha: make([]byte, w*h)}
		for i := range out.Alpha {
			a := float64(grid[4*i+3])
			if a <= 0 {
				continue
			}
			for c := 0; c < 3; c++ {
				out.Pixels[3*i+c] = toByte(float64(grid[4*i+c]) / a)
			}
			out.Alpha[i] = toByte(a / 255)
		}
		return out
	})
	if blurred == nil {
		cv.r.warn("Blur is not supported for image " + im.URL)
		return
	}
	// The filters are already applied.
	filters, blur, rendering := cv.filters, cv.blur, cv.imageRendering
	cv.filters, cv.blur, cv.imageRendering = nil, 0, ""
	cv.paintImage(blurred, clip.x-float64(padX)*dx, clip.y-float64(padY)*dy, float64(nx+2*padX)*dx, float64(ny+2*padY)*dy)
	cv.filters, cv.blur, cv.imageRendering = filters, blur, rendering
}

// gridSize returns the number of pixels of a length at a resolution.
func gridSize(length, res float64) int {
	return int(math.Max(1, math.Min(4000, math.Ceil(length*res))))
}

// span is a weighted source sample.
type span struct {
	index  int
	weight float32
}

// coverage returns the source samples covered by each of the n pixels of a
// grid with the given pixel size, inner pixels after pad ones. The size
// source samples cover the length from start.
func coverage(n, pad int, pixel, start, length float64, size, inner int) [][]span {
	out := make([][]span, n)
	scale := float64(size) / length
	for i := pad; i < pad+inner; i++ {
		a := (float64(i-pad)*pixel - start) * scale
		b := a + pixel*scale
		for s := max(0, int(math.Floor(a))); s < size && float64(s) < b; s++ {
			if o := math.Min(b, float64(s+1)) - math.Max(a, float64(s)); o > 0 {
				out[i] = append(out[i], span{s, float32(o / (b - a))})
			}
		}
	}
	return out
}

// combineRows returns rows of w RGBA pixels that are weighted sums of the
// rows of src.
func combineRows(src []float32, spans [][]span, w int) []float32 {
	out := make([]float32, 4*w*len(spans))
	parallel(len(spans), func(y int) {
		row := out[4*w*y : 4*w*(y+1)]
		for _, sp := range spans[y] {
			for i, v := range src[4*w*sp.index : 4*w*(sp.index+1)] {
				row[i] += sp.weight * v
			}
		}
	})
	return out
}

// gaussian returns the normalized weights of a Gaussian with a standard
// deviation in pixels, from -n to n.
func gaussian(sigma float64, n int) []float32 {
	weights := make([]float64, 2*n+1)
	sum := 0.0
	for i := range weights {
		x := float64(i-n) / sigma
		weights[i] = math.Exp(-x * x / 2)
		sum += weights[i]
	}
	out := make([]float32, len(weights))
	for i, v := range weights {
		out[i] = float32(v / sum)
	}
	return out
}

// clipGrid multiplies the pixels of a grid by their coverage by a rounded
// rectangle filling the inner nx×ny pixels.
func clipGrid(grid []float32, w, padX, padY, nx, ny int, dx, dy float64, clip rect, radii [4][2]float64) {
	inside := func(x, y float64) bool {
		for i, r := range radii {
			if r[0] <= 0 || r[1] <= 0 {
				continue
			}
			// Distances from the sides of the corner.
			cx, cy := x, y
			if i == 1 || i == 2 {
				cx = clip.w - x
			}
			if i >= 2 {
				cy = clip.h - y
			}
			if cx < r[0] && cy < r[1] && math.Hypot(1-cx/r[0], 1-cy/r[1]) > 1 {
				return false
			}
		}
		return true
	}
	const samples = 4
	for y := 0; y < ny; y++ {
		for x := 0; x < nx; x++ {
			n := 0
			for s := 0; s < samples*samples; s++ {
				if inside((float64(x)+(float64(s%samples)+0.5)/samples)*dx, (float64(y)+(float64(s/samples)+0.5)/samples)*dy) {
					n++
				}
			}
			if n < samples*samples {
				p := grid[4*((y+padY)*w+x+padX):]
				for c := 0; c < 4; c++ {
					p[c] *= float32(n) / (samples * samples)
				}
			}
		}
	}
}
