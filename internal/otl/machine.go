package otl

// Syllable machines: an interpreter of the Ragel scanners HarfBuzz uses to
// find syllables (hb-ot-shaper-*-machine.hh); the tables are in
// hb_tables.go.

type machine struct {
	transKeys, keySpans         []uint8
	indexOffsets, indicies      []uint16
	transTargs, transActions    []uint8
	toStateActions, fromActions []uint8
	eofTrans                    []uint16
	start                       int
	actions                     map[uint8]machineAction
	broken                      uint8 // the broken cluster type
}

const (
	maTe        = iota // te = p+1
	maTeFound          // te = p+1; found
	maBackFound        // te = p; p--; found
	maTeBack           // p = te-1; found
	maSwitch           // switch on act: p = te-1; found
	maTeAct            // te = p+1; act = n
)

type machineAction struct {
	kind uint8
	typ  uint8         // syllable type found
	act  int           // for maTeAct
	acts map[int]uint8 // for maSwitch
}

func te(k uint8) machineAction       { return machineAction{kind: k} }
func found(k, t uint8) machineAction { return machineAction{kind: k, typ: t} }

// run finds the syllables of a sequence of categories: found is called
// with the bounds and type of each syllable (and whether it is broken).
func (m *machine) run(cats []uint8, foundFn func(ts, te int, typ uint8)) {
	n := len(cats)
	cs := m.start
	ts, te, act := 0, 0, 0
	p, pe, eof := 0, n, n
	var trans int
	if p == pe {
		goto testEOF
	}
resume:
	if m.fromActions[cs] != 0 {
		ts = p
	}
	{
		keys := cs << 1
		inds := int(m.indexOffsets[cs])
		slen := int(m.keySpans[cs])
		c := cats[p]
		if slen > 0 && m.transKeys[keys] <= c && c <= m.transKeys[keys+1] {
			trans = int(m.indicies[inds+int(c-m.transKeys[keys])])
		} else {
			trans = int(m.indicies[inds+slen])
		}
	}
eofTrans:
	cs = int(m.transTargs[trans])
	if a := m.transActions[trans]; a != 0 {
		ma := m.actions[a]
		switch ma.kind {
		case maTe:
			te = p + 1
		case maTeFound:
			te = p + 1
			foundFn(ts, te, ma.typ)
		case maBackFound:
			te = p
			p--
			foundFn(ts, te, ma.typ)
		case maTeBack:
			p = te - 1
			foundFn(ts, te, ma.typ)
		case maSwitch:
			if t, ok := ma.acts[act]; ok {
				p = te - 1
				foundFn(ts, te, t)
			}
		case maTeAct:
			te = p + 1
			act = ma.act
		}
	}
	if m.toStateActions[cs] != 0 {
		ts = 0
	}
	p++
	if p != pe {
		goto resume
	}
testEOF:
	if p == eof {
		if m.eofTrans[cs] > 0 {
			trans = int(m.eofTrans[cs]) - 1
			goto eofTrans
		}
	}
}

// findSyllables runs a machine over the shaper categories of the buffer
// and numbers the syllables (serial << 4 | type). It reports whether a
// broken cluster was found.
func (s *shaper) findSyllables(m *machine) bool {
	cats := make([]uint8, len(s.buf))
	for i := range s.buf {
		cats[i] = s.buf[i].shCat
	}
	return s.findSyllablesIndexed(m, cats, nil)
}

// findSyllablesIndexed runs a machine over categories of a subsequence of
// the buffer (index gives the buffer position of each, nil for all).
func (s *shaper) findSyllablesIndexed(m *machine, cats []uint8, index []int) bool {
	serial := uint8(1)
	broken := false
	pos := func(i int) int {
		if index == nil {
			return i
		}
		if i >= len(index) {
			return len(s.buf)
		}
		return index[i]
	}
	m.run(cats, func(ts, te int, typ uint8) {
		for i := pos(ts); i < pos(te); i++ {
			s.buf[i].syllable = serial<<4 | typ
		}
		serial++
		if serial == 16 {
			serial = 1
		}
		if typ == m.broken {
			broken = true
		}
	})
	return broken
}

var indicMachine = &machine{
	transKeys: indicMachineTransKeys[:], keySpans: indicMachineKeySpans[:],
	indexOffsets: indicMachineIndexOffsets[:], indicies: indicMachineIndicies[:],
	transTargs: indicMachineTransTargs[:], transActions: indicMachineTransActions[:],
	toStateActions: indicMachineToStateActions[:], fromActions: indicMachineFromStateActions[:],
	eofTrans: indicMachineEofTrans[:], start: indicMachineStart, broken: indicBrokenCluster,
	actions: map[uint8]machineAction{
		2:  te(maTe),
		11: found(maTeFound, indicNonIndicCluster),
		13: found(maBackFound, indicConsonantSyllable),
		14: found(maBackFound, indicVowelSyllable),
		17: found(maBackFound, indicStandaloneCluster),
		19: found(maBackFound, indicSymbolCluster),
		15: found(maBackFound, indicBrokenCluster),
		16: found(maBackFound, indicNonIndicCluster),
		1:  found(maTeBack, indicConsonantSyllable),
		3:  found(maTeBack, indicVowelSyllable),
		7:  found(maTeBack, indicStandaloneCluster),
		8:  found(maTeBack, indicSymbolCluster),
		4:  found(maTeBack, indicBrokenCluster),
		6:  {kind: maSwitch, acts: map[int]uint8{1: indicConsonantSyllable, 5: indicBrokenCluster, 6: indicNonIndicCluster}},
		18: {kind: maTeAct, act: 1},
		5:  {kind: maTeAct, act: 5},
		12: {kind: maTeAct, act: 6},
	},
}

