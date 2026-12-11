// Command wptrun runs the reftests of web-platform-tests
// (https://github.com/web-platform-tests/wpt) with WeasyPrint-Go or
// WeasyPrint, and compares the results with an expectations file.
//
// A reftest is a page with <link rel=match href=ref> (or rel=mismatch):
// it passes when the test and its reference render to the same pixels
// (or different ones for mismatch), within the tolerance of a
// <meta name=fuzzy> element. The pages are served from a local HTTP
// server (tests use absolute paths like /fonts/ahem.css), rendered to PDF
// by the engine's command line, and rasterized with pdftoppm without
// anti-aliasing at 4×96 dpi, then averaged down to 96 dpi (one pixel per
// CSS pixel). Browsers snap boxes to whole pixels, these engines do not:
// differences smaller than the coverage of a quarter-pixel shift are
// ignored, so that a box at a fractional position matches its reference
// however the rasterizer rounds it (images and rectangles are rounded
// differently), while any shift of a whole pixel fails.
//
// Like in browsers, ordinary reftests are compared in an 800×600 viewport:
// they are rendered on 800×600px pages without margins in the screen
// media, and only the first page is compared. Print reftests (named
// *-print.* or in a print/ directory) are rendered in the print media on
// 5in×3in pages with 0.5in margins (unless the test sets its own page
// size), and all their pages are compared (or those of reftest-pages).
//
// XHTML tests (most of CSS 2.1) are parsed as XML by browsers, but as HTML
// by WeasyPrint and WeasyPrint-Go: CDATA sections around style sheets
// and self-closing elements would break them. By default the server
// converts them to equivalent HTML (-xhtml raw serves them unchanged).
//
// Tests needing JavaScript (with a <script> element in the test or a
// reference), server substitutions (.sub.), HTTPS or manual checks are
// skipped.
//
// Usage:
//
//	go run ./tools/wptrun -wpt ../wpt -dirs css/css-flexbox,css/css-page \
//	    -results results.txt -expect tools/wptrun/expectations/weasyprint-go.txt
package main

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"html"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Status of a test.
const (
	Pass    = "PASS"
	Fail    = "FAIL"
	Error   = "ERROR"   // the engine failed (crash, invalid output)
	Timeout = "TIMEOUT" // the engine did not finish in time
	Skip    = "SKIP"
)

type ref struct {
	url      string // path from the WPT root
	mismatch bool
}

type fuzzy struct {
	maxDiff, maxPixels int
}

type test struct {
	path  string // from the WPT root, with slashes
	refs  []ref
	fuzzy map[string]fuzzy // by reference ("" for all)
	print bool
	pages []int // pages to compare (print reftests), nil for all
	skip  string
}

type result struct {
	path, status, detail string
}

var (
	reLink   = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	reMeta   = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	reAttr   = regexp.MustCompile(`(?is)([a-z-]+)\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	reScript = regexp.MustCompile(`(?i)<script\b`)
	reRange  = regexp.MustCompile(`^(\d+)(?:-(\d+))?$`)
)

func attrs(tag string) map[string]string {
	m := map[string]string{}
	for _, a := range reAttr.FindAllStringSubmatch(tag, -1) {
		v := strings.Trim(a[2], `"'`)
		m[strings.ToLower(a[1])] = strings.TrimSuffix(v, "/")
	}
	return m
}

func isTestFile(p string) bool {
	switch path.Ext(p) {
	case ".html", ".htm", ".xht", ".xhtml":
	default:
		return false
	}
	base := path.Base(p)
	if strings.Contains(p, "/reference/") || strings.Contains(p, "/support/") || strings.Contains(p, "/resources/") ||
		strings.HasPrefix(base, "ref-") || strings.HasPrefix(base, "reference-") {
		return false
	}
	name := strings.TrimSuffix(base, path.Ext(base))
	return !strings.HasSuffix(name, "-ref") && !strings.HasSuffix(name, "-notref") && !strings.HasSuffix(name, "-noref")
}

// parseRange returns the upper bound of "a-b" or "b".
func parseRange(s string) (int, bool) {
	m := reRange.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, false
	}
	if m[2] != "" {
		v, _ := strconv.Atoi(m[2])
		return v, true
	}
	v, _ := strconv.Atoi(m[1])
	return v, true
}

