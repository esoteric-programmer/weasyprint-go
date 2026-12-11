package text

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestDictionaryCompare writes the line break opportunities of each line
// of $DICT_CASES to $DICT_OUT (one line of rune offsets per input line),
// for comparison with ICU's line break iterator.
func TestDictionaryCompare(t *testing.T) {
	in, out := os.Getenv("DICT_CASES"), os.Getenv("DICT_OUT")
	if in == "" || out == "" {
		t.Skip("DICT_CASES and DICT_OUT not set")
	}
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var b strings.Builder
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		runes := []rune(sc.Text())
		br := Breaks(runes, BreakOptions{})
		var pos []string
		for i := 1; i < len(runes); i++ {
			if br[i] == BreakAllowed || br[i] == BreakMandatory {
				pos = append(pos, fmt.Sprint(i))
			}
		}
		b.WriteString(strings.Join(pos, " ") + "\n")
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
