package weasyprint

import (
	"math"
	"strings"
	"testing"

	"github.com/esoteric-programmer/weasyprint-go/internal/layout"
	"github.com/esoteric-programmer/weasyprint-go/internal/text"
)

// lineWidths returns, per paragraph, the widths of its lines and the
// available width.
func lineWidths(d *Document) (lines [][]float64, avail []float64) {
	for _, p := range d.pages {
		p.Box.Descendants(func(b *layout.Box) {
			if b.Kind != layout.KBlock || len(b.Children) == 0 || b.Children[0].Kind != layout.KLine {
				return
			}
			var ws []float64
			for _, l := range b.Children {
				if l.Kind == layout.KLine {
					ws = append(ws, l.W)
				}
			}
			lines = append(lines, ws)
			avail = append(avail, b.W)
		})
	}
	return
}

func TestTextWrapPretty(t *testing.T) {
	txt := strings.Repeat("Die Donaudampfschifffahrtsgesellschaft beantragte beim Bundesverfassungsgericht eine Überprüfung der Rechtschreibreform, weil die Silbentrennung uneinheitlich war. ", 3)
	for _, width := range []string{"40mm", "70mm", "100mm"} {
		for _, align := range []string{"justify", "left"} {
			src := `<style>p{font:11pt serif;hyphens:auto;width:` + width + `;text-align:` + align + `}</style>` +
				`<p lang=de>` + txt + `</p><p lang=de style="text-wrap-style:pretty">` + txt + `</p>`
			doc, _ := render(t, src, nil)
			lines, avail := lineWidths(doc)
			if len(lines) < 2 {
				t.Fatalf("got %d paragraphs", len(lines))
			}
			lines, avail = lines[len(lines)-2:], avail[len(avail)-2:]
			for k, ws := range lines {
				for _, w := range ws {
					if w > avail[k]+0.5 {
						t.Errorf("%s %s paragraph %d: line of %.1f in %.1f", width, align, k, w, avail[k])
					}
				}
			}
			if len(lines[1]) > len(lines[0])+1 {
				t.Errorf("%s %s: pretty uses %d lines, greedy %d", width, align, len(lines[1]), len(lines[0]))
			}
		}
	}
}

func TestTextWrapBalance(t *testing.T) {
	doc, _ := render(t, `<h1 style="width:300px;font:20px serif;text-wrap:balance">A rather long heading that wraps onto a second line</h1>`, nil)
	lines, _ := lineWidths(doc)
	ws := lines[len(lines)-1]
	if len(ws) != 2 {
		t.Fatalf("lines %v", lines)
	}
	if d := ws[0] - ws[1]; d > 40 || d < -40 {
		t.Errorf("unbalanced lines %v", ws)
	}
}

func TestTextWrapMode(t *testing.T) {
	doc, _ := render(t, `<p style="width:100px;text-wrap-mode:nowrap">one two three four five six</p>`, nil)
	lines, _ := lineWidths(doc)
	if ws := lines[len(lines)-1]; len(ws) != 1 {
		t.Fatalf("nowrap: lines %v", lines)
	}
}

func TestHyphenationRules(t *testing.T) {
	src := `<style>p{width:30px;hyphens:auto;font:16px serif}</style><p lang=de>Silbentrennung</p>`
	count := func(opts *Options) int {
		doc, _ := render(t, src, opts)
		lines, _ := lineWidths(doc)
		return len(lines[len(lines)-1])
	}
	if n := count(nil); n < 2 {
		t.Fatalf("built-in: %d lines", n)
	}
	if n := count(&Options{HyphenationRules: []HyphenationRules{{Lang: "de", Exceptions: []byte("Silbentrennung")}}}); n != 1 {
		t.Errorf("exception: %d lines", n)
	}
}

