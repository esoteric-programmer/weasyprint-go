package text

import (
	"strings"
	"testing"
)

// split marks the allowed line breaks of s with "|".
func split(s string, opt BreakOptions) string {
	runes := []rune(s)
	br := Breaks(runes, opt)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && (br[i] == BreakAllowed || br[i] == BreakMandatory) {
			b.WriteByte('|')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Thai, Lao, Khmer and Burmese words are found like ICU does (the expected
// breaks come from ICU's line break iterator).
func TestDictionaryBreaks(t *testing.T) {
	for _, want := range []string{
		"ภาษา|ไทย|ง่าย|นิด|เดียว",
		"ศิรา|ราชทินนาม",
		"ซบเซา|ภูมิคุ้มกัน|ผอมโซ|เรขาคณิตวิเคราะห์|อึงมี่|แม่นยำ",
		"ສະຖາພອນ|ພຣະອາຈານ|ງູ|ປາຫ|ເຊອາຣີຢາ|ຖ້າຫາກວ່າ|ກົກເດື່ອ|ທຸກມື້|ຄຳນຳເກົ້າ",
		"លំអៀ|ព្រះប្រឡាយ|អក្ខិភូ",
		"ទទួលទណ្ឌកម្ម|ថ្ងៃខែដាច់|ថលចរណ៍|មេលេខ|ពន់ប្រមាណ|រដាច់",
		"အကြောင်း|တပည့်လက်သား|ပုန်းရည်တောင်စာ|မြှား|တော|င့်|ကၥ၎နာတာရှည်|အသုံးအစွဲကြီး|သရဏဂုံသုံးပါး|ဖဂ်",
		// Rule-based breaks around the words.
		"ราคา |฿1,250.50",
		"xx、|ภาษา|ไทย",
	} {
		if got := split(strings.ReplaceAll(want, "|", ""), BreakOptions{}); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
	// keep-all keeps the words together.
	if got := split("ภาษาไทยง่าย", BreakOptions{KeepAll: true}); got != "ภาษาไทยง่าย" {
		t.Errorf("keep-all: got %s", got)
	}
}

// Breaks allowed by UAX #14 because no rule forbids them (LB31), like
// in WeasyPrint (Pango) and ICU.
func TestPunctuationBreaks(t *testing.T) {
	for _, want := range []string{
		"aaaa!|bbbb", // EX ÷ AL
		"xx!|1",      // EX ÷ NU
		"xx、|yy",     // CL ÷ AL
		"xx」|yy",
		"xx)yy", // CP × AL (LB30)
		"xx]yy",
		"xx)|(yy", // CL ÷ OP
		"ー々|abc",  // NS ÷ AL
		"a |́b",   // LB10: a mark after a space is alphabetic
	} {
		if got := split(strings.ReplaceAll(want, "|", ""), BreakOptions{}); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// line-break: anywhere gives ordinary soft wrap opportunities.
func TestLineBreakAnywhere(t *testing.T) {
	if got := split("XX \u200dXX", BreakOptions{Anywhere: true, LineAnywhere: true}); got != "X|X |\u200d|X|X" {
		t.Errorf("got %q", got)
	}
}
