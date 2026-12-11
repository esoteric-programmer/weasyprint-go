// Command wpdrawtests renders an HTML file like WeasyPrint's test suite
// does (with its user agent stylesheet), for tools/wpdrawtests/plugin.py,
// which runs WeasyPrint's drawing tests with WeasyPrint-Go.
//
//	wpdrawtests -ua tests_ua.css input.html output.pdf
package main

import (
	"flag"
	"fmt"
	"os"

	weasyprint "github.com/esoteric-programmer/weasyprint-go"
)

func main() {
	ua := flag.String("ua", "", "user agent stylesheet replacing the built-in one")
	flag.Parse()
	if flag.NArg() != 2 {
		fmt.Fprintln(os.Stderr, "usage: wpdrawtests [-ua file.css] input.html output.pdf")
		os.Exit(2)
	}
	h, err := weasyprint.HTMLFromFile(flag.Arg(0))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	opts := &weasyprint.Options{Warn: func(string) {}}
	if *ua != "" {
		if opts.UserAgentStylesheet, err = weasyprint.CSSFromFile(*ua); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := h.WritePDFFile(flag.Arg(1), opts); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