func TestHyphenateWord(t *testing.T) {
	r, err := HyphenateWord("Silbentrennung", "de", nil)
	if err != nil || r.Hyphenated != "Sil-ben-tren-nung" || len(r.Positions) != 3 || r.Positions[0] != 3 ||
		r.Dictionary == "" || r.Left != 2 {
		t.Errorf("de: %+v %v", r, err)
	}
	// Parts between non-letters are hyphenated separately.
	r, _ = HyphenateWord("e-mail-Adresse", "de", nil)
	if len(r.Positions) != 1 || r.Positions[0] != 12 {
		t.Errorf("e-mail-Adresse: %+v", r)
	}
	// User exceptions.
	r, err = HyphenateWord("Weasyprint", "en", &Options{HyphenationRules: []HyphenationRules{{Lang: "en", Exceptions: []byte("weasy-print")}}})
	if err != nil || r.Hyphenated != "Weasy-print" || len(r.Exceptions) != 1 || !strings.HasSuffix(r.Dictionary, "+ user rules") {
		t.Errorf("exception: %+v %v", r, err)
	}
	// No patterns.
	r, _ = HyphenateWord("word", "xx", nil)
	if r.Dictionary != "" || len(r.Positions) != 0 || r.Hyphenated != "word" {
		t.Errorf("xx: %+v", r)
	}
}

func TestHyphenationRuleLayers(t *testing.T) {
	// A program's list, the user's global configuration and the
	// document's configuration, in that order: later lists win.
	opts := &Options{HyphenationRules: []HyphenationRules{
		{Lang: "en", Exceptions: []byte("weasy-print ta-ble")},
		{Lang: "en", Exceptions: []byte("weasyp-rint")},
		{Lang: "en-GB", Exceptions: []byte("weas-yprint")},
	}}
	for _, c := range [][3]string{{"Weasyprint", "en", "Weasyp-rint"}, {"Weasyprint", "en-GB", "Weas-yprint"},
		{"table", "en-GB", "ta-ble"}, {"hyphenation", "en", "hy-phen-ation"}} {
		r, err := HyphenateWord(c[0], c[1], opts)
		if err != nil || r.Hyphenated != c[2] {
			t.Errorf("%s (%s): %+v %v, want %s", c[0], c[1], r, err, c[2])
		}
	}
}

// lineTexts returns the text of each line of the paragraphs, with the
// hyphens added at breaks.
func lineTexts(d *Document) [][]string {
	var out [][]string
	for _, p := range d.pages {
		p.Box.Descendants(func(b *layout.Box) {
			if b.Kind != layout.KBlock || len(b.Children) == 0 || b.Children[0].Kind != layout.KLine {
				return
			}
			var lines []string
			for _, l := range b.Children {
				var s strings.Builder
				l.Descendants(func(t *layout.Box) {
					if t.Kind == layout.KText {
						s.WriteString(t.AllText() + t.Hyphen)
					}
				})
				lines = append(lines, strings.TrimSpace(s.String()))
			}
			out = append(out, lines)
		})
	}
	return out
}

// With word-break: break-all (and overflow-wrap: anywhere), lines break
// between letters only when no space or hyphenation point fits, like in
// WeasyPrint, with greedy and pretty wrapping.
func TestBreakAllPrefersGoodBreaks(t *testing.T) {
	txt := "The international representatives discussed extraordinary circumstances regarding incomprehensibilities and the reorganization."
	long := "a " + strings.Repeat("x", 40) + " yy zz"
	for _, style := range []string{"word-break:break-all", "overflow-wrap:anywhere"} {
		for _, wrap := range []string{"auto", "pretty"} {
			src := `<html lang=en><style>p{width:150px;font:12px 'DejaVu Sans';text-align:justify;hyphens:auto;` +
				style + `;text-wrap-style:` + wrap + `}</style><p>` + txt + `</p><p>` + long + `</p>`
			doc, _ := render(t, src, nil)
			paras := lineTexts(doc)
			if len(paras) != 2 {
				t.Fatalf("%d paragraphs", len(paras))
			}
			words := map[string]bool{}
			for _, w := range strings.Fields(strings.TrimSuffix(txt, ".")) {
				words[w] = true
			}
			for _, l := range paras[0][:len(paras[0])-1] {
				f := strings.Fields(l)
				lastWord := f[len(f)-1]
				if !strings.HasSuffix(lastWord, "‐") && !words[lastWord] {
					t.Errorf("%s %s: line %q ends inside a word without a hyphen", style, wrap, l)
				}
			}
			// The long word is broken between letters, but only it.
			ls := paras[1]
			if len(ls) < 3 || ls[0] != "a" || !strings.HasSuffix(ls[len(ls)-1], "yy zz") {
				t.Errorf("%s %s: long word lines %q", style, wrap, ls)
			}
		}
	}
}