// parseFuzzy parses the content of <meta name=fuzzy>: "[ref:]maxDifference=a-b;totalPixels=c-d"
// or "[ref:]a-b;c-d".
func parseFuzzy(content string) (string, fuzzy, bool) {
	refURL := ""
	if i := strings.Index(content, ":"); i >= 0 && !strings.Contains(content[:i], "=") {
		refURL, content = content[:i], content[i+1:]
	}
	parts := strings.Split(content, ";")
	if len(parts) != 2 {
		return "", fuzzy{}, false
	}
	var f fuzzy
	for i, p := range parts {
		p = strings.TrimSpace(p)
		key := ""
		if k, v, ok := strings.Cut(p, "="); ok {
			key, p = strings.TrimSpace(k), v
		}
		v, ok := parseRange(p)
		if !ok {
			return "", fuzzy{}, false
		}
		if key == "maxDifference" || (key == "" && i == 0) {
			f.maxDiff = v
		} else {
			f.maxPixels = v
		}
	}
	return refURL, f, true
}

// parsePages parses reftest-pages: "1,3-5,7-".
func parsePages(s string) []int {
	var out []int
	for _, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		a, b, isRange := strings.Cut(item, "-")
		lo, hi := 1, 1000
		if a != "" {
			lo, _ = strconv.Atoi(a)
		}
		if !isRange {
			hi = lo
		} else if b != "" {
			hi, _ = strconv.Atoi(b)
		}
		for p := lo; p <= hi && p <= 1000; p++ {
			out = append(out, p)
		}
	}
	return out
}

func loadTest(root, p string) (*test, bool) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(p)))
	if err != nil {
		return nil, false
	}
	src := string(data)
	t := &test{path: p, fuzzy: map[string]fuzzy{}}
	for _, l := range reLink.FindAllString(src, -1) {
		a := attrs(l)
		rel := strings.ToLower(a["rel"])
		if rel != "match" && rel != "mismatch" {
			continue
		}
		href := a["href"]
		if href == "" {
			continue
		}
		u := href
		if !strings.HasPrefix(u, "/") {
			u = path.Join(path.Dir(p), u)
		} else {
			u = strings.TrimPrefix(u, "/")
		}
		t.refs = append(t.refs, ref{url: u, mismatch: rel == "mismatch"})
	}
	if len(t.refs) == 0 {
		return nil, false
	}
	for _, m := range reMeta.FindAllString(src, -1) {
		a := attrs(m)
		switch strings.ToLower(a["name"]) {
		case "fuzzy":
			if r, f, ok := parseFuzzy(a["content"]); ok {
				if r != "" && !strings.HasPrefix(r, "/") {
					r = path.Join(path.Dir(p), r)
				}
				t.fuzzy[strings.TrimPrefix(r, "/")] = f
			}
		case "reftest-pages":
			t.pages = parsePages(a["content"])
		}
	}
	base := path.Base(p)
	name := strings.TrimSuffix(base, path.Ext(base))
	t.print = strings.HasSuffix(name, "-print") || strings.Contains(p, "/print/")
	switch {
	case strings.Contains(base, ".sub.") || strings.Contains(base, ".https.") || strings.Contains(base, ".www."):
		t.skip = "server features"
	case strings.Contains(name, "-manual"):
		t.skip = "manual"
	case reScript.MatchString(src):
		t.skip = "script"
	}
	if t.skip == "" {
		for _, r := range t.refs {
			if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(r.url))); err != nil {
				t.skip = "missing reference"
			} else if reScript.Match(b) {
				t.skip = "script in reference"
			}
		}
	}
	return t, true
}

// ---------------------------------------------------------------- rendering

type engine struct {
	name    string
	command []string // the command before the options
	timeout time.Duration
	workers chan *worker // WeasyPrint processes, when not running the command
	memKB   int          // virtual memory limit of a rendering process (0: none)
}

// limited returns a command running name with args under the memory limit.
func (e *engine) limited(ctx context.Context, name string, args ...string) *exec.Cmd {
	if e.memKB <= 0 {
		return exec.CommandContext(ctx, name, args...)
	}
	return exec.CommandContext(ctx, "/bin/sh", append([]string{"-c", fmt.Sprintf(`ulimit -v %d; exec "$@"`, e.memKB), "sh", name}, args...)...)
}

