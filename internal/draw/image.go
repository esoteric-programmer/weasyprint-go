package draw

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/esoteric-programmer/weasyprint-go/internal/css"
	"github.com/esoteric-programmer/weasyprint-go/internal/images"
	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
	"github.com/esoteric-programmer/weasyprint-go/internal/pdf"
)

func (cv *canvas) imageFor(url string) *images.Image {
	if cv.r.images == nil {
		return nil
	}
	return cv.r.images.GetOriented(url, cv.orientation)
}

// imageRef returns the reference of the image XObject, written at the end
// of the document (once the resolution it needs is known).
func (r *Renderer) imageRef(im *images.Image, interpolate bool) pdf.Ref {
	if ref, ok := r.imgRefs[im]; ok {
		if interpolate {
			r.imgInterp[im] = true
		}
		return ref
	}
	ref := r.doc.Reserve()
	r.imgRefs[im] = ref
	r.imgOrder = append(r.imgOrder, im)
	r.imgRatio[im] = 0
	if interpolate {
		r.imgInterp[im] = true
	}
	return ref
}

// useImageAt records the size an image is drawn at, for the maximum
// resolution (dpi option).
func (r *Renderer) useImageAt(im *images.Image, w, h float64, ctm [6]float64) {
	ratio := 1.0
	if r.opts.DPI > 0 && w > 0 && h > 0 {
		// Size on the page, in inches (the CTM is in points), so that
		// transforms and SVG scaling count.
		wi := math.Hypot(ctm[0]*w, ctm[1]*w) / 72
		hi := math.Hypot(ctm[2]*h, ctm[3]*h) / 72
		if wi > 0 && hi > 0 {
			dpi := math.Max(float64(im.Width)/wi, float64(im.Height)/hi)
			if dpi > r.opts.DPI {
				ratio = r.opts.DPI / dpi
			}
		}
	}
	if ratio > r.imgRatio[im] {
		r.imgRatio[im] = ratio
	}
}

// writeImages writes the image XObjects, like WeasyPrint's get_x_object:
// downscaled to the maximum resolution, JPEG images re-encoded with the
// JPEG quality, and other images compressed with PNG predictors when
// optimized.
//
// The images are prepared (scaled, re-encoded, predicted) in parallel:
// imageObject only reads the image and the options, and the objects are
// added to the document afterwards, in order.
func (r *Renderer) writeImages() {
	type result struct{ obj, smask *pdf.Stream }
	n := len(r.imgOrder)
	results := make([]result, n)
	ratios := make([]float64, n)
	interps := make([]bool, n)
	for i, im := range r.imgOrder {
		ratios[i] = r.imgRatio[im]
		if ratios[i] <= 0 {
			ratios[i] = 1
		}
		interps[i] = r.imgInterp[im]
	}
	parallel(n, func(i int) {
		obj, smask := r.imageObject(r.imgOrder[i], interps[i], ratios[i])
		results[i] = result{obj, smask}
	})
	for _, res := range results {
		if cs := res.obj.Dict["ColorSpace"]; cs != nil && cs != pdf.Name("DeviceCMYK") && cs != pdf.Name("DeviceGray") {
			r.rgbColors = true
		}
	}
	for i, im := range r.imgOrder {
		if results[i].smask != nil {
			r.transparency = true
			results[i].obj.Dict["SMask"] = r.doc.Add(results[i].smask)
		}
		r.doc.Set(r.imgRefs[im], results[i].obj)
	}
}

// parallel calls f(0) … f(n-1) on GOMAXPROCS goroutines and re-raises a
// panic in the caller.
func parallel(n int, f func(i int)) {
	workers := min(runtime.GOMAXPROCS(0), n)
	if workers <= 1 {
		for i := 0; i < n; i++ {
			f(i)
		}
		return
	}
	var next atomic.Int64
	var wg sync.WaitGroup
	panics := make([]any, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			defer func() {
				if p := recover(); p != nil {
					panics[w] = p
				}
			}()
			for {
				i := int(next.Add(1) - 1)
				if i >= n {
					return
				}
				f(i)
			}
		}(w)
	}
	wg.Wait()
	for _, p := range panics {
		if p != nil {
			panic(p)
		}
	}
}

