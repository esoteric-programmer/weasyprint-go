package otl

// The Indic shaper (Devanagari, Bengali, Gurmukhi, Gujarati, Oriya, Tamil,
// Telugu, Kannada, Malayalam), ported from HarfBuzz 8.3
// (hb-ot-shaper-indic.cc, Old MIT license, see LICENSE.harfbuzz).

// Visual positions in a syllable, from left to right.
const (
	posStart = iota
	posRaToBecomeReph
	posPreM
	posPreC
	posBaseC
	posAfterMain
	posAboveC
	posBeforeSub
	posBelowC
	posAfterSub
	posBeforePost
	posPostC
	posAfterPost
	posSMVD
	posEnd
)

const (
	rephModeImplicit = iota // Ra,H
	rephModeExplicit        // Ra,H,ZWJ
	rephModeLogRepha        // encoded repha
)

const (
	blwfModePreAndPost = iota
	blwfModePostOnly
)

type indicConfig struct {
	script     string
	hasOldSpec bool
	virama     rune
	rephPos    uint8
	rephMode   uint8
	blwfMode   uint8
}

var indicConfigs = []indicConfig{
	{"", false, 0, posBeforePost, rephModeImplicit, blwfModePreAndPost},
	{"Deva", true, 0x094d, posBeforePost, rephModeImplicit, blwfModePreAndPost},
	{"Beng", true, 0x09cd, posAfterSub, rephModeImplicit, blwfModePreAndPost},
	{"Guru", true, 0x0a4d, posBeforeSub, rephModeImplicit, blwfModePreAndPost},
	{"Gujr", true, 0x0acd, posBeforePost, rephModeImplicit, blwfModePreAndPost},
	{"Orya", true, 0x0b4d, posAfterMain, rephModeImplicit, blwfModePreAndPost},
	{"Taml", true, 0x0bcd, posAfterPost, rephModeImplicit, blwfModePreAndPost},
	{"Telu", true, 0x0c4d, posAfterPost, rephModeExplicit, blwfModePostOnly},
	{"Knda", true, 0x0ccd, posAfterPost, rephModeImplicit, blwfModePostOnly},
	{"Mlym", true, 0x0d4d, posAfterMain, rephModeLogRepha, blwfModePreAndPost},
}

var indicBasicFeatures = []struct {
	tag   string
	flags featureFlags
}{
	{"nukt", fGlobalManualJoiners | fPerSyllable},
	{"akhn", fGlobalManualJoiners | fPerSyllable},
	{"rphf", fManualJoiners | fPerSyllable},
	{"rkrf", fGlobalManualJoiners | fPerSyllable},
	{"pref", fManualJoiners | fPerSyllable},
	{"blwf", fManualJoiners | fPerSyllable},
	{"abvf", fManualJoiners | fPerSyllable},
	{"half", fManualJoiners | fPerSyllable},
	{"pstf", fManualJoiners | fPerSyllable},
	{"vatu", fGlobalManualJoiners | fPerSyllable},
	{"cjct", fGlobalManualJoiners | fPerSyllable},
}

var indicOtherFeatures = []struct {
	tag   string
	flags featureFlags
}{
	{"init", fManualJoiners | fPerSyllable},
	{"pres", fGlobalManualJoiners | fPerSyllable},
	{"abvs", fGlobalManualJoiners | fPerSyllable},
	{"blws", fGlobalManualJoiners | fPerSyllable},
	{"psts", fGlobalManualJoiners | fPerSyllable},
	{"haln", fGlobalManualJoiners | fPerSyllable},
}

type indicPlan struct {
	config                       *indicConfig
	oldSpec                      bool
	zeroContext                  bool
	rphf, pref, blwf, pstf, vatu []lookupRef
	maskRphf, maskPref, maskBlwf uint32
	maskAbvf, maskHalf, maskPstf uint32
	maskInit                     uint32
}

const (
	consonantFlagsIndic = 1<<indicCatC | 1<<indicCatCS | 1<<indicCatRa | 1<<indicCatCM | 1<<indicCatV |
		1<<indicCatPLACEHOLDER | 1<<indicCatDOTTEDCIRCLE
	joinerFlags = 1<<indicCatZWJ | 1<<indicCatZWNJ
)

