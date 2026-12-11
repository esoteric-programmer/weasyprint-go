package weasyprint

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// Benchmarks for slow documents: many PNG images (compression) and long
// texts with "text-wrap-style: pretty" and hyphenation.
//
//	go test -run '^$' -bench . -benchtime 3x
//	go test -run '^$' -bench PrettyText -cpuprofile cpu.out

// photoPNG returns a photo-like PNG (gradients and noise compress
// poorly, like photographs).
func photoPNG(seed int64, w, h int) []byte {
	r := rand.New(rand.NewSource(seed))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	fx, fy := r.Float64()*0.05, r.Float64()*0.05
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := math.Sin(float64(x)*fx) * math.Cos(float64(y)*fy)
			img.SetNRGBA(x, y, color.NRGBA{
				uint8(128 + 100*v + float64(r.Intn(24))),
				uint8(float64(x*255/w) + float64(r.Intn(16))),
				uint8(float64(y*255/h) + float64(r.Intn(16))),
				255,
			})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// chartPNG returns a chart-like PNG (flat areas and lines compress well,
// where the zlib level matters most).
func chartPNG(seed int64, w, h int) []byte {
	r := rand.New(rand.NewSource(seed))
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	bars := 5 + r.Intn(10)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{255, 255, 255, 255}
			bar := x * bars / w
			if top := h - (bar*37+int(seed)*13)%h; y > top && x%(w/bars) > 4 {
				c = color.NRGBA{uint8(40 * bar), 90, uint8(255 - 20*bar), 255}
			}
			if y%50 == 0 || x%80 == 0 {
				c = color.NRGBA{200, 200, 200, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// manyPNGsHTML returns a document with n different PNG images.
func manyPNGsHTML(n, w, h int) string {
	return imagesHTML(n, func(i int) []byte { return photoPNG(int64(i), w, h) })
}

func imagesHTML(n int, gen func(i int) []byte) string {
	var s strings.Builder
	s.WriteString(`<style>img{width:45%;margin:2px}</style>`)
	for i := 0; i < n; i++ {
		fmt.Fprintf(&s, `<img src="data:image/png;base64,%s">`, base64.StdEncoding.EncodeToString(gen(i)))
	}
	return s.String()
}

var benchWords = strings.Fields(`Die Silbentrennung ist ein wichtiger Bestandteil der Typografie
und hilft dabei, Textblöcke gleichmäßig zu gestalten. Besonders im Blocksatz
entstehen ohne Trennung große Lücken zwischen den Wörtern. Donaudampfschifffahrtsgesellschaft
Kapitänsmütze Rechtschreibreform Bundesverfassungsgericht Arbeitsunfähigkeitsbescheinigung
Grundstücksverkehrsgenehmigungszuständigkeitsübertragungsverordnung ist ein langes Wort,
das selten vorkommt, aber die Zeilenumbruchberechnung herausfordert. Kurze Wörter wie
und, oder, aber, doch, nur, auch, noch, schon wechseln sich mit längeren ab.`)

// prettyTextHTML returns a long justified, hyphenated text in paragraphs.
func prettyTextHTML(paragraphs, words int, style string) string {
	r := rand.New(rand.NewSource(1))
	var s strings.Builder
	fmt.Fprintf(&s, `<html lang=de><style>p{text-align:justify;hyphens:auto;text-wrap-style:%s;font:11pt 'DejaVu Serif'}</style>`, style)
	for p := 0; p < paragraphs; p++ {
		s.WriteString("<p>")
		for i := 0; i < words; i++ {
			s.WriteString(benchWords[r.Intn(len(benchWords))])
			s.WriteByte(' ')
		}
		s.WriteString("</p>")
	}
	return s.String()
}

func benchRender(b *testing.B, src string) {
	b.Helper()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc, err := HTMLFromString(src, "").Render(nil)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := doc.PDF(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkManyPNGs(b *testing.B) {
	benchRender(b, manyPNGsHTML(24, 800, 600))
}

func BenchmarkManyChartPNGs(b *testing.B) {
	benchRender(b, imagesHTML(24, func(i int) []byte { return chartPNG(int64(i), 1600, 1000) }))
}

func BenchmarkPrettyText(b *testing.B) {
	benchRender(b, prettyTextHTML(60, 150, "pretty"))
}

func BenchmarkGreedyText(b *testing.B) {
	benchRender(b, prettyTextHTML(60, 150, "auto"))
}

// timeRender returns the time of a render and write.
func timeRender(t *testing.T, src string) (time.Duration, []byte) {
	t.Helper()
	start := time.Now()
	doc, err := HTMLFromString(src, "").Render(nil)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := doc.PDF()
	if err != nil {
		t.Fatal(err)
	}
	return time.Since(start), pdf
}

// TestOutputIsDeterministic checks that rendering twice gives the same
// file (parallel compression must not change the output).
func TestOutputIsDeterministic(t *testing.T) {
	src := manyPNGsHTML(6, 200, 150) + prettyTextHTML(4, 80, "pretty")
	_, a := timeRender(t, src)
	_, b := timeRender(t, src)
	if !bytes.Equal(a, b) {
		t.Fatal("two renders differ")
	}
}

// The compression level changes the size of the PDF, 0 is the default
// level (5), and levels out of range are rejected.
func TestCompressionLevel(t *testing.T) {
	doc, err := HTMLFromString(prettyTextHTML(20, 100, "auto"), "").Render(nil)
	if err != nil {
		t.Fatal(err)
	}
	size := map[int]int{}
	for _, l := range []int{0, 1, 5, 9} {
		var b bytes.Buffer
		if err := doc.WritePDFWithOptions(&b, PDFOptions{CompressionLevel: l}); err != nil {
			t.Fatal(err)
		}
		size[l] = b.Len()
	}
	if size[0] != size[5] || (size[1] <= size[5] || size[5] <= size[9]) {
		t.Errorf("sizes by level: %v", size)
	}
	for _, l := range []int{-1, 10} {
		if err := doc.WritePDFWithOptions(io.Discard, PDFOptions{CompressionLevel: l}); err == nil {
			t.Errorf("level %d accepted", l)
		}
	}
}