var khmerMachine = &machine{
	transKeys: khmerMachineTransKeys[:], keySpans: khmerMachineKeySpans[:],
	indexOffsets: khmerMachineIndexOffsets[:], indicies: khmerMachineIndicies[:],
	transTargs: khmerMachineTransTargs[:], transActions: khmerMachineTransActions[:],
	toStateActions: khmerMachineToStateActions[:], fromActions: khmerMachineFromStateActions[:],
	eofTrans: khmerMachineEofTrans[:], start: khmerMachineStart, broken: khmerBrokenCluster,
	actions: map[uint8]machineAction{
		2:  te(maTe),
		8:  found(maTeFound, khmerNonKhmerCluster),
		10: found(maBackFound, khmerConsonantSyllable),
		11: found(maBackFound, khmerBrokenCluster),
		12: found(maBackFound, khmerNonKhmerCluster),
		1:  found(maTeBack, khmerConsonantSyllable),
		3:  found(maTeBack, khmerBrokenCluster),
		5:  {kind: maSwitch, acts: map[int]uint8{2: khmerBrokenCluster, 3: khmerNonKhmerCluster}},
		4:  {kind: maTeAct, act: 2},
		9:  {kind: maTeAct, act: 3},
	},
}

var myanmarMachine = &machine{
	transKeys: myanmarMachineTransKeys[:], keySpans: myanmarMachineKeySpans[:],
	indexOffsets: myanmarMachineIndexOffsets[:], indicies: myanmarMachineIndicies[:],
	transTargs: myanmarMachineTransTargs[:], transActions: myanmarMachineTransActions[:],
	toStateActions: myanmarMachineToStateActions[:], fromActions: myanmarMachineFromStateActions[:],
	eofTrans: myanmarMachineEofTrans[:], start: myanmarMachineStart, broken: myanmarBrokenCluster,
	actions: map[uint8]machineAction{
		6: found(maTeFound, myanmarConsonantSyllable),
		4: found(maTeFound, myanmarNonMyanmarCluster),
		8: found(maTeFound, myanmarBrokenCluster),
		3: found(maTeFound, myanmarNonMyanmarCluster),
		5: found(maBackFound, myanmarConsonantSyllable),
		7: found(maBackFound, myanmarBrokenCluster),
		9: found(maBackFound, myanmarNonMyanmarCluster),
	},
}

var useMachine = &machine{
	transKeys: useMachineTransKeys[:], keySpans: useMachineKeySpans[:],
	indexOffsets: useMachineIndexOffsets[:], indicies: useMachineIndicies[:],
	transTargs: useMachineTransTargs[:], transActions: useMachineTransActions[:],
	toStateActions: useMachineToStateActions[:], fromActions: useMachineFromStateActions[:],
	eofTrans: useMachineEofTrans[:], start: useMachineStart, broken: useBrokenCluster,
	actions: map[uint8]machineAction{
		6:  te(maTe),
		14: found(maTeFound, useViramaTerminatedCluster),
		12: found(maTeFound, useSakotTerminatedCluster),
		10: found(maTeFound, useStandardCluster),
		18: found(maTeFound, useNumberJoinerTerminatedCluster),
		16: found(maTeFound, useNumeralCluster),
		8:  found(maTeFound, useSymbolCluster),
		22: found(maTeFound, useHieroglyphCluster),
		5:  found(maTeFound, useBrokenCluster),
		4:  found(maTeFound, useNonCluster),
		13: found(maBackFound, useViramaTerminatedCluster),
		11: found(maBackFound, useSakotTerminatedCluster),
		9:  found(maBackFound, useStandardCluster),
		17: found(maBackFound, useNumberJoinerTerminatedCluster),
		15: found(maBackFound, useNumeralCluster),
		7:  found(maBackFound, useSymbolCluster),
		21: found(maBackFound, useHieroglyphCluster),
		19: found(maBackFound, useBrokenCluster),
		20: found(maBackFound, useNonCluster),
		1:  found(maTeBack, useSymbolCluster),
	},
}

// Syllable types.
const (
	indicConsonantSyllable = iota
	indicVowelSyllable
	indicStandaloneCluster
	indicSymbolCluster
	indicBrokenCluster
	indicNonIndicCluster
)

const (
	khmerConsonantSyllable = iota
	khmerBrokenCluster
	khmerNonKhmerCluster
)

const (
	myanmarConsonantSyllable = iota
	myanmarBrokenCluster
	myanmarNonMyanmarCluster
)

const (
	useViramaTerminatedCluster = iota
	useSakotTerminatedCluster
	useStandardCluster
	useNumberJoinerTerminatedCluster
	useNumeralCluster
	useSymbolCluster
	useHieroglyphCluster
	useBrokenCluster
	useNonCluster
)