//go:embed weasyprint_worker.py
var workerScript []byte

// worker is a Python process rendering pages with WeasyPrint (see
// weasyprint_worker.py): starting Python and WeasyPrint takes longer
// than rendering most tests.
type worker struct {
	eng    *engine
	script string
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
}

func startWorker(eng *engine, script string) (*worker, error) {
	w := &worker{eng: eng, script: script, cmd: eng.limited(context.Background(), "python3", script)}
	var err error
	if w.in, err = w.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := w.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	w.out = bufio.NewReader(out)
	return w, w.cmd.Start()
}

func (w *worker) stop() {
	_ = w.in.Close()
	_ = w.cmd.Process.Kill()
	_ = w.cmd.Wait()
}

// renderWorker renders a page with a worker of the pool; a worker that
// times out is replaced.
func (r *renderer) renderWorker(url, media, ss, pdf string) (status, detail string) {
	w := <-r.eng.workers
	req, _ := json.Marshal(map[string]string{"url": url, "media": media, "stylesheet": ss, "output": pdf})
	answer := make(chan string, 1)
	go func() {
		_, _ = w.in.Write(append(req, '\n'))
		line, _ := w.out.ReadString('\n')
		answer <- line
	}()
	restart := func() {
		w.stop()
		nw, err := startWorker(w.eng, w.script)
		if err != nil {
			fatal(err)
		}
		r.eng.workers <- nw
	}
	select {
	case line := <-answer:
		if line == "" {
			// The process died (out of memory...).
			restart()
			return Error, "WeasyPrint crashed"
		}
		r.eng.workers <- w
		var a struct {
			OK    bool
			Error string
		}
		if json.Unmarshal([]byte(line), &a) != nil {
			return Error, "invalid answer from WeasyPrint"
		}
		if !a.OK {
			return Error, a.Error
		}
		return "", ""
	case <-time.After(r.eng.timeout):
		restart()
		return Timeout, ""
	}
}

type pages struct {
	imgs   []*image.RGBA
	status string // "" when rendered
	detail string
}

type renderer struct {
	eng      engine
	baseURL  string
	tmp      string
	screenSS string // user stylesheets
	printSS  string
	mu       sync.Mutex
	cache    map[string]*cacheEntry
	n        atomic.Int64
}

// cacheEntry keeps the rendering of a reference used by several tests,
// until the last of them is done (renderings take megabytes).
type cacheEntry struct {
	once sync.Once
	p    pages
	uses int
}

func cacheKey(p string, print bool) string { return fmt.Sprint(print, p) }

// render renders a page; references are rendered once (see expect).
func (r *renderer) render(p string, print bool) pages {
	key := cacheKey(p, print)
	r.mu.Lock()
	e := r.cache[key]
	r.mu.Unlock()
	if e == nil {
		return r.renderNow(p, print)
	}
	e.once.Do(func() { e.p = r.renderNow(p, print) })
	return e.p
}

// expect registers a coming use of a reference.
func (r *renderer) expect(p string, print bool) {
	key := cacheKey(p, print)
	if r.cache[key] == nil {
		r.cache[key] = &cacheEntry{}
	}
	r.cache[key].uses++
}

// done releases a use of a reference.
func (r *renderer) done(p string, print bool) {
	key := cacheKey(p, print)
	r.mu.Lock()
	defer r.mu.Unlock()
	if e := r.cache[key]; e != nil {
		if e.uses--; e.uses <= 0 {
			delete(r.cache, key)
		}
	}
}