// imageObject returns the image XObject of an image and its soft mask
// (nil if opaque), which the caller adds to the document.
func (r *Renderer) imageObject(im *images.Image, interpolate bool, ratio float64) (*pdf.Stream, *pdf.Stream) {
	width, height := im.Width, im.Height
	pixels, alpha, jpegData := im.Pixels, im.Alpha, im.JPEG
	comps, invert := im.Components, im.InvertCMYK
	quality := r.opts.JPEGQuality
	if im.Stencil {
		ratio = 1
	}
	if ratio < 1 || (jpegData != nil && quality > 0) {
		if jpegData != nil && comps == 4 {
			// Go's JPEG encoder only writes RGB: CMYK images are kept as
			// they are, or scaled and compressed losslessly.
			if ratio < 1 {
				if img, err := jpeg.Decode(bytes.NewReader(jpegData)); err == nil {
					b := img.Bounds()
					w := max(1, int(math.Round(float64(b.Dx())*ratio)))
					h := max(1, int(math.Round(float64(b.Dy())*ratio)))
					if c, ok := images.Scale(img, w, h).(*image.CMYK); ok {
						jpegData, pixels, width, height, invert = nil, c.Pix, w, h, false
					}
				}
			}
		} else if jpegData != nil {
			if q := quality; q > 0 || ratio < 1 {
				if q <= 0 {
					q = 75
				}
				if data, w, h, ok := reencodeJPEG(jpegData, ratio, q); ok {
					jpegData, width, height = data, w, h
				}
			}
		} else if ratio < 1 {
			w := max(1, int(math.Round(float64(width)*ratio)))
			h := max(1, int(math.Round(float64(height)*ratio)))
			if alpha != nil {
				pixels, alpha = images.ResampleAlpha(pixels, im.Components, alpha, width, height, w, h)
			} else {
				pixels = images.Resample(pixels, im.Components, width, height, w, h)
			}
			width, height = w, h
		}
	}
	if im.Stencil {
		// Stencil mask (EPS imagemask): 0 bits paint.
		rb := (width + 7) / 8
		data := make([]byte, rb*height)
		for i := range data {
			data[i] = 0xff
		}
		for y := 0; y < height; y++ {
			for x := 0; x < width; x++ {
				if pixels[y*width+x] != 0 {
					data[y*rb+x/8] &^= 0x80 >> (x % 8)
				}
			}
		}
		d := pdf.Dict{"Type": pdf.Name("XObject"), "Subtype": pdf.Name("Image"), "Width": width, "Height": height,
			"ImageMask": true, "BitsPerComponent": 1}
		if interpolate {
			d["Interpolate"] = true
		}
		return &pdf.Stream{Dict: d, Data: data, Compress: true}, nil
	}
	d := pdf.Dict{
		"Type":             pdf.Name("XObject"),
		"Subtype":          pdf.Name("Image"),
		"Width":            width,
		"Height":           height,
		"BitsPerComponent": 8,
	}
	if interpolate {
		d["Interpolate"] = true
	}
	cs := pdf.Name("DeviceRGB")
	switch comps {
	case 1:
		cs = pdf.Name("DeviceGray")
	case 4:
		cs = pdf.Name("DeviceCMYK")
	}
	d["ColorSpace"] = cs
	if jpegData != nil {
		d["Filter"] = pdf.Name("DCTDecode")
		if invert {
			d["Decode"] = []float64{1, 0, 1, 0, 1, 0, 1, 0}
		}
		return &pdf.Stream{Dict: d, Data: jpegData}, nil
	}
	// PNG predictors make most images much smaller, like the PNG data
	// embedded by WeasyPrint.
	encode := func(dict pdf.Dict, data []byte, comps int) []byte {
		if width*height < 64 {
			return data
		}
		dict["DecodeParms"] = pdf.Dict{"Predictor": 15, "Colors": comps, "BitsPerComponent": 8, "Columns": width}
		return pngPredict(data, comps, width, height)
	}
	var smask *pdf.Stream
	if alpha != nil {
		md := pdf.Dict{
			"Type": pdf.Name("XObject"), "Subtype": pdf.Name("Image"),
			"Width": width, "Height": height, "BitsPerComponent": 8,
			"ColorSpace": pdf.Name("DeviceGray"),
		}
		if interpolate {
			md["Interpolate"] = true
		}
		data := encode(md, alpha, 1)
		smask = &pdf.Stream{Dict: md, Data: data, Compress: true}
	}
	data := encode(d, pixels, comps)
	return &pdf.Stream{Dict: d, Data: data, Compress: true}, smask
}

// reencodeJPEG decodes a JPEG image, scales it and encodes it again.
func reencodeJPEG(data []byte, ratio float64, quality int) ([]byte, int, int, bool) {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, false
	}
	b := img.Bounds()
	if ratio < 1 {
		w := max(1, int(math.Round(float64(b.Dx())*ratio)))
		h := max(1, int(math.Round(float64(b.Dy())*ratio)))
		img = images.Scale(img, w, h)
		b = img.Bounds()
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: min(max(quality, 1), 100)}); err != nil {
		return nil, 0, 0, false
	}
	return out.Bytes(), b.Dx(), b.Dy(), true
}