func isOneOf(g *Glyph, flags uint64) bool {
	if g.ligated {
		return false
	}
	return flag(g.shCat)&flags != 0
}

func isConsonantIndic(g *Glyph) bool { return isOneOf(g, consonantFlagsIndic) }
func isJoiner(g *Glyph) bool         { return isOneOf(g, joinerFlags) }
func isHalant(g *Glyph) bool         { return isOneOf(g, flag(indicCatH)) }

var indicShaper = shaperDef{
	name: "indic",
	collectFeatures: func(b *mapBuilder, p *Plan) {
		b.addGSUBPause(setupSyllablesIndic)
		b.enableFeature("locl", fPerSyllable)
		b.enableFeature("ccmp", fPerSyllable)
		b.addGSUBPause(initialReorderingIndic)
		for _, f := range indicBasicFeatures {
			b.addFeature(f.tag, f.flags, 1)
			b.addGSUBPause(nil)
		}
		b.addGSUBPause(finalReorderingIndic)
		for _, f := range indicOtherFeatures {
			b.addFeature(f.tag, f.flags, 1)
		}
	},
	overrideFeatures: func(b *mapBuilder, p *Plan) {
		b.disableFeature("liga")
		b.addGSUBPause(nil)
	},
	dataCreate: func(p *Plan) any {
		ip := &indicPlan{config: &indicConfigs[0]}
		for i := 1; i < len(indicConfigs); i++ {
			if indicConfigs[i].script == p.script {
				ip.config = &indicConfigs[i]
				break
			}
		}
		cs := p.chosenScript[0]
		ip.oldSpec = ip.config.hasOldSpec && (len(cs) < 4 || cs[3] != '2')
		ip.zeroContext = !ip.oldSpec && p.script != "Mlym"
		ip.rphf = p.stageLookups("rphf")
		ip.pref = p.stageLookups("pref")
		ip.blwf = p.stageLookups("blwf")
		ip.pstf = p.stageLookups("pstf")
		ip.vatu = p.stageLookups("vatu")
		ip.maskRphf = p.mask1("rphf")
		ip.maskPref = p.mask1("pref")
		ip.maskBlwf = p.mask1("blwf")
		ip.maskAbvf = p.mask1("abvf")
		ip.maskHalf = p.mask1("half")
		ip.maskPstf = p.mask1("pstf")
		ip.maskInit = p.mask1("init")
		return ip
	},
	preprocessText: func(s *shaper) { s.vowelConstraintsPreprocess() },
	decompose: func(s *shaper, ab rune) (rune, rune, bool) {
		switch ab {
		case 0x0931, 0x09dc, 0x09dd, 0x0b94:
			return 0, 0, false
		}
		return unormDecompose(ab)
	},
	compose: func(s *shaper, a, b rune) (rune, bool) {
		if isUnicodeMark(a) {
			return 0, false
		}
		if a == 0x09af && b == 0x09bc {
			return 0x09df, true
		}
		return unormCompose(a, b)
	},
	setupMasks: func(s *shaper) {
		for i := range s.buf {
			setIndicProperties(&s.buf[i])
		}
	},
	norm:      normComposedDiacriticsNoShortCircuit,
	zeroMarks: zeroMarksNone,
}

func setIndicProperties(g *Glyph) {
	t := indicCategories(g.cp)
	g.shCat = uint8(t)
	g.shPos = uint8(t >> 8)
}

func setupSyllablesIndic(s *shaper) {
	s.brokenSyllable = s.findSyllables(indicMachine)
}

func (s *shaper) indicPlan() *indicPlan { return s.shaperData.(*indicPlan) }