func (r *renderer) renderNow(p string, print bool) pages {
	id := r.n.Add(1)
	pdf := filepath.Join(r.tmp, fmt.Sprintf("%d.pdf", id))
	defer func() { _ = os.Remove(pdf) }()
	media, ss := "screen", r.screenSS
	if print {
		media, ss = "print", r.printSS
	}
	if r.eng.workers != nil {
		if st, detail := r.renderWorker(r.baseURL+p, media, ss, pdf); st != "" {
			return pages{status: st, detail: "rendering " + p + ": " + detail}
		}
	} else {
		args := append(append([]string{}, r.eng.command[1:]...), "-q", "-m", media, "-s", ss, r.baseURL+p, pdf)
		ctx, cancel := context.WithTimeout(context.Background(), r.eng.timeout)
		defer cancel()
		cmd := r.eng.limited(ctx, r.eng.command[0], args...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		if ctx.Err() != nil {
			return pages{status: Timeout, detail: "rendering " + p}
		}
		if err != nil {
			return pages{status: Error, detail: "rendering " + p + ": " + firstLine(stderr.String(), err)}
		}
	}
	imgs, err := rasterize(pdf, r.tmp, id)
	if err != nil {
		return pages{status: Error, detail: "rasterizing " + p + ": " + err.Error()}
	}
	if !print && len(imgs) > 1 {
		imgs = imgs[:1] // the viewport
	}
	return pages{imgs: imgs}
}

func firstLine(s string, err error) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return err.Error()
	}
	lines := strings.Split(s, "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// rasterize renders the pages of a PDF file at 96 dpi.
// Rasterization: scale× the resolution, averaged down.
const scale = 4

// subpixel is the largest difference of a pixel ignored by comparisons:
// the coverage of shifts by a quarter pixel in both directions.
const subpixel = 255 * 7 / 16

func rasterize(pdf, tmp string, id int64) ([]*image.RGBA, error) {
	prefix := filepath.Join(tmp, fmt.Sprintf("r%d", id))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pdftoppm", "-r", strconv.Itoa(96*scale), "-aa", "no", "-aaVector", "no", pdf, prefix).CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("pdftoppm: %v %s", err, firstLine(string(out), err))
	}
	files, _ := filepath.Glob(prefix + "-*.ppm")
	// Page numbers are zero-padded to the same width.
	sort.Strings(files)
	var imgs []*image.RGBA
	for _, f := range files {
		img, err := readPPM(f)
		_ = os.Remove(f)
		if err != nil {
			return nil, err
		}
		imgs = append(imgs, img)
	}
	if len(imgs) == 0 {
		return nil, errors.New("no page")
	}
	return imgs, nil
}

// readPPM reads a PPM file rasterized at scale× 96 dpi, as a 96 dpi image
// (each pixel the average of scale×scale pixels).
func readPPM(name string) (*image.RGBA, error) {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	// "P6\n<w> <h>\n255\n" then RGB samples.
	fields := make([]int, 0, 3)
	i := 2
	for len(fields) < 3 && i < len(data) {
		for i < len(data) && (data[i] == ' ' || data[i] == '\n' || data[i] == '\r' || data[i] == '\t') {
			i++
		}
		j := i
		for j < len(data) && data[j] >= '0' && data[j] <= '9' {
			j++
		}
		v, _ := strconv.Atoi(string(data[i:j]))
		fields = append(fields, v)
		i = j
	}
	i++
	if string(data[:2]) != "P6" || len(fields) != 3 || fields[2] != 255 {
		return nil, errors.New("unsupported PPM file")
	}
	w, h := fields[0], fields[1]
	if len(data)-i < w*h*3 {
		return nil, errors.New("truncated PPM file")
	}
	src := data[i:]
	ow, oh := w/scale, h/scale
	img := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			var sum [3]int
			for dy := 0; dy < scale; dy++ {
				row := ((y*scale+dy)*w + x*scale) * 3
				for dx := 0; dx < scale; dx++ {
					k := row + dx*3
					sum[0] += int(src[k])
					sum[1] += int(src[k+1])
					sum[2] += int(src[k+2])
				}
			}
			o := (y*ow + x) * 4
			n := scale * scale
			img.Pix[o], img.Pix[o+1], img.Pix[o+2], img.Pix[o+3] = uint8((sum[0]+n/2)/n), uint8((sum[1]+n/2)/n), uint8((sum[2]+n/2)/n), 255
		}
	}
	return img, nil
}

