package otl

import (
	"math/bits"
	"sort"
)

// The feature map: HarfBuzz's hb_ot_map_builder_t and hb_ot_map_t.
// Features are collected with flags and the stage (the number of pauses
// added before them); compiling them gives each feature a glyph mask
// and groups the lookups of the font by stage, each stage ending with an
// optional pause function.

type featureFlags uint16

const (
	fGlobal featureFlags = 1 << iota
	fHasFallback
	fManualZWNJ
	fManualZWJ
	fGlobalSearch
	fRandom
	fPerSyllable

	fNone                = 0
	fManualJoiners       = fManualZWNJ | fManualZWJ
	fGlobalManualJoiners = fGlobal | fManualJoiners
	fGlobalHasFallback   = fGlobal | fHasFallback
)

// pauseFunc runs between two stages of lookups.
type pauseFunc func(s *shaper)

type featureInfo struct {
	tag          string
	seq          int
	maxValue     int
	defaultValue int
	flags        featureFlags
	stage        [2]int
}

type stagePause struct {
	index int
	fn    pauseFunc
}

type mapBuilder struct {
	features []featureInfo
	stage    [2]int
	pauses   [2][]stagePause
}

func (b *mapBuilder) addFeature(tag string, flags featureFlags, value int) {
	if tag == "" {
		return
	}
	def := 0
	if flags&fGlobal != 0 {
		def = value
	}
	b.features = append(b.features, featureInfo{tag: tag, seq: len(b.features) + 1, maxValue: value,
		defaultValue: def, flags: flags, stage: b.stage})
}

func (b *mapBuilder) enableFeature(tag string, flags featureFlags) {
	b.addFeature(tag, flags|fGlobal, 1)
}

func (b *mapBuilder) disableFeature(tag string) { b.addFeature(tag, fGlobal, 0) }

func (b *mapBuilder) addGSUBPause(fn pauseFunc) {
	b.pauses[0] = append(b.pauses[0], stagePause{b.stage[0], fn})
	b.stage[0]++
}

func (b *mapBuilder) addGPOSPause(fn pauseFunc) {
	b.pauses[1] = append(b.pauses[1], stagePause{b.stage[1], fn})
	b.stage[1]++
}

func (b *mapBuilder) hasFeature(tag string) bool {
	for _, f := range b.features {
		if f.tag == tag {
			return true
		}
	}
	return false
}

// featureMap is a compiled feature.
type featureMap struct {
	tag                                  string
	stage                                [2]int
	autoZWNJ, autoZWJ, random, perSyllab bool
	shift                                uint
	mask, mask1                          uint32
	needsFallback                        bool
	found                                [2]bool
}

// lookupRef is a lookup applied in a stage.
type lookupRef struct {
	index                                  int
	mask                                   uint32
	autoZWNJ, autoZWJ, random, perSyllable bool
}

// stageMap is the lookups of a stage and the pause after them.
type stageMap struct {
	lookups []lookupRef
	pause   pauseFunc
}

const (
	globalBitShift = 31
	globalBitMask  = uint32(1) << globalBitShift
	mapMaxBits     = 8
	mapMaxValue    = 1<<mapMaxBits - 1
)

