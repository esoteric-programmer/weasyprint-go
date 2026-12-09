package weasyprint

import (
	"bytes"
	"encoding/base64"
	"strings"
	"sync"
	"testing"
)

// Documents rendered from several goroutines share the font, shaping
// plan, hyphenation and image caches: they must give the same PDF as a
// serial rendering (run with -race).
func TestConcurrentRendering(t *testing.T) {
	src := `<html lang=de><style>
body{font:11pt 'DejaVu Serif'} h1{font:bold 16pt 'DejaVu Sans';font-variant:small-caps}
p{text-align:justify;hyphens:auto;text-wrap-style:pretty;width:60mm}
.ar{direction:rtl;font-family:'DejaVu Sans'} i{font-style:italic} code{font-family:monospace}
</style><h1>Gleichzeitige Darstellung</h1>
<p>` + strings.Repeat("Die Donaudampfschifffahrtsgesellschaft beantragte eine Überprüfung der Silbentrennung. Ǆ ḗ x̃ ŏ̈ ﬃ <i>office affine</i> <code>VA AV</code>. ", 3) + `</p>
<p lang=en>Internationalization representatives discussed extraordinary circumstances.</p>
<p class=ar lang=ar>مرحبا بالعالم والسلام عليكم</p>
<p lang=el>Καλημέρα κόσμε, ΑΒΓΔ.</p>
<svg width=60 height=30><rect width=60 height=30 fill=teal/><text x=5 y=20 font-size=12>SVG</text></svg>
<table border=1><tr><td>a</td><td style="word-break:break-all">abcdefghij</td></tr></table>
<div style="display:flex;flex-direction:column;width:200px"><div style="align-self:center">flex</div></div>
<img src="` + photoDataURI() + `">`
	render1 := func() []byte {
		doc, err := HTMLFromString(src, "").Render(nil)
		if err != nil {
			t.Error(err)
			return nil
		}
		pdf, err := doc.PDF()
		if err != nil {
			t.Error(err)
		}
		return pdf
	}
	var wg sync.WaitGroup
	out := make([][]byte, 6)
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			out[i] = render1()
		}(i)
	}
	wg.Wait()
	for i := 1; i < len(out); i++ {
		if !bytes.Equal(out[i], out[0]) {
			t.Errorf("rendering %d differs", i)
		}
	}
}

func photoDataURI() string {
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(photoPNG(7, 40, 30))
}