// compare returns the largest channel difference and the number of
// different pixels of two sets of pages, ignoring differences up to
// ignore (-1, -1 if the pages differ in
// number or size).
func compare(a, b []*image.RGBA, only []int, ignore int) (int, int) {
	if len(a) != len(b) {
		return -1, -1
	}
	maxDiff, count := 0, 0
	for i := range a {
		if only != nil && !containsInt(only, i+1) {
			continue
		}
		if a[i].Rect != b[i].Rect {
			return -1, -1
		}
		pa, pb := a[i].Pix, b[i].Pix
		for k := 0; k < len(pa); k += 4 {
			d := 0
			for c := 0; c < 3; c++ {
				x := int(pa[k+c]) - int(pb[k+c])
				if x < 0 {
					x = -x
				}
				d = max(d, x)
			}
			if d > ignore {
				count++
				maxDiff = max(maxDiff, d)
			}
		}
	}
	return maxDiff, count
}

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func (r *renderer) run(t *test, saveDir string) result {
	defer func() {
		if t.skip == "" {
			for _, rf := range t.refs {
				r.done(rf.url, t.print)
			}
		}
	}()
	res := result{path: t.path}
	if t.skip != "" {
		res.status, res.detail = Skip, t.skip
		return res
	}
	tp := r.render(t.path, t.print)
	if tp.status != "" {
		res.status, res.detail = tp.status, tp.detail
		return res
	}
	for _, rf := range t.refs {
		rp := r.render(rf.url, t.print)
		if rp.status != "" {
			res.status, res.detail = rp.status, rp.detail
			return res
		}
		f, ok := t.fuzzy[rf.url]
		if !ok {
			f = t.fuzzy[""]
		}
		// Mismatches must differ visibly: no difference is ignored.
		ignore := subpixel
		if rf.mismatch {
			ignore = 0
		}
		d, n := compare(tp.imgs, rp.imgs, t.pages, ignore)
		same := d >= 0 && d <= f.maxDiff && n <= f.maxPixels
		if rf.mismatch == same {
			res.status = Fail
			switch {
			case rf.mismatch:
				res.detail = "same as mismatch " + rf.url
			case d < 0:
				res.detail = fmt.Sprintf("%d pages, %d in %s", len(tp.imgs), len(rp.imgs), rf.url)
			default:
				res.detail = fmt.Sprintf("maxDifference=%d totalPixels=%d vs %s", d, n, rf.url)
			}
			if saveDir != "" && !rf.mismatch {
				saveDiff(saveDir, t.path, tp.imgs, rp.imgs)
			}
			return res
		}
	}
	res.status = Pass
	return res
}

// saveDiff writes the test, the reference and their differences side by
// side (first page only).
func saveDiff(dir, p string, a, b []*image.RGBA) {
	ia, ib := a[0], b[0]
	w, h := ia.Rect.Dx(), max(ia.Rect.Dy(), ib.Rect.Dy())
	out := image.NewRGBA(image.Rect(0, 0, 3*w+20, h))
	for y := 0; y < h; y++ {
		for x := 0; x < 3*w+20; x++ {
			out.Set(x, y, color.RGBA{128, 128, 128, 255})
		}
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			ca, cb := ia.RGBAAt(x, y), ib.RGBAAt(x, y)
			if y < ia.Rect.Dy() {
				out.SetRGBA(x, y, ca)
			}
			if x < ib.Rect.Dx() && y < ib.Rect.Dy() {
				out.SetRGBA(w+10+x, y, cb)
			}
			d := color.RGBA{255, 255, 255, 255}
			if ca != cb {
				d = color.RGBA{255, 0, 0, 255}
			}
			out.SetRGBA(2*w+20+x, y, d)
		}
	}
	name := filepath.Join(dir, strings.ReplaceAll(p, "/", "__")+".png")
	f, err := os.Create(name)
	if err != nil {
		return
	}
	_ = png.Encode(f, out)
	_ = f.Close()
}

// ---------------------------------------------------------------- expectations

func readResults(name string) (map[string]result, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	out := map[string]result{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 2 {
			continue
		}
		r := result{path: parts[0], status: parts[1]}
		if len(parts) == 3 {
			r.detail = parts[2]
		}
		out[r.path] = r
	}
	return out, sc.Err()
}

func writeResults(name, header string, res []result) error {
	var b strings.Builder
	b.WriteString(header)
	for _, r := range res {
		b.WriteString(r.path + "\t" + r.status)
		if r.detail != "" {
			b.WriteString("\t" + strings.ReplaceAll(r.detail, "\n", " "))
		}
		b.WriteByte('\n')
	}
	return os.WriteFile(name, []byte(b.String()), 0o644)
}

