package otl

import (
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/esoteric-programmer/weasyprint-go/internal/fonts"
)

// Plans are cached and shared between goroutines: shaping with one plan
// from several goroutines must give the same glyphs as shaping serially
// (run with -race).
func TestPlanConcurrentShaping(t *testing.T) {
	data, err := os.ReadFile("/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf")
	if err != nil {
		t.Skip("DejaVu Sans not installed")
	}
	f, err := fonts.Parse(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	texts := []string{"office affine Tafel AV To", "ffi ffl fj Wa Ye", "ǅ ḗ x̃ ŏ̈", "Kerning: VA AV LT Ty"}
	shape := func(s string) string {
		// A fresh plan per call to NewPlan is the cached one.
		p := NewPlan(f, Options{Scripts: []string{"latn"}, Language: "en"})
		return fmt.Sprint(p.Shape(Input{Runes: []rune(s), Size: 16}))
	}
	// Reference from a separate font copy, so its plan starts empty too.
	ref, _ := fonts.Parse(data, 0)
	want := map[string]string{}
	for _, s := range texts {
		p := NewPlan(ref, Options{Scripts: []string{"latn"}, Language: "en"})
		want[s] = fmt.Sprint(p.Shape(Input{Runes: []rune(s), Size: 16}))
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for k := 0; k < 20; k++ {
				s := texts[(g+k)%len(texts)]
				if got := shape(s); got != want[s] {
					t.Errorf("%q: %s, want %s", s, got, want[s])
				}
			}
		}(g)
	}
	wg.Wait()
}