func (s *shaper) consonantPositionFromFace(ip *indicPlan, consonant, virama uint16) uint8 {
	glyphs := []uint16{virama, consonant, virama}
	ws := func(l []lookupRef, g []uint16) bool { return s.wouldSubstitute(l, g, ip.zeroContext) }
	if ws(ip.blwf, glyphs[:2]) || ws(ip.blwf, glyphs[1:]) || ws(ip.vatu, glyphs[:2]) || ws(ip.vatu, glyphs[1:]) {
		return posBelowC
	}
	if ws(ip.pstf, glyphs[:2]) || ws(ip.pstf, glyphs[1:]) {
		return posPostC
	}
	if ws(ip.pref, glyphs[:2]) || ws(ip.pref, glyphs[1:]) {
		return posPostC
	}
	return posBaseC
}

func initialReorderingIndic(s *shaper) {
	ip := s.indicPlan()
	if ip.config.virama != 0 {
		if virama := s.font.GlyphIndex(ip.config.virama); virama != 0 {
			for i := range s.buf {
				if s.buf[i].shPos == posBaseC {
					s.buf[i].shPos = s.consonantPositionFromFace(ip, s.buf[i].ID, virama)
				}
			}
		}
	}
	if s.brokenSyllable {
		s.insertDottedCircles(indicBrokenCluster, indicCatDOTTEDCIRCLE, indicCatRepha, posEnd)
	}
	s.forEachSyllable(func(start, end int) int {
		switch s.buf[start].syllable & 0x0f {
		case indicVowelSyllable, indicConsonantSyllable, indicBrokenCluster, indicStandaloneCluster:
			s.initialReorderingConsonantSyllable(ip, start, end)
		}
		return end
	})
}