// ---------------------------------------------------------------- main

func main() {
	wpt := flag.String("wpt", "", "root of a web-platform-tests checkout")
	dirs := flag.String("dirs", "css/css-page,css/css-break,css/CSS2,css/css-flexbox,css/css-text,css/css-sizing,css/css-images,css/css-multicol",
		"comma-separated directories (or test files) to run, from the WPT root")
	engineName := flag.String("engine", "weasyprint-go", "engine: weasyprint-go or weasyprint")
	bin := flag.String("bin", "", "command of the engine (default: weasyprint-go builds ./cmd/weasyprint; weasyprint runs\nWeasyPrint's Python module in worker processes)")
	jobs := flag.Int("j", 0, "parallel renderings (default: number of CPUs)")
	timeout := flag.Duration("timeout", 60*time.Second, "timeout of a rendering")
	resultsFile := flag.String("results", "", "write the results to this file")
	expectFile := flag.String("expect", "", "expectations (a results file): report the tests whose status changed")
	update := flag.Bool("update", false, "write the statuses of the tests run into the -expect file")
	saveDir := flag.String("save-failures", "", "write images of failing tests (test, reference, differences) to this directory")
	limit := flag.Int("limit", 0, "run only the first N tests (for trying)")
	memMB := flag.Int("mem", 2048, "memory limit of a rendering process in MB (0: none)")
	xhtmlMode := flag.String("xhtml", "html", "serve XHTML tests converted to HTML (html) or unchanged (raw)")
	flag.Parse()
	if *wpt == "" {
		fmt.Fprintln(os.Stderr, "wptrun: -wpt is required")
		os.Exit(2)
	}
	root, _ := filepath.Abs(*wpt)
	if *jobs <= 0 {
		*jobs = numCPU()
	}
	tmp, err := os.MkdirTemp("", "wptrun")
	if err != nil {
		fatal(err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	eng := engine{name: *engineName, timeout: *timeout, memKB: *memMB * 1024}
	switch {
	case *bin != "":
		eng.command = strings.Fields(*bin)
	case *engineName == "weasyprint-go":
		exe := filepath.Join(tmp, "weasyprint-go")
		build := exec.Command("go", "build", "-o", exe, "./cmd/weasyprint")
		build.Stderr = os.Stderr
		if err := build.Run(); err != nil {
			fatal(fmt.Errorf("building ./cmd/weasyprint (run from the repository root, or use -bin): %w", err))
		}
		eng.command = []string{exe}
	case *engineName == "weasyprint":
		script := filepath.Join(tmp, "weasyprint_worker.py")
		if err := os.WriteFile(script, workerScript, 0o644); err != nil {
			fatal(err)
		}
		eng.workers = make(chan *worker, *jobs)
		for i := 0; i < *jobs; i++ {
			w, err := startWorker(&eng, script)
			if err != nil {
				fatal(err)
			}
			defer func() { w.stop() }()
			eng.workers <- w
		}
	default:
		fatal(fmt.Errorf("unknown engine %q", *engineName))
	}

	// Tests.
	var tests []*test
	skipped := 0
	for _, d := range strings.Split(*dirs, ",") {
		d = strings.Trim(strings.TrimSpace(d), "/")
		if d == "" {
			continue
		}
		start := filepath.Join(root, filepath.FromSlash(d))
		_ = filepath.WalkDir(start, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if !isTestFile(rel) {
				return nil
			}
			if t, ok := loadTest(root, rel); ok {
				tests = append(tests, t)
				if t.skip != "" {
					skipped++
				}
			}
			return nil
		})
	}
	sort.Slice(tests, func(i, j int) bool { return tests[i].path < tests[j].path })
	if *limit > 0 && len(tests) > *limit {
		tests = tests[:*limit]
	}
	fmt.Fprintf(os.Stderr, "%d reftests (%d skipped), engine %s\n", len(tests), skipped, eng.name)

	// Server.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal(err)
	}
	srv := &http.Server{Handler: fileServer(root, *xhtmlMode == "html")}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	screenSS := filepath.Join(tmp, "screen.css")
	printSS := filepath.Join(tmp, "print.css")
	for path, css := range map[string]string{
		screenSS: "@page { size: 800px 600px; margin: 0 }\n",
		printSS:  "@page { size: 5in 3in; margin: 0.5in }\n",
	} {
		if err := os.WriteFile(path, []byte(css), 0o644); err != nil {
			fatal(err)
		}
	}
	r := &renderer{eng: eng, baseURL: "http://" + ln.Addr().String() + "/", tmp: tmp,
		screenSS: screenSS, printSS: printSS, cache: map[string]*cacheEntry{}}
	if *saveDir != "" {
		if err := os.MkdirAll(*saveDir, 0o755); err != nil {
			fatal(err)
		}
	}
	for _, t := range tests {
		if t.skip == "" {
			for _, rf := range t.refs {
				r.expect(rf.url, t.print)
			}
		}
	}

	results := make([]result, len(tests))
	var next, done atomic.Int64
	var wg sync.WaitGroup
	begin := time.Now()
	for w := 0; w < *jobs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1) - 1)
				if i >= len(tests) {
					return
				}
				results[i] = r.run(tests[i], *saveDir)
				if n := done.Add(1); n%200 == 0 {
					fmt.Fprintf(os.Stderr, "%d/%d (%s)\n", n, len(tests), time.Since(begin).Round(time.Second))
				}
			}
		}()
	}
	wg.Wait()

	summarize(results)
	if *resultsFile != "" {
		rev := "unknown"
		if out, err := exec.Command("git", "-C", root, "rev-parse", "--short", "HEAD").Output(); err == nil {
			rev = strings.TrimSpace(string(out))
		}
		header := fmt.Sprintf("# web-platform-tests %s reftests, engine %s, %s\n# test\tstatus\tdetail\n", rev, eng.name, time.Now().UTC().Format("2006-01-02"))
		if err := writeResults(*resultsFile, header, results); err != nil {
			fatal(err)
		}
	}
	if *expectFile != "" {
		exp, err := readResults(*expectFile)
		if err != nil {
			fatal(err)
		}
		changed := diffExpectations(exp, results)
		if *update {
			if err := updateExpectations(*expectFile, results); err != nil {
				fatal(err)
			}
		} else if changed > 0 {
			os.Exit(1)
		}
	}
}