// Preserved spaces of pre-wrap text hang at the end of lines: a line of
// spaces is kept, and they do not move right-aligned text.
func TestPreWrapHangingSpaces(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0} div{font:20px monospace;white-space:pre-wrap}</style>
<div id=a style="width:24px"> XX</div>
<div id=b style="width:36px;text-align:right">XX  X</div>`, nil)
	paras := lineTexts(doc)
	if len(paras) < 2 {
		t.Fatalf("paragraphs %q", paras)
	}
	if a := paras[len(paras)-2]; len(a) != 2 || a[1] != "XX" {
		t.Errorf("leading space: lines %q, want a line of space then XX", a)
	}
	// The first line of b ends with hanging spaces: XX is still flush
	// right.
	var first *layout.Box
	boxesByID(doc)["b"][0].box.Children[0].Descendants(func(bx *layout.Box) {
		if bx.Kind == layout.KText && !bx.Hanging && first == nil {
			first = bx
		}
	})
	if first == nil {
		t.Fatal("no text in b")
	}
	if right := first.X + first.W; math.Abs(right-36) > 0.01 {
		t.Errorf("first line of right-aligned text ends at %v, want 36", right)
	}
}

// text-align-last: justify justifies the last line.
func TestTextAlignLastJustify(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style><p style="width:300px;text-align-last:justify">a b</p>`, nil)
	var xs []float64
	doc.pages[0].Box.Descendants(func(b *layout.Box) {
		if b.Kind == layout.KText {
			xs = append(xs, b.X+b.W)
		}
	})
	if len(xs) == 0 || xs[len(xs)-1] < 299 {
		t.Errorf("last line not justified: text ends at %v", xs)
	}
}

// overflow-wrap does not break lines that cannot wrap.
func TestOverflowWrapNowrap(t *testing.T) {
	doc, _ := render(t, `<p style="width:50px;overflow-wrap:break-word;white-space:nowrap">aaaaaaaaaaaaaaaaaaaa</p>`, nil)
	n := 0
	doc.pages[0].Box.Descendants(func(b *layout.Box) {
		if b.Kind == layout.KLine {
			n++
		}
	})
	if n != 1 {
		t.Errorf("%d lines, want 1", n)
	}
}

// hyphens: none: soft hyphens are no break opportunities.
func TestHyphensNoneSoftHyphen(t *testing.T) {
	doc, _ := render(t, `<p style="width:3em;hyphens:none">aaaa&shy;bbbb&shy;cccc</p>`, nil)
	n := 0
	doc.pages[0].Box.Descendants(func(b *layout.Box) {
		if b.Kind == layout.KLine {
			n++
		}
	})
	if n != 1 {
		t.Errorf("%d lines, want 1", n)
	}
}

// text-justify: none disables justification; line-break: loose allows
// breaks before postfixes after ideographs.
func TestTextJustifyNoneAndLooseBreaks(t *testing.T) {
	doc, _ := render(t, `<style>@page{margin:0} body{margin:0}</style><p style="width:300px;text-align-last:justify;text-justify:none">a b</p>`, nil)
	var end float64
	doc.pages[0].Box.Descendants(func(b *layout.Box) {
		if b.Kind == layout.KText {
			end = math.Max(end, b.X+b.W)
		}
	})
	if end > 100 {
		t.Errorf("text justified despite text-justify: none (ends at %v)", end)
	}
	if b := text.Breaks([]rune("文\u2103"), text.BreakOptions{Loose: true}); b[1] != text.BreakAllowed {
		t.Error("no loose break before a postfix")
	}
}
