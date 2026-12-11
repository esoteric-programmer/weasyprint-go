package otl

import "strings"

// Shapers: the script-specific parts of shaping (HarfBuzz's
// hb_ot_shaper_t).

type normMode uint8

const (
	normComposedDiacritics normMode = iota
	normComposedDiacriticsNoShortCircuit
	normNone
)

type zeroMarksMode uint8

const (
	zeroMarksLate zeroMarksMode = iota
	zeroMarksEarly
	zeroMarksNone
)

type shaperDef struct {
	name             string
	collectFeatures  func(b *mapBuilder, p *Plan)
	overrideFeatures func(b *mapBuilder, p *Plan)
	dataCreate       func(p *Plan) any
	preprocessText   func(s *shaper)
	// postprocessGSUB runs after the substitutions (HarfBuzz runs its
	// postprocess_glyphs after positioning; the shapers ported here
	// only use it for glyph changes).
	postprocessGSUB  func(s *shaper)
	decompose        func(s *shaper, ab rune) (a, b rune, ok bool)
	compose          func(s *shaper, a, b rune) (rune, bool)
	setupMasks       func(s *shaper)
	norm             normMode
	zeroMarks        zeroMarksMode
	fallbackPosition bool
}

var defaultShaper = shaperDef{name: "default", fallbackPosition: true}

var arabicShaper = shaperDef{
	name: "arabic",
	collectFeatures: func(b *mapBuilder, p *Plan) {
		b.enableFeature("stch", fNone)
		b.addGSUBPause(nil)
		b.enableFeature("ccmp", fManualZWJ)
		b.enableFeature("locl", fManualZWJ)
		b.addGSUBPause(nil)
		for _, tag := range []string{"isol", "fina", "fin2", "fin3", "medi", "med2", "init"} {
			flags := fManualZWJ
			if p.script == "Arab" && tag != "fin2" && tag != "fin3" && tag != "med2" {
				flags |= fHasFallback
			}
			b.addFeature(tag, flags, 1)
			b.addGSUBPause(nil)
		}
		b.addGSUBPause(nil)
		b.enableFeature("rlig", fManualZWJ|fHasFallback)
		if p.script == "Arab" {
			b.addGSUBPause(nil)
		}
		b.enableFeature("calt", fManualZWJ)
		if !b.hasFeature("rclt") {
			b.addGSUBPause(nil)
			b.enableFeature("rclt", fManualZWJ)
		}
		b.enableFeature("liga", fManualZWJ)
		b.enableFeature("clig", fManualZWJ)
		b.enableFeature("mset", fManualZWJ)
	},
	fallbackPosition: true,
}

// categorize chooses the shaper of a plan (hb_ot_shaper_categorize).
func categorize(p *Plan, o Options) *shaperDef {
	chosen := p.chosenScript[0]
	dflt := chosen == "DFLT" || chosen == "latn"
	switch o.Script {
	case "Arab":
		return &arabicShaper
	case "Syrc":
		if chosen != "DFLT" {
			return &arabicShaper
		}
		return &defaultShaper
	case "Thai", "Laoo":
		return &thaiShaper
	case "Beng", "Deva", "Gujr", "Guru", "Knda", "Mlym", "Orya", "Taml", "Telu":
		if dflt {
			return &defaultShaper
		}
		if len(chosen) == 4 && chosen[3] == '3' {
			return &useShaper
		}
		return &indicShaper
	case "Khmr":
		return &khmerShaper
	case "Mymr":
		if dflt || chosen == "mymr" {
			return &defaultShaper
		}
		return &myanmarShaper
	}
	if useScripts[o.Script] {
		if dflt {
			return &defaultShaper
		}
		return &useShaper
	}
	if o.Arabic {
		return &arabicShaper
	}
	return &defaultShaper
}

// useScripts are the scripts of the Universal Shaping Engine (ISO 15924).
var useScripts = map[string]bool{}

func init() {
	for _, s := range []string{
		"Tibt", "Mong", "Sinh", "Buhd", "Hano", "Tglg", "Tagb", "Limb", "Tale", "Bugi", "Khar",
		"Sylo", "Tfng", "Bali", "Nkoo", "Phag", "Cham", "Kali", "Lepc", "Rjng", "Saur", "Sund",
		"Egyp", "Java", "Kthi", "Mtei", "Lana", "Tavt", "Batk", "Brah", "Mand", "Cakm", "Plrd",
		"Shrd", "Takr", "Dupl", "Gran", "Khoj", "Sind", "Mahj", "Mani", "Modi", "Hmng", "Phlp",
		"Sidd", "Tirh", "Ahom", "Mult", "Adlm", "Bhks", "Marc", "Newa", "Gonm", "Soyo", "Zanb",
		"Dogr", "Gong", "Rohg", "Maka", "Medf", "Sogo", "Sogd", "Elym", "Nand", "Hmnp", "Wcho",
		"Chrs", "Diak", "Kits", "Yezi", "Cpmn", "Ougr", "Tnsa", "Toto", "Vith", "Kawi", "Nagm",
	} {
		useScripts[s] = true
	}
}

// ScriptTags returns the OpenType script tags of a script (ISO 15924
// code), in HarfBuzz's order of preference (hb_ot_all_tags_from_script).
func ScriptTags(iso string) []string {
	switch iso {
	case "Deva", "Beng", "Guru", "Gujr", "Orya", "Taml", "Telu", "Knda", "Mlym":
		nt := map[string]string{"Deva": "dev2", "Beng": "bng2", "Guru": "gur2", "Gujr": "gjr2",
			"Orya": "ory2", "Taml": "tml2", "Telu": "tel2", "Knda": "knd2", "Mlym": "mlm2"}[iso]
		return []string{nt[:3] + "3", nt, strings.ToLower(iso)}
	case "Mymr":
		return []string{"mym2", "mymr"}
	case "Hira", "Kana":
		return []string{"kana"}
	case "Laoo":
		return []string{"lao "}
	case "Nkoo":
		return []string{"nko "}
	case "Vaii":
		return []string{"vai "}
	case "Yiii":
		return []string{"yi  "}
	case "":
		return []string{"DFLT"}
	}
	return []string{strings.ToLower(iso)}
}