func numCPU() int {
	n := 2
	if b, err := exec.Command("nproc").Output(); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && v > 0 {
			n = v
		}
	}
	return n
}

// fileServer serves the WPT root, with the content types of XHTML tests,
// or XHTML converted to HTML.
func fileServer(root string, convert bool) http.Handler {
	fsrv := http.FileServer(http.Dir(root))
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch path.Ext(req.URL.Path) {
		case ".xht", ".xhtml":
			if convert {
				data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path.Clean(req.URL.Path))))
				if err != nil {
					http.NotFound(w, req)
					return
				}
				if out, err := xhtmlToHTML(data); err == nil {
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = w.Write(out)
					return
				}
				// Not well-formed or another charset: unchanged.
			}
			w.Header().Set("Content-Type", "application/xhtml+xml")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		}
		fsrv.ServeHTTP(w, req)
	})
}

var voidElements = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true, "param": true, "source": true,
	"track": true, "wbr": true}

var xmlPrefixes = map[string]string{
	"http://www.w3.org/1999/xlink":         "xlink",
	"http://www.w3.org/XML/1998/namespace": "xml",
	"xml":                                  "xml",
	"http://www.w3.org/2000/xmlns/":        "xmlns",
	"xmlns":                                "xmlns",
}

// xhtmlToHTML parses an XHTML document as XML and writes it as HTML: CDATA
// sections become text, empty elements get end tags (except void ones),
// and entities are expanded.
func xhtmlToHTML(data []byte) ([]byte, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.AutoClose = xml.HTMLAutoClose
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(charset string, in io.Reader) (io.Reader, error) {
		if strings.EqualFold(charset, "utf-8") || strings.EqualFold(charset, "us-ascii") {
			return in, nil
		}
		if strings.EqualFold(charset, "iso-8859-1") || strings.EqualFold(charset, "windows-1252") {
			b, err := io.ReadAll(in)
			r := make([]rune, len(b))
			for i, c := range b {
				r[i] = rune(c)
			}
			return strings.NewReader(string(r)), err
		}
		return nil, fmt.Errorf("charset %s", charset)
	}
	var out bytes.Buffer
	out.WriteString("<!DOCTYPE html>")
	var stack []string
	raw := func() bool {
		return len(stack) > 0 && (stack[len(stack)-1] == "style" || stack[len(stack)-1] == "script")
	}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			out.WriteString("<" + name)
			for _, a := range t.Attr {
				an := a.Name.Local
				if p, ok := xmlPrefixes[a.Name.Space]; ok {
					an = p + ":" + an
				}
				if an == "xmlns" || strings.HasPrefix(an, "xmlns:") {
					continue
				}
				if an == "xml:lang" {
					an = "lang"
				}
				out.WriteString(" " + an + `="` + html.EscapeString(a.Value) + `"`)
			}
			out.WriteString(">")
			stack = append(stack, name)
		case xml.EndElement:
			name := t.Name.Local
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			if !voidElements[name] {
				out.WriteString("</" + name + ">")
			}
		case xml.CharData:
			if raw() {
				out.Write(t)
			} else {
				out.WriteString(html.EscapeString(string(t)))
			}
		case xml.Comment:
			out.WriteString("<!--" + string(t) + "-->")
		}
	}
	return out.Bytes(), nil
}