func (s *shaper) initialReorderingConsonantSyllable(ip *indicPlan, start, end int) {
	info := s.buf
	// For compatibility with legacy usage in Kannada, Ra+H+ZWJ must behave
	// like Ra+ZWJ+H.
	if s.script == "Knda" && start+3 <= end && isOneOf(&info[start], flag(indicCatRa)) &&
		isOneOf(&info[start+1], flag(indicCatH)) && isOneOf(&info[start+2], flag(indicCatZWJ)) {
		s.mergeClusters(start+1, start+3)
		info[start+1], info[start+2] = info[start+2], info[start+1]
	}

	// 1. Find the base consonant.
	base := end
	hasReph := false
	{
		limit := start
		if ip.maskRphf != 0 && start+3 <= end &&
			((ip.config.rephMode == rephModeImplicit && !isJoiner(&info[start+2])) ||
				(ip.config.rephMode == rephModeExplicit && info[start+2].shCat == indicCatZWJ)) {
			glyphs := []uint16{info[start].ID, info[start+1].ID, 0}
			if ip.config.rephMode == rephModeExplicit {
				glyphs[2] = info[start+2].ID
			}
			if s.wouldSubstitute(ip.rphf, glyphs[:2], ip.zeroContext) ||
				(ip.config.rephMode == rephModeExplicit && s.wouldSubstitute(ip.rphf, glyphs, ip.zeroContext)) {
				limit += 2
				for limit < end && isJoiner(&info[limit]) {
					limit++
				}
				base = start
				hasReph = true
			}
		} else if ip.config.rephMode == rephModeLogRepha && info[start].shCat == indicCatRepha {
			limit++
			for limit < end && isJoiner(&info[limit]) {
				limit++
			}
			base = start
			hasReph = true
		}
		i := end
		seenBelow := false
		for {
			i--
			if isConsonantIndic(&info[i]) {
				if info[i].shPos != posBelowC && (info[i].shPos != posPostC || seenBelow) {
					base = i
					break
				}
				if info[i].shPos == posBelowC {
					seenBelow = true
				}
				base = i
			} else if start < i && info[i].shCat == indicCatZWJ && info[i-1].shCat == indicCatH {
				break
			}
			if i <= limit {
				break
			}
		}
		if hasReph && base == start && limit-base <= 2 {
			hasReph = false
		}
	}

	// Reorder characters.
	for i := start; i < base; i++ {
		info[i].shPos = min(posPreC, info[i].shPos)
	}
	if base < end {
		info[base].shPos = posBaseC
	}
	if hasReph {
		info[start].shPos = posRaToBecomeReph
	}
	// For old-style Indic script tags, move the first post-base Halant after
	// the last consonant.
	if ip.oldSpec {
		disallowDoubleHalants := s.script == "Knda"
		for i := base + 1; i < end; i++ {
			if info[i].shCat == indicCatH {
				j := end - 1
				for ; j > i; j-- {
					if isConsonantIndic(&info[j]) || (disallowDoubleHalants && info[j].shCat == indicCatH) {
						break
					}
				}
				if info[j].shCat != indicCatH && j > i {
					s.moveGlyph(i, j)
				}
				break
			}
		}
	}
	// Attach misc marks to the previous character to move with them.
	{
		lastPos := uint8(posStart)
		for i := start; i < end; i++ {
			if flag(info[i].shCat)&(joinerFlags|flag(indicCatN)|flag(indicCatRS)|flag(indicCatCM)|flag(indicCatH)) != 0 {
				info[i].shPos = lastPos
				if info[i].shCat == indicCatH && info[i].shPos == posPreM {
					// Uniscribe doesn't move the Halant with Left Matra.
					for j := i; j > start; j-- {
						if info[j-1].shPos != posPreM {
							info[i].shPos = info[j-1].shPos
							break
						}
					}
				}
			} else if info[i].shPos != posSMVD {
				if info[i].shCat == indicCatMPst && i > start && info[i-1].shCat == indicCatSM {
					info[i-1].shPos = info[i].shPos
				}
				lastPos = info[i].shPos
			}
		}
	}
	// For post-base consonants let them own anything before them since the
	// last consonant or matra.
	{
		last := base
		for i := base + 1; i < end; i++ {
			if isConsonantIndic(&info[i]) {
				for j := last + 1; j < i; j++ {
					if info[j].shPos < posSMVD {
						info[j].shPos = info[i].shPos
					}
				}
				last = i
			} else if flag(info[i].shCat)&(flag(indicCatM)|flag(indicCatMPst)) != 0 {
				last = i
			}
		}
	}
	{
		// Use syllable for sort accounting temporarily.
		syllable := info[start].syllable
		for i := start; i < end; i++ {
			info[i].syllable = uint8(i - start)
		}
		s.stableSortByPos(start, end)
		// Find base again; also flip left-matra sequences.
		firstLeftMatra, lastLeftMatra := end, end
		base = end
		for i := start; i < end; i++ {
			if info[i].shPos == posBaseC {
				base = i
				break
			} else if info[i].shPos == posPreM {
				if firstLeftMatra == end {
					firstLeftMatra = i
				}
				lastLeftMatra = i
			}
		}
		if firstLeftMatra < lastLeftMatra {
			s.reverseRange(firstLeftMatra, lastLeftMatra+1)
			i := firstLeftMatra
			for j := i; j <= lastLeftMatra; j++ {
				if flag(info[j].shCat)&(flag(indicCatM)|flag(indicCatMPst)) != 0 {
					s.reverseRange(i, j+1)
					i = j + 1
				}
			}
		}
		if ip.oldSpec || end-start > 127 {
			s.mergeClusters(base, end)
		} else {
			for i := base; i < end; i++ {
				if info[i].syllable != 255 {
					mn, mx := i, i
					j := start + int(info[i].syllable)
					for j != i {
						mn = min(mn, j)
						mx = max(mx, j)
						next := start + int(info[j].syllable)
						info[j].syllable = 255
						j = next
					}
					s.mergeClusters(max(base, mn), mx+1)
				}
			}
		}
		for i := start; i < end; i++ {
			info[i].syllable = syllable
		}
	}

	// Setup masks.
	for i := start; i < end && info[i].shPos == posRaToBecomeReph; i++ {
		info[i].mask |= ip.maskRphf
	}
	mask := ip.maskHalf
	if !ip.oldSpec && ip.config.blwfMode == blwfModePreAndPost {
		mask |= ip.maskBlwf
	}
	for i := start; i < base; i++ {
		info[i].mask |= mask
	}
	mask = ip.maskBlwf | ip.maskAbvf | ip.maskPstf
	for i := base + 1; i < end; i++ {
		info[i].mask |= mask
	}
	if ip.oldSpec && s.script == "Deva" {
		// Old-spec eye-lash Ra.
		for i := start; i+1 < base; i++ {
			if info[i].shCat == indicCatRa && info[i+1].shCat == indicCatH &&
				(i+2 == base || info[i+2].shCat != indicCatZWJ) {
				info[i].mask |= ip.maskBlwf
				info[i+1].mask |= ip.maskBlwf
			}
		}
	}
	const prefLen = 2
	if ip.maskPref != 0 && base+prefLen < end {
		// Find a Halant,Ra sequence and mark it for pre-base-reordering.
		for i := base + 1; i+prefLen-1 < end; i++ {
			glyphs := []uint16{info[i].ID, info[i+1].ID}
			if s.wouldSubstitute(ip.pref, glyphs, ip.zeroContext) {
				for j := 0; j < prefLen; j++ {
					info[i].mask |= ip.maskPref
					i++
				}
				break
			}
		}
	}
	// Apply ZWJ/ZWNJ effects.
	for i := start + 1; i < end; i++ {
		if isJoiner(&info[i]) {
			nonJoiner := info[i].shCat == indicCatZWNJ
			j := i
			for {
				j--
				// A ZWNJ disables HALF.
				if nonJoiner {
					info[j].mask &^= ip.maskHalf
				}
				if j <= start || isConsonantIndic(&info[j]) {
					break
				}
			}
		}
	}
}

