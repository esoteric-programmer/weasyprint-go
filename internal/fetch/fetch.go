// Package fetch implements URL resolution and the default URL fetcher,
// supporting file:, data:, http: and https: URLs.
package fetch

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Result is the result of fetching a URL.
type Result struct {
	Data        []byte
	MimeType    string
	Encoding    string // charset, if known
	RedirectURL string // final URL after redirects
}

// Fetcher fetches the resource at the given absolute URL.
type Fetcher func(url string) (*Result, error)

// UserAgent is sent with HTTP requests.
const UserAgent = "WeasyPrint-Go (https://github.com/esoteric-programmer/weasyprint-go)"

// Timeout for HTTP requests.
var Timeout = 10 * time.Second

// Options configure a URL fetcher, like the arguments of WeasyPrint's
// URLFetcher.
type Options struct {
	// Timeout of HTTP requests (default 10 seconds).
	Timeout time.Duration
	// AllowedProtocols are the URL schemes that may be fetched (all when
	// empty).
	AllowedProtocols []string
	// NoRedirects disables following HTTP redirects.
	NoRedirects bool
	// FailOnErrors makes HTTP errors fatal: they are reported to
	// OnFatal.
	FailOnErrors bool
	OnFatal      func(error)
	// CacheDir stores fetched HTTP resources, reused on later fetches.
	CacheDir string
}

// Default is the default URL fetcher.
func Default(rawURL string) (*Result, error) { return fetchWith(rawURL, &Options{}) }

// New returns a fetcher with the given options.
func New(opts Options) Fetcher {
	return func(u string) (*Result, error) { return fetchWith(u, &opts) }
}

func fetchWith(rawURL string, o *Options) (*Result, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "" {
		scheme = "file"
	}
	if len(o.AllowedProtocols) > 0 {
		allowed := false
		for _, p := range o.AllowedProtocols {
			if strings.EqualFold(strings.TrimSpace(p), scheme) {
				allowed = true
			}
		}
		if !allowed {
			return nil, fmt.Errorf("URI uses disallowed protocol: %s", rawURL)
		}
	}
	switch scheme {
	case "data":
		return fetchData(rawURL)
	case "file":
		path := u.Path
		if u.Scheme == "" {
			path = rawURL
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(path)))
		mt, params, _ := mime.ParseMediaType(mt)
		return &Result{Data: data, MimeType: mt, Encoding: params["charset"], RedirectURL: rawURL}, nil
	case "http", "https":
		if r := readCache(o.CacheDir, rawURL); r != nil {
			return r, nil
		}
		timeout := o.Timeout
		if timeout <= 0 {
			timeout = Timeout
		}
		client := &http.Client{Timeout: timeout}
		if o.NoRedirects {
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		}
		req, err := http.NewRequest("GET", rawURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", UserAgent)
		resp, err := client.Do(req)
		if err != nil {
			if o.FailOnErrors && o.OnFatal != nil {
				o.OnFatal(err)
			}
			return nil, err
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode >= 300 {
			err := fmt.Errorf("HTTP %d for %s", resp.StatusCode, rawURL)
			if o.FailOnErrors && o.OnFatal != nil {
				o.OnFatal(err)
			}
			return nil, err
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		mt, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		r := &Result{Data: data, MimeType: mt, Encoding: params["charset"], RedirectURL: resp.Request.URL.String()}
		writeCache(o.CacheDir, rawURL, r)
		return r, nil
	}
	return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
}

func cachePath(dir, rawURL string) string {
	sum := sha256.Sum256([]byte(rawURL))
	return filepath.Join(dir, hex.EncodeToString(sum[:]))
}

func readCache(dir, rawURL string) *Result {
	if dir == "" {
		return nil
	}
	data, err := os.ReadFile(cachePath(dir, rawURL))
	if err != nil {
		return nil
	}
	var r Result
	if json.Unmarshal(data, &r) != nil {
		return nil
	}
	return &r
}

func writeCache(dir, rawURL string, r *Result) {
	if dir == "" {
		return
	}
	if data, err := json.Marshal(r); err == nil && os.MkdirAll(dir, 0o755) == nil {
		_ = os.WriteFile(cachePath(dir, rawURL), data, 0o644) // the cache is optional
	}
}

func fetchData(raw string) (*Result, error) {
	rest := strings.TrimPrefix(raw, "data:")
	comma := strings.IndexByte(rest, ',')
	if comma < 0 {
		return nil, errors.New("invalid data: URL")
	}
	meta, payload := rest[:comma], rest[comma+1:]
	isBase64 := false
	if strings.HasSuffix(strings.ToLower(meta), ";base64") {
		isBase64 = true
		meta = meta[:len(meta)-7]
	}
	if meta == "" {
		meta = "text/plain;charset=US-ASCII"
	}
	mt, params, _ := mime.ParseMediaType(meta)
	var data []byte
	if isBase64 {
		p := percentDecode(payload)
		p = strings.Map(func(r rune) rune {
			if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
				return -1
			}
			return r
		}, p)
		var err error
		data, err = base64.StdEncoding.DecodeString(p)
		if err != nil {
			data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(p, "="))
			if err != nil {
				return nil, err
			}
		}
	} else {
		data = []byte(percentDecode(payload))
	}
	return &Result{Data: data, MimeType: mt, Encoding: params["charset"], RedirectURL: raw}, nil
}

// percentDecode decodes the %XX escapes of s, keeping invalid ones as
// they are (like the URL standard's percent-decoding).
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	unhex := func(c byte) (byte, bool) {
		switch {
		case c >= '0' && c <= '9':
			return c - '0', true
		case c >= 'a' && c <= 'f':
			return c - 'a' + 10, true
		case c >= 'A' && c <= 'F':
			return c - 'A' + 10, true
		}
		return 0, false
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if ok1 && ok2 {
				out = append(out, hi<<4|lo)
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}
	return string(out)
}

// Resolve resolves a possibly relative URL against a base URL.
func Resolve(base, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return base
	}
	if strings.HasPrefix(ref, "data:") {
		return ref
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	if r.IsAbs() || base == "" {
		return ref
	}
	b, err := url.Parse(base)
	if err != nil {
		return ref
	}
	return b.ResolveReference(r).String()
}

// PathToURL converts a filesystem path into a file:// URL.
func PathToURL(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	if fi, err := os.Stat(abs); err == nil && fi.IsDir() && !strings.HasSuffix(abs, "/") {
		abs += "/"
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	return u.String()
}

// EnsureURL turns a string that may be a path into a URL.
func EnsureURL(s string) string {
	if s == "" {
		return ""
	}
	if u, err := url.Parse(s); err == nil && len(u.Scheme) > 1 {
		return s
	}
	return PathToURL(s)
}