// pngPredict applies PNG predictors to the rows of an image, choosing the
// filter giving the smallest sum of absolute differences for each row.
func pngPredict(data []byte, comps, width, height int) []byte {
	stride := comps * width
	out := make([]byte, (stride+1)*height)
	prev := make([]byte, stride)
	for y := 0; y < height; y++ {
		row := data[y*stride : (y+1)*stride]
		// Sums of absolute values for None, Sub, Up, Average and Paeth,
		// in one pass; then the chosen filter is applied.
		var s0, s1, s2, s3, s4 int
		for i := 0; i < stride; i++ {
			x, b := row[i], prev[i]
			var a, c byte
			if i >= comps {
				a, c = row[i-comps], prev[i-comps]
			}
			s0 += absTab[x]
			s1 += absTab[x-a]
			s2 += absTab[x-b]
			s3 += absTab[x-byte((int(a)+int(b))>>1)]
			s4 += absTab[x-paeth(a, b, c)]
		}
		best, bestSum := 0, s0
		for f, sum := range [4]int{s1, s2, s3, s4} {
			if sum < bestSum {
				best, bestSum = f+1, sum
			}
		}
		o := out[y*(stride+1):]
		o[0] = byte(best)
		o = o[1 : stride+1]
		switch best {
		case 0:
			copy(o, row)
		case 1:
			for i := 0; i < stride; i++ {
				var a byte
				if i >= comps {
					a = row[i-comps]
				}
				o[i] = row[i] - a
			}
		case 2:
			for i := 0; i < stride; i++ {
				o[i] = row[i] - prev[i]
			}
		case 3:
			for i := 0; i < stride; i++ {
				var a byte
				if i >= comps {
					a = row[i-comps]
				}
				o[i] = row[i] - byte((int(a)+int(prev[i]))>>1)
			}
		case 4:
			for i := 0; i < stride; i++ {
				var a, c byte
				if i >= comps {
					a, c = row[i-comps], prev[i-comps]
				}
				o[i] = row[i] - paeth(a, prev[i], c)
			}
		}
		prev = row
	}
	return out
}

// absTab is |int8(v)| for the filter heuristic.
var absTab = func() (t [256]int) {
	for i := range t {
		v := int(int8(i))
		if v < 0 {
			v = -v
		}
		t[i] = v
	}
	return
}()

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// paintImage draws an image scaled into the rectangle.
func (cv *canvas) paintImage(im *images.Image, x, y, w, h float64) {
	if w <= 0 || h <= 0 {
		return
	}
	if im.SVG != nil {
		cv.drawSVG(im.SVG, x, y, w, h)
		return
	}
	if im.EPS != nil {
		if len(cv.filters) > 0 {
			cv.r.warn("Filters are not supported for EPS image " + im.URL)
			if cv.shadow {
				return
			}
		}
		cv.drawEPS(im, x, y, w, h)
		return
	}
	im = cv.filteredImage(im)
	// Like WeasyPrint, only images with image-rendering: auto are
	// interpolated.
	interpolate := cv.imageRendering == "" || cv.imageRendering == "auto"
	ref := cv.r.imageRef(im, interpolate)
	cv.r.useImageAt(im, w, h, cv.c.CTM())
	name := fmt.Sprintf("Im%d", int(ref))
	cv.xobjects[name] = ref
	cv.c.Save()
	cv.c.Transform(w, 0, 0, -h, x, y+h)
	cv.c.DrawXObject(name)
	cv.c.Restore()
}

// drawReplaced draws the content of a replaced box with object-fit.
func (cv *canvas) drawReplaced(b *layout.Box) {
	cv.marked(b, "Figure", func() { cv.drawReplacedContent(b) })
}

func (cv *canvas) drawReplacedContent(b *layout.Box) {
	if b.Image == nil || b.Style.Kw(css.PVisibility) != "visible" {
		return
	}
	cr := contentRect(b)
	if cr.w <= 0 || cr.h <= 0 {
		return
	}
	iw, ih, ok := b.Image.IntrinsicSize()
	ratio := b.Image.Ratio()
	if !ok || iw <= 0 || ih <= 0 {
		iw, ih = cr.w, cr.h
		if ratio > 0 {
			ih = iw / ratio
		}
	}
	w, h := cr.w, cr.h
	switch b.Style.Kw(css.PObjectFit) {
	case "contain", "cover", "scale-down":
		sx, sy := cr.w/iw, cr.h/ih
		s := math.Min(sx, sy)
		if b.Style.Kw(css.PObjectFit) == "cover" {
			s = math.Max(sx, sy)
		}
		if b.Style.Kw(css.PObjectFit) == "scale-down" && s > 1 {
			s = 1
		}
		w, h = iw*s, ih*s
	case "none":
		w, h = iw, ih
	}
	pos, _ := b.Style.Get(css.PObjectPosition).(css.Position)
	px := pos.X.Resolve(cr.w - w)
	py := pos.Y.Resolve(cr.h - h)
	if pos.XOrigin == "right" {
		px = cr.w - w - px
	}
	if pos.YOrigin == "bottom" {
		py = cr.h - h - py
	}
	if cv.blur > 0 {
		cv.paintBlurred(b.Image, rect{cr.x + px, cr.y + py, w, h}, cr, radiiFor(b, "content-box"))
		return
	}
	cv.c.Save()
	pathRounded(cv.c, cr, radiiFor(b, "content-box"))
	cv.c.Clip()
	saved := cv.imageRendering
	cv.imageRendering = b.Style.Kw(css.PImageRendering)
	cv.paintImage(b.Image, cr.x+px, cr.y+py, w, h)
	cv.imageRendering = saved
	cv.c.Restore()
}
