package images

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/esoteric-programmer/weasyprint-go/internal/fetch"
)

// TestPrefetch decodes all the test images in parallel (run with -race)
// and checks that prefetched images are those Get returns, and that
// errors are reported by Get, in its order.
func TestPrefetch(t *testing.T) {
	files, _ := filepath.Glob("testdata/*")
	sort.Strings(files)
	// Each file twice (under another URL): the same decoder runs
	// concurrently.
	for _, f := range files {
		files = append(files, "./"+f)
	}
	files = append(files, "missing.png", "testdata/../prefetch_test.go")
	fetcher := func(url string) (*fetch.Result, error) {
		data, err := os.ReadFile(url)
		if err != nil {
			return nil, errors.New("not found")
		}
		return &fetch.Result{Data: data}, nil
	}
	serial := NewCache(fetcher)
	var serialWarns []string
	serial.Warn = func(s string) { serialWarns = append(serialWarns, s) }
	parallel := NewCache(fetcher)
	var warns []string
	parallel.Warn = func(s string) { warns = append(warns, s) }
	parallel.Prefetch(files)
	for _, f := range files {
		a, b := serial.Get(f), parallel.Get(f)
		if (a == nil) != (b == nil) || a != nil && (a.Width != b.Width || a.Height != b.Height || len(a.Pixels) != len(b.Pixels)) {
			t.Errorf("%s: prefetched image differs", f)
		}
	}
	if len(warns) != len(serialWarns) {
		t.Fatalf("warnings %v, want %v", warns, serialWarns)
	}
	for i := range warns {
		if warns[i] != serialWarns[i] {
			t.Errorf("warning %d: %q, want %q", i, warns[i], serialWarns[i])
		}
	}
}
