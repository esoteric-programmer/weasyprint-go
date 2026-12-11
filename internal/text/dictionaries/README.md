# Word break dictionaries

Thai, Lao, Khmer and Burmese text has no spaces between words. Its line
break opportunities are found with these word lists, as in ICU (and so in
browsers), by `internal/text/dictbreak.go`, a port of ICU's
`dictbe.cpp` break engines.

The lists are ICU's `icu4c/source/data/brkitr/dictionaries/thaidict.txt`,
`laodict.txt`, `khmerdict.txt` and `burmesedict.txt` (ICU main branch,
December 2026), without their comment lines, one word per line, sorted
and gzip-compressed. They are under the Unicode License V3; the Lao and
Burmese lists also carry the BSD-style notices of their authors. See
`LICENSE`.

To update them, download the four files and run, for each one:

    grep -v '^\s*#' thaidict.txt | sed 's/^\xef\xbb\xbf//; s/\r$//; s/[ \t]*$//' |
        awk 'NF' | LC_ALL=C sort -u | gzip -9 -n > thai.txt.gz
