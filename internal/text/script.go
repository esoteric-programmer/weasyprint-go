package text

import (
	"strings"
	"unicode"

	"github.com/esoteric-programmer/weasyprint-go/internal/fonts"
)

// Pango itemizes text by script and asks fontconfig for fonts sorted for
// the language of each run: with generic (weakly bound) families, fonts
// supporting the language come first. This file reproduces that ordering.

type script struct {
	table  *unicode.RangeTable
	name   string
	sample rune   // a character any font supporting the script covers
	iso    string // ISO 15924 code
}

var scripts = []script{
	{unicode.Latin, "Latin", 'a', "Latn"},
	{unicode.Arabic, "Arabic", 0x0627, "Arab"},
	{unicode.Hebrew, "Hebrew", 0x05d0, "Hebr"},
	{unicode.Han, "Han", 0x6c34, "Hani"},
	{unicode.Hiragana, "Hiragana", 0x3042, "Hira"},
	{unicode.Katakana, "Katakana", 0x30a2, "Kana"},
	{unicode.Hangul, "Hangul", 0xac00, "Hang"},
	{unicode.Cyrillic, "Cyrillic", 0x0416, "Cyrl"},
	{unicode.Greek, "Greek", 0x03b1, "Grek"},
	{unicode.Thai, "Thai", 0x0e01, "Thai"},
	{unicode.Devanagari, "Devanagari", 0x0915, "Deva"},
	{unicode.Armenian, "Armenian", 0x0531, "Armn"},
	{unicode.Georgian, "Georgian", 0x10d0, "Geor"},
	{unicode.Bengali, "Bengali", 0x0995, "Beng"},
	{unicode.Tamil, "Tamil", 0x0b95, "Taml"},
	{unicode.Ethiopic, "Ethiopic", 0x1200, "Ethi"},
	{unicode.Gurmukhi, "Gurmukhi", 0x0a15, "Guru"},
	{unicode.Gujarati, "Gujarati", 0x0a95, "Gujr"},
	{unicode.Oriya, "Oriya", 0x0b15, "Orya"},
	{unicode.Telugu, "Telugu", 0x0c15, "Telu"},
	{unicode.Kannada, "Kannada", 0x0c95, "Knda"},
	{unicode.Malayalam, "Malayalam", 0x0d15, "Mlym"},
	{unicode.Sinhala, "Sinhala", 0x0d9a, "Sinh"},
	{unicode.Khmer, "Khmer", 0x1780, "Khmr"},
	{unicode.Myanmar, "Myanmar", 0x1000, "Mymr"},
	{unicode.Lao, "Lao", 0x0e81, "Laoo"},
	{unicode.Tibetan, "Tibetan", 0x0f40, "Tibt"},
	{unicode.Mongolian, "Mongolian", 0x1820, "Mong"},
	{unicode.Syriac, "Syriac", 0x0710, "Syrc"},
	{unicode.Thaana, "Thaana", 0x0780, "Thaa"},
	{unicode.Nko, "Nko", 0x07ca, "Nkoo"},
	{unicode.Balinese, "Balinese", 0x1b13, "Bali"},
	{unicode.Javanese, "Javanese", 0xa98f, "Java"},
	{unicode.Sundanese, "Sundanese", 0x1b8a, "Sund"},
	{unicode.Batak, "Batak", 0x1bc0, "Batk"},
	{unicode.Buginese, "Buginese", 0x1a00, "Bugi"},
	{unicode.Cham, "Cham", 0xaa06, "Cham"},
	{unicode.Lepcha, "Lepcha", 0x1c00, "Lepc"},
	{unicode.Limbu, "Limbu", 0x1901, "Limb"},
	{unicode.Tai_Tham, "Tai Tham", 0x1a20, "Lana"},
	{unicode.Tai_Viet, "Tai Viet", 0xaa80, "Tavt"},
	{unicode.Tai_Le, "Tai Le", 0x1950, "Tale"},
	{unicode.New_Tai_Lue, "New Tai Lue", 0x1980, "Talu"},
	{unicode.Kayah_Li, "Kayah Li", 0xa90a, "Kali"},
	{unicode.Rejang, "Rejang", 0xa930, "Rjng"},
	{unicode.Saurashtra, "Saurashtra", 0xa882, "Saur"},
	{unicode.Syloti_Nagri, "Syloti Nagri", 0xa807, "Sylo"},
	{unicode.Meetei_Mayek, "Meetei Mayek", 0xabc0, "Mtei"},
	{unicode.Chakma, "Chakma", 0x11103, "Cakm"},
	{unicode.Brahmi, "Brahmi", 0x11013, "Brah"},
	{unicode.Kaithi, "Kaithi", 0x1108d, "Kthi"},
	{unicode.Sharada, "Sharada", 0x11191, "Shrd"},
	{unicode.Takri, "Takri", 0x1168a, "Takr"},
	{unicode.Tirhuta, "Tirhuta", 0x1148f, "Tirh"},
	{unicode.Grantha, "Grantha", 0x11315, "Gran"},
	{unicode.Modi, "Modi", 0x1160e, "Modi"},
	{unicode.Siddham, "Siddham", 0x1158e, "Sidd"},
	{unicode.Newa, "Newa", 0x1140e, "Newa"},
	{unicode.Ahom, "Ahom", 0x11700, "Ahom"},
	{unicode.Tagalog, "Tagalog", 0x1703, "Tglg"},
	{unicode.Hanunoo, "Hanunoo", 0x1723, "Hano"},
	{unicode.Buhid, "Buhid", 0x1743, "Buhd"},
	{unicode.Tagbanwa, "Tagbanwa", 0x1763, "Tagb"},
	{unicode.Tifinagh, "Tifinagh", 0x2d30, "Tfng"},
	{unicode.Phags_Pa, "Phags Pa", 0xa840, "Phag"},
	{unicode.Kharoshthi, "Kharoshthi", 0x10a10, "Khar"},
	{unicode.Mandaic, "Mandaic", 0x0840, "Mand"},
	{unicode.Adlam, "Adlam", 0x1e900, "Adlm"},
	{unicode.Hanifi_Rohingya, "Hanifi Rohingya", 0x10d00, "Rohg"},
	{unicode.Khojki, "Khojki", 0x11208, "Khoj"},
	{unicode.Khudawadi, "Khudawadi", 0x112ba, "Sind"},
	{unicode.Mahajani, "Mahajani", 0x11155, "Mahj"},
	{unicode.Multani, "Multani", 0x11284, "Mult"},
	{unicode.Dogra, "Dogra", 0x1180a, "Dogr"},
	{unicode.Nandinagari, "Nandinagari", 0x119a1, "Nand"},
	{unicode.Dives_Akuru, "Dives Akuru", 0x1190c, "Diak"},
	{unicode.Bhaiksuki, "Bhaiksuki", 0x11c0e, "Bhks"},
	{unicode.Marchen, "Marchen", 0x11c72, "Marc"},
	{unicode.Masaram_Gondi, "Masaram Gondi", 0x11d0c, "Gonm"},
	{unicode.Gunjala_Gondi, "Gunjala Gondi", 0x11d6c, "Gong"},
	{unicode.Makasar, "Makasar", 0x11ee0, "Maka"},
	{unicode.Soyombo, "Soyombo", 0x11a5c, "Soyo"},
	{unicode.Zanabazar_Square, "Zanabazar Square", 0x11a0b, "Zanb"},
	{unicode.Kawi, "Kawi", 0x11f12, "Kawi"},
	{unicode.Wancho, "Wancho", 0x1e2c0, "Wcho"},
	{unicode.Nag_Mundari, "Nag Mundari", 0x1e4d0, "Nagm"},
	{unicode.Toto, "Toto", 0x1e290, "Toto"},
	{unicode.Tangsa, "Tangsa", 0x16a70, "Tnsa"},
	{unicode.Medefaidrin, "Medefaidrin", 0x16e60, "Medf"},
	{unicode.Miao, "Miao", 0x16f00, "Plrd"},
	{unicode.Pahawh_Hmong, "Pahawh Hmong", 0x16b00, "Hmng"},
	{unicode.Nyiakeng_Puachue_Hmong, "Nyiakeng Puachue Hmong", 0x1e100, "Hmnp"},
	{unicode.Duployan, "Duployan", 0x1bc00, "Dupl"},
	{unicode.Egyptian_Hieroglyphs, "Egyptian Hieroglyphs", 0x13000, "Egyp"},
	{unicode.Manichaean, "Manichaean", 0x10ac0, "Mani"},
	{unicode.Psalter_Pahlavi, "Psalter Pahlavi", 0x10b80, "Phlp"},
	{unicode.Sogdian, "Sogdian", 0x10f30, "Sogd"},
	{unicode.Old_Sogdian, "Old Sogdian", 0x10f00, "Sogo"},
	{unicode.Elymaic, "Elymaic", 0x10fe0, "Elym"},
	{unicode.Chorasmian, "Chorasmian", 0x10fb0, "Chrs"},
	{unicode.Yezidi, "Yezidi", 0x10e80, "Yezi"},
	{unicode.Old_Uyghur, "Old Uyghur", 0x10f70, "Ougr"},
	{unicode.Khitan_Small_Script, "Khitan Small Script", 0x18b00, "Kits"},
	{unicode.Cypro_Minoan, "Cypro Minoan", 0x12f90, "Cpmn"},
	{unicode.Vithkuqi, "Vithkuqi", 0x10570, "Vith"},
}