// stableSortByPos sorts [start, end) by shaper position.
func (s *shaper) stableSortByPos(start, end int) {
	seg := s.buf[start:end]
	for i := 1; i < len(seg); i++ {
		for j := i; j > 0 && seg[j].shPos < seg[j-1].shPos; j-- {
			seg[j], seg[j-1] = seg[j-1], seg[j]
		}
	}
}

func finalReorderingIndic(s *shaper) {
	if len(s.buf) == 0 {
		return
	}
	ip := s.indicPlan()
	s.forEachSyllable(func(start, end int) int {
		s.finalReorderingSyllableIndic(ip, start, end)
		return end
	})
}

func (s *shaper) finalReorderingSyllableIndic(ip *indicPlan, start, end int) {
	info := s.buf
	// Recover the halant category of ligated and multiplied viramas.
	if ip.config.virama != 0 {
		if virama := s.font.GlyphIndex(ip.config.virama); virama != 0 {
			for i := start; i < end; i++ {
				if info[i].ID == virama && info[i].ligated && info[i].multiplied {
					info[i].shCat = indicCatH
					info[i].ligated, info[i].multiplied = false, false
				}
			}
		}
	}

	tryPref := ip.maskPref != 0
	// Find the base again.
	base := start
	for ; base < end; base++ {
		if info[base].shPos >= posBaseC {
			if tryPref && base+1 < end {
				for i := base + 1; i < end; i++ {
					if info[i].mask&ip.maskPref != 0 {
						if !(info[i].substituted && info[i].ligated && !info[i].multiplied) {
							// A pref candidate that didn't form.
							base = i
							for base < end && isHalant(&info[base]) {
								base++
							}
							if base < end {
								info[base].shPos = posBaseC
							}
							tryPref = false
						}
						break
					}
				}
				if base == end {
					break
				}
			}
			// For Malayalam, skip over unformed below- (but NOT post-) forms.
			if s.script == "Mlym" {
				for i := base + 1; i < end; i++ {
					for i < end && isJoiner(&info[i]) {
						i++
					}
					if i == end || !isHalant(&info[i]) {
						break
					}
					i++
					for i < end && isJoiner(&info[i]) {
						i++
					}
					if i < end && isConsonantIndic(&info[i]) && info[i].shPos == posBelowC {
						base = i
						info[base].shPos = posBaseC
					}
				}
			}
			if start < base && info[base].shPos > posBaseC {
				base--
			}
			break
		}
	}
	if base == end && start < base && isOneOf(&info[base-1], flag(indicCatZWJ)) {
		base--
	}
	if base < end {
		for start < base && isOneOf(&info[base], flag(indicCatN)|flag(indicCatH)) {
			base--
		}
	}

	// Reorder matras.
	if start+1 < end && start < base {
		newPos := base - 1
		if base == end {
			newPos = base - 2
		}
		if s.script != "Mlym" && s.script != "Taml" {
		search:
			for newPos > start && !isOneOf(&info[newPos], flag(indicCatM)|flag(indicCatMPst)|flag(indicCatH)) {
				newPos--
			}
			if isHalant(&info[newPos]) && info[newPos].shPos != posPreM {
				if newPos+1 < end && info[newPos+1].shCat == indicCatZWJ && newPos > start {
					newPos--
					goto search
				}
			} else {
				newPos = start
			}
		}
		if start < newPos && info[newPos].shPos != posPreM {
			for i := newPos; i > start; i-- {
				if info[i-1].shPos == posPreM {
					oldPos := i - 1
					if oldPos < base && base <= newPos {
						base--
					}
					s.moveGlyph(oldPos, newPos)
					s.mergeClusters(newPos, min(end, base+1))
					newPos--
				}
			}
		} else {
			for i := start; i < base; i++ {
				if info[i].shPos == posPreM {
					s.mergeClusters(i, min(end, base+1))
					break
				}
			}
		}
	}

	// Reorder reph.
	if start+1 < end && info[start].shPos == posRaToBecomeReph &&
		((info[start].shCat == indicCatRepha) != (info[start].ligated && !info[start].multiplied)) {
		var newRephPos int
		rephPos := ip.config.rephPos
		step2 := func() bool {
			newRephPos = start + 1
			for newRephPos < base && !isHalant(&info[newRephPos]) {
				newRephPos++
			}
			if newRephPos < base && isHalant(&info[newRephPos]) {
				if newRephPos+1 < base && isJoiner(&info[newRephPos+1]) {
					newRephPos++
				}
				return true
			}
			return false
		}
		found := false
		if rephPos != posAfterPost {
			found = step2()
			if !found && rephPos == posAfterMain {
				newRephPos = base
				for newRephPos+1 < end && info[newRephPos+1].shPos <= posAfterMain {
					newRephPos++
				}
				found = newRephPos < end
			}
			if !found && rephPos == posAfterSub {
				newRephPos = base
				for newRephPos+1 < end &&
					flag(info[newRephPos+1].shPos)&(flag(posPostC)|flag(posAfterPost)|flag(posSMVD)) == 0 {
					newRephPos++
				}
				found = newRephPos < end
			}
		}
		if !found {
			found = step2()
		}
		if !found {
			newRephPos = end - 1
			for newRephPos > start && info[newRephPos].shPos == posSMVD {
				newRephPos--
			}
			if isHalant(&info[newRephPos]) {
				for i := base + 1; i < newRephPos; i++ {
					if flag(info[i].shCat)&(flag(indicCatM)|flag(indicCatMPst)) != 0 {
						newRephPos--
					}
				}
			}
		}
		s.mergeClusters(start, newRephPos+1)
		s.moveGlyph(start, newRephPos)
		if start < base && base <= newRephPos {
			base--
		}
	}

	// Reorder pre-base-reordering consonants.
	if tryPref && base+1 < end {
		for i := base + 1; i < end; i++ {
			if info[i].mask&ip.maskPref != 0 {
				if info[i].ligated && !info[i].multiplied {
					newPos := base
					if s.script != "Mlym" && s.script != "Taml" {
						for newPos > start && !isOneOf(&info[newPos-1], flag(indicCatM)|flag(indicCatMPst)|flag(indicCatH)) {
							newPos--
						}
					}
					if newPos > start && isHalant(&info[newPos-1]) {
						if newPos < end && isJoiner(&info[newPos]) {
							newPos++
						}
					}
					oldPos := i
					s.mergeClusters(newPos, oldPos+1)
					s.moveGlyph(oldPos, newPos)
					if newPos <= base && base < oldPos {
						base++
					}
				}
				break
			}
		}
	}

	// Apply init to the Left Matra if it's a word start.
	if info[start].shPos == posPreM {
		if start == 0 || !info[start-1].letterOrMark {
			info[start].mask |= ip.maskInit
		}
	}
}