func summarize(results []result) {
	type counts map[string]int
	byDir := map[string]counts{}
	total := counts{}
	for _, r := range results {
		parts := strings.Split(r.path, "/")
		dir := parts[0]
		if len(parts) > 2 {
			dir = parts[0] + "/" + parts[1]
		}
		if byDir[dir] == nil {
			byDir[dir] = counts{}
		}
		byDir[dir][r.status]++
		total[r.status]++
	}
	var names []string
	for d := range byDir {
		names = append(names, d)
	}
	sort.Strings(names)
	line := func(name string, c counts) {
		run := c[Pass] + c[Fail] + c[Error] + c[Timeout]
		pct := 0.0
		if run > 0 {
			pct = 100 * float64(c[Pass]) / float64(run)
		}
		fmt.Printf("%-22s %6d %6d %6d %6d %6d %6.1f%%\n", name, c[Pass], c[Fail], c[Error], c[Timeout], c[Skip], pct)
	}
	fmt.Printf("%-22s %6s %6s %6s %6s %6s %7s\n", "directory", "pass", "fail", "error", "tmout", "skip", "pass%")
	for _, d := range names {
		line(d, byDir[d])
	}
	line("total", total)
}

func diffExpectations(exp map[string]result, results []result) int {
	changed := 0
	var fixed, broken []string
	for _, r := range results {
		e, ok := exp[r.path]
		if !ok {
			fmt.Printf("NEW\t%s\t%s\n", r.path, r.status)
			continue
		}
		if e.status == r.status {
			continue
		}
		changed++
		line := fmt.Sprintf("%s\t%s -> %s\t%s", r.path, e.status, r.status, r.detail)
		if r.status == Pass {
			fixed = append(fixed, line)
		} else {
			broken = append(broken, line)
		}
	}
	for _, l := range fixed {
		fmt.Println("FIXED\t" + l)
	}
	for _, l := range broken {
		fmt.Println("REGRESSED\t" + l)
	}
	fmt.Printf("%d fixed, %d regressed\n", len(fixed), len(broken))
	return changed
}

// updateExpectations replaces the statuses of the tests run in an
// expectations file, keeping its header and the other tests.
func updateExpectations(name string, results []result) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	status := map[string]string{}
	for _, r := range results {
		status[r.path] = r.status
	}
	var b strings.Builder
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if p, _, ok := strings.Cut(line, "\t"); ok && !strings.HasPrefix(line, "#") {
			if st, ok := status[p]; ok {
				line = p + "\t" + st
				seen[p] = true
			}
		}
		b.WriteString(line + "\n")
	}
	for _, r := range results {
		if !seen[r.path] {
			b.WriteString(r.path + "\t" + r.status + "\n")
		}
	}
	return os.WriteFile(name, []byte(b.String()), 0o644)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "wptrun:", err)
	os.Exit(1)
}