// scriptOf returns the index of a rune's script in scripts, or -1 for
// common and inherited characters (and unknown scripts).
func scriptOf(r rune) int {
	if r < 0x80 {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return 0
		}
		return -1
	}
	for i, s := range scripts {
		if unicode.Is(s.table, r) {
			return i
		}
	}
	return -1
}

// langScript returns the script of a language tag (-1 if unknown).
func langScript(lang string) int {
	l := strings.ToLower(lang)
	if i := strings.IndexAny(l, "-_"); i >= 0 {
		l = l[:i]
	}
	switch l {
	case "ar", "fa", "ur", "ps", "ug", "ku", "sd":
		return 1
	case "he", "iw", "yi":
		return 2
	case "zh":
		return 3
	case "ja":
		return 3
	case "ko":
		return 6
	case "ru", "uk", "be", "bg", "sr", "mk", "kk", "ky", "mn", "tg":
		return 7
	case "el":
		return 8
	case "th":
		return 9
	case "hi", "mr", "ne", "sa":
		return 10
	case "hy":
		return 11
	case "ka":
		return 12
	case "bn", "as":
		return 13
	case "ta":
		return 14
	case "am", "ti":
		return 15
	}
	for _, x := range []struct{ langs, iso string }{
		{"pa", "Guru"}, {"gu", "Gujr"}, {"or", "Orya"}, {"te", "Telu"}, {"kn", "Knda"}, {"ml", "Mlym"},
		{"si", "Sinh"}, {"km", "Khmr"}, {"my", "Mymr"}, {"lo", "Laoo"}, {"bo dz", "Tibt"}, {"syr", "Syrc"},
		{"dv", "Thaa"}, {"jv", "Java"}, {"su", "Sund"}, {"ban", "Bali"},
	} {
		for _, l2 := range strings.Fields(x.langs) {
			if l == l2 {
				return scriptIndex(x.iso)
			}
		}
	}
	return 0
}