// compile allocates masks and collects the lookups of the features
// (hb_ot_map_builder_t::compile). ls are the language systems of GSUB and
// GPOS, subst their feature variation substitutions.
func (b *mapBuilder) compile(p *Plan, tables [2]*layoutTable, ls [2]int, subst [2]map[int]int) {
	p.globalMask = globalBitMask
	reqIndex := [2]int{-1, -1}
	reqTag := [2]string{}
	reqStage := [2]int{}
	for ti, t := range tables {
		if t == nil || ls[ti] == 0 {
			continue
		}
		if r := t.d.u16(ls[ti] + 2); r != 0xffff && int(r) < int(t.d.u16(t.featList)) {
			reqIndex[ti] = int(r)
			reqTag[ti] = t.d.tag(t.featList + 2 + 6*int(r))
		}
	}
	// Sort features and merge duplicates.
	fs := b.features
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].tag != fs[j].tag {
			return fs[i].tag < fs[j].tag
		}
		return fs[i].seq < fs[j].seq
	})
	if len(fs) > 0 {
		j := 0
		for i := 1; i < len(fs); i++ {
			if fs[i].tag != fs[j].tag {
				j++
				fs[j] = fs[i]
				continue
			}
			if fs[i].flags&fGlobal != 0 {
				fs[j].flags |= fGlobal
				fs[j].maxValue = fs[i].maxValue
				fs[j].defaultValue = fs[i].defaultValue
			} else {
				fs[j].flags &^= fGlobal
				fs[j].maxValue = max(fs[j].maxValue, fs[i].maxValue)
			}
			fs[j].flags |= fs[i].flags & fHasFallback
			fs[j].stage[0] = min(fs[j].stage[0], fs[i].stage[0])
			fs[j].stage[1] = min(fs[j].stage[1], fs[i].stage[1])
		}
		fs = fs[:j+1]
	}
	// Allocate bits.
	nextBit := uint(4) // after HarfBuzz's three glyph flags
	for _, info := range fs {
		var bitsNeeded uint
		if info.flags&fGlobal == 0 || info.maxValue != 1 {
			bitsNeeded = min(mapMaxBits, uint(bits.Len(uint(info.maxValue))))
		}
		if info.maxValue == 0 || nextBit+bitsNeeded >= globalBitShift {
			continue
		}
		var found [2]bool
		for ti, t := range tables {
			if reqTag[ti] == info.tag {
				reqStage[ti] = info.stage[ti]
			}
			if t != nil && t.hasFeature(ls[ti], info.tag) {
				found[ti] = true
			}
		}
		if found[0] || found[1] {
			p.found[info.tag] = true
		}
		if !found[0] && !found[1] && info.flags&fHasFallback == 0 {
			continue
		}
		m := featureMap{tag: info.tag, stage: info.stage, found: found,
			autoZWNJ: info.flags&fManualZWNJ == 0, autoZWJ: info.flags&fManualZWJ == 0,
			random: info.flags&fRandom != 0, perSyllab: info.flags&fPerSyllable != 0,
			needsFallback: !found[0] && !found[1]}
		if info.flags&fGlobal != 0 && info.maxValue == 1 {
			m.shift, m.mask = globalBitShift, globalBitMask
		} else {
			m.shift = nextBit
			m.mask = (uint32(1)<<(nextBit+bitsNeeded) - 1) &^ (uint32(1)<<nextBit - 1)
			nextBit += bitsNeeded
			p.globalMask |= uint32(info.defaultValue) << m.shift & m.mask
		}
		m.mask1 = uint32(1) << m.shift & m.mask
		p.features = append(p.features, m)
	}
	b.addGSUBPause(nil)
	b.addGPOSPause(nil)
	for ti, t := range tables {
		pi := 0
		var cur []lookupRef
		for stage := 0; stage < b.stage[ti]; stage++ {
			if t != nil && ls[ti] != 0 {
				if reqIndex[ti] >= 0 && reqStage[ti] == stage {
					for _, li := range t.featureIndexLookups(reqIndex[ti], subst[ti]) {
						cur = append(cur, lookupRef{index: li, mask: globalBitMask, autoZWNJ: true, autoZWJ: true})
					}
				}
				for _, f := range p.features {
					if f.stage[ti] != stage || !f.found[ti] {
						continue
					}
					for _, li := range t.featureLookups(ls[ti], f.tag, subst[ti]) {
						cur = append(cur, lookupRef{index: li, mask: f.mask, autoZWNJ: f.autoZWNJ,
							autoZWJ: f.autoZWJ, random: f.random, perSyllable: f.perSyllab})
					}
				}
			}
			// Sort lookups and merge duplicates.
			sort.SliceStable(cur, func(i, j int) bool { return cur[i].index < cur[j].index })
			var merged []lookupRef
			for _, r := range cur {
				if t != nil && r.index >= len(t.lookups) {
					continue
				}
				if n := len(merged); n > 0 && merged[n-1].index == r.index {
					merged[n-1].mask |= r.mask
					merged[n-1].autoZWNJ = merged[n-1].autoZWNJ && r.autoZWNJ
					merged[n-1].autoZWJ = merged[n-1].autoZWJ && r.autoZWJ
					continue
				}
				merged = append(merged, r)
			}
			cur = nil
			if pi < len(b.pauses[ti]) && b.pauses[ti][pi].index == stage {
				p.stages[ti] = append(p.stages[ti], stageMap{lookups: merged, pause: b.pauses[ti][pi].fn})
				pi++
			} else {
				cur = merged
			}
		}
	}
}

// featureIndexLookups returns the lookups of a feature index.
func (t *layoutTable) featureIndexLookups(fi int, subst map[int]int) []int {
	d := t.d
	fo := t.featList + int(d.u16(t.featList+2+6*fi+4))
	if s, ok := subst[fi]; ok {
		fo = s
	}
	n := int(d.u16(fo + 2))
	out := make([]int, n)
	for j := range out {
		out[j] = int(d.u16(fo + 4 + 2*j))
	}
	return out
}

// featureByTag returns the compiled feature with a tag.
func (p *Plan) featureByTag(tag string) *featureMap {
	i := sort.Search(len(p.features), func(i int) bool { return p.features[i].tag >= tag })
	if i < len(p.features) && p.features[i].tag == tag {
		return &p.features[i]
	}
	return nil
}

// mask returns the mask of a feature (0 if it is not in the font).
func (p *Plan) mask(tag string) uint32 {
	if f := p.featureByTag(tag); f != nil {
		return f.mask
	}
	return 0
}

// mask1 returns the mask for value 1 of a feature.
func (p *Plan) mask1(tag string) uint32 {
	if f := p.featureByTag(tag); f != nil {
		return f.mask1
	}
	return 0
}

// featureStage returns the GSUB stage of a feature.
func (p *Plan) featureStage(tag string) int {
	if f := p.featureByTag(tag); f != nil {
		return f.stage[0]
	}
	return -1
}