// scriptIndex returns the index of a script in scripts.
func scriptIndex(iso string) int {
	for i, s := range scripts {
		if s.iso == iso {
			return i
		}
	}
	return -1
}

// runScripts gives each rune the script of its run: common and inherited
// characters take the script of the preceding text, or of the following
// text at the start (as Pango's script iterator does); text without any
// script takes the script of the language.
func runScripts(runes []rune, lang string) []int {
	out := make([]int, len(runes))
	cur := -1
	for i, r := range runes {
		if s := scriptOf(r); s >= 0 {
			cur = s
		}
		out[i] = cur
	}
	// Leading common characters.
	next := -1
	for i := len(runes) - 1; i >= 0; i-- {
		if s := scriptOf(runes[i]); s >= 0 {
			next = s
		}
		if out[i] >= 0 {
			break
		}
		out[i] = next
	}
	def := langScript(lang)
	for i := range out {
		if out[i] < 0 {
			out[i] = def
		}
	}
	return out
}

// sortForScript orders faces as fontconfig sorts them for a run: strongly
// bound families first, then weakly bound families supporting the script
// (language), then the others.
func sortForScript(faces []*fonts.Face, strong []bool, sc int) []*fonts.Face {
	if sc < 0 || sc >= len(scripts) {
		return faces
	}
	sample := scripts[sc].sample
	out := make([]*fonts.Face, 0, len(faces))
	for i, f := range faces {
		if strong[i] {
			out = append(out, f)
		}
	}
	for i, f := range faces {
		if !strong[i] && f.HasRune(sample) {
			out = append(out, f)
		}
	}
	for i, f := range faces {
		if !strong[i] && !f.HasRune(sample) {
			out = append(out, f)
		}
	}
	return out
}
