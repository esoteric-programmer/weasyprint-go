# WeasyPrint-Go

A Go reimplementation of [WeasyPrint](https://weasyprint.org/): a visual
rendering engine for HTML and CSS that turns web documents into
print-quality PDF files.

* **Pure Go, zero dependencies.** Only the standard library is used: HTML
  parsing, the CSS engine, OpenType font parsing and subsetting, text
  layout, image decoding and PDF generation are all implemented here.
  `go build` works anywhere without cgo, Pango, Cairo or Python.
* **Same algorithms as WeasyPrint.** Box generation, margin collapsing,
  line strut / `vertical-align` handling, table and page layout follow
  WeasyPrint's implementation, and the default user-agent stylesheet is
  WeasyPrint's own. Output is validated by rendering a corpus of
  documents with both engines and comparing word positions and pixels.
* **Fast.** A 79-page book renders in about 0.3 s.

## Install

```sh
go install github.com/esoteric-programmer/weasyprint-go/cmd/weasyprint@latest
```

## Command line

```sh
weasyprint input.html output.pdf
weasyprint https://example.com/ page.pdf
weasyprint -s extra.css -p report.html report.pdf
weasyprint --page-size "A5 landscape" flyer.html flyer.pdf
cat doc.html | weasyprint -u ./assets/ - - > doc.pdf
```

Options (the same as WeasyPrint's CLI, plus `--page-size` and
`--hyphenation`):

| Option | Meaning |
| --- | --- |
| `-s`, `--stylesheet FILE` | Apply a user stylesheet (repeatable) |
| `-m`, `--media-type TYPE` | Media type for `@media` (default `print`) |
| `-u`, `--base-url URL` | Base for relative URLs |
| `-e`, `--encoding ENC` | Input character encoding |
| `-p`, `--presentational-hints` | Follow HTML presentational hints (`align`, `bgcolor`, `width`…) |
| `--page-size SIZE` | Page size of all pages, overriding the document's CSS: a CSS `size` value such as `A4`, `A5 landscape`, `letter`, `210mm 297mm` (not in WeasyPrint, where `-s` with `@page { size: … }` does the same) |
| `--hyphenation-patterns LANG=FILE` | Hyphenation patterns added to the built-in ones of a language (user patterns win for the same letters): a TeX file with `\patterns{…}` (and `\hyphenation{…}`), a Hunspell `.dic` file or a pattern list (may be repeated: later files win) |
| `--hyphenation-exceptions LANG=FILE` | Hyphenation exceptions (`as-so-ciate`; a word without hyphens is never hyphenated) added to the built-in ones of a language; for words in both, the user's points are used (may be repeated: for a word in several files, the last file wins) |
| `--hyphenation-replace LANG` | User patterns replace the built-in patterns and exceptions of the language instead of extending them (may be repeated) |
| `--hyphenation-min LANG=LEFT,RIGHT` | Minimum characters before and after a hyphen for a language (`\lefthyphenmin`, `\righthyphenmin`; may be repeated) |
| `--hyphenation PATTERNS` | Built-in hyphenation patterns: `tex` (default, LaTeX's patterns, see below) or `pyphen` (the Hunspell patterns WeasyPrint uses) |
| `-a`, `--attachment FILE` | Attach a file to the PDF (repeatable) |
| `--attachment-relationship REL` | Relationship of the attachment at the same position (`Source`, `Data`, `Alternative`, `Supplement`, `Unspecified`…), for PDF/A-3 |
| `--pdf-variant VARIANT` | `pdf/a-1b`, `pdf/a-2b`, `pdf/a-3b`, `pdf/a-2u`, `pdf/a-3u`, `pdf/a-4u`, `pdf/a-1a`, `pdf/a-2a`, `pdf/a-3a`, `pdf/a-4e`, `pdf/a-4f`, `pdf/ua-1`, `pdf/ua-2`, `pdf/x-1a`, `pdf/x-3`, `pdf/x-4`, `pdf/x-5g` |
| `--pdf-version VERSION` | PDF version (default 1.7, or the variant's) |
| `--pdf-identifier ID` | PDF file identifier |
| `--pdf-tags` | Tagged PDF, for accessibility |
| `--pdf-forms` | Interactive form fields for inputs, selects, textareas and buttons |
| `--xmp-metadata FILE` | XML added to the XMP metadata (repeatable) |
| `--custom-metadata` | Store other `<meta>` elements in the PDF metadata |
| `--output-intent INTENT` | `srgb`, `device-cmyk` or the name of an `@color-profile` rule |
| `--optimize-images` | Accepted: other images than JPEG are always compressed losslessly, and JPEG images are kept unchanged (WeasyPrint re-encodes them at quality 75) |
| `-j`, `--jpeg-quality Q` | Re-encode JPEG images with this quality (0–95) |
| `-D`, `--dpi DPI` | Maximum resolution of embedded images |
| `--compression-level N` | zlib level of compressed PDF streams, 1 (fastest) to 9 (smallest, WeasyPrint's level); 5 by default |
| `--full-fonts` | Embed whole fonts instead of subsets |
| `--hinting` | Keep hinting in embedded fonts |
| `-c`, `--cache-folder DIR` | Store downloaded resources for later renderings |
| `-t`, `--timeout SECONDS` | Timeout of HTTP requests (default 10) |
| `--allowed-protocols LIST` | Comma-separated URL schemes that may be fetched |
| `--no-http-redirects` | Don't follow HTTP redirects |
| `--fail-on-http-errors` | Abort on any HTTP error |
| `--uncompressed-pdf` | Don't compress PDF streams |
| `-v` / `-d` / `-q` | Verbose warnings / debug messages / quiet |
| `-i`, `--info` / `--version` | Print system information / the version |

## Library

```go
import weasyprint "github.com/esoteric-programmer/weasyprint-go"

doc, err := weasyprint.HTMLFromFile("invoice.html")
if err != nil {
	log.Fatal(err)
}
err = doc.WritePDFFile("invoice.pdf", &weasyprint.Options{
	Stylesheets: []*weasyprint.CSS{
		weasyprint.CSSFromString(`@page { size: Letter; margin: 2cm }`, ""),
	},
})
```

Other entry points: `HTMLFromString(source, baseURL)`, `HTMLFromBytes`,
`HTMLFromReader`, `HTMLFromURL`, `CSSFromFile`, `CSSFromURL`.
`Options.DefaultPageSize` sets the size of pages whose size the document
doesn't set (A4 otherwise); `weasyprint.PageSize("A5 landscape")` converts
a CSS page size for it. `Options.Hyphenation` selects the
built-in hyphenation patterns (`HyphenationTeX`, the default, or
`HyphenationPyphen`); `Options.HyphenationRules` adds user-defined
patterns and exceptions per language, from files or from memory, to the
built-in ones. The rules are layers applied in order, so that a program
can combine, for instance, its own built-in list, the user's global
configuration and a document's configuration: for each language (rules
for "de" also apply to "de-CH"), a later layer wins for the same
exception word, the same pattern letters and the limits, and keeps the
entries of the earlier layers it doesn't redefine; `Replace` drops the
built-in patterns and the earlier layers.
For debugging, `weasyprint.HyphenateWord(word, lang, opts)` returns how
`hyphens: auto` hyphenates a word with these options: the positions
(character offsets), the hyphenated word ("Sil-ben-tren-nung"), the
patterns used, the limits of `hyphenate-limit-chars: auto` and whether
the word is an exception.
`HTML.Render(opts)` returns a `*Document` with page sizes and metadata,
which can then be written with `Document.WritePDF(w)` (or
`WritePDFWithOptions` with other PDF options).

The PDF options of the command line are in `Options.PDFOptions`
(embedded, so `opts.Variant = "pdf/a-3b"`, `opts.Tags = true`,
`opts.Attachments = []weasyprint.Attachment{{URL: "data.xml",
Relationship: "Data"}}`…), plus `Zoom`. A custom `URLFetcher` can be set
on `HTML` to control how stylesheets, images and fonts are loaded;
`weasyprint.NewURLFetcher(weasyprint.FetcherOptions{...})` returns the
default fetcher with a timeout, allowed protocols, redirects, HTTP error
handling and a cache folder.

## Paper size

The page size comes from CSS, as in WeasyPrint: `@page { size: A4 }`
(the default), `@page { size: letter landscape }`, `@page { size: 210mm
297mm }`, or different sizes for `:first`, `:left`/`:right` and named
pages. The named sizes are WeasyPrint's: A0–A10, B0–B10, C0–C10,
JIS-B0–JIS-B10, letter, legal and ledger, each optionally `portrait` or
`landscape`. Without touching the document, use `--page-size` (or a
stylesheet with `-s`), or `Options.DefaultPageSize` in the library.

## Performance

Measured on 39 test documents (1 to 79 pages, text, tables, columns,
flex, footnotes, SVG, many scripts and fonts) against WeasyPrint 70.0 on
the same machine:

| | WeasyPrint | WeasyPrint-Go | Speed-up (median) |
| --- | --- | --- | --- |
| CLI, one process per document | 47.3 s | 4.5 s | 11× |
| Library, warm process | 12.4 s | 1.7 s | 6× |
| 79-page book (CLI) | 2.9 s | 0.44 s | 6.5× |
| Peak memory, 79-page book | 87 MB | 74 MB | |

The system font scan, the fontconfig configuration and parsed fonts are
cached per process (and refreshed when font directories change), so
rendering many documents from one program only pays for them once.
Rendering is safe from several goroutines.

Work that can run in parallel uses all CPUs (`GOMAXPROCS`): images
are decoded in parallel before layout, and images and PDF streams are
compressed in parallel when the PDF is written. Fetching stays serial,
so a `URLFetcher` is never called concurrently by one render, and the
output is the same bytes whatever the number of CPUs. Streams are
compressed at zlib level 5 rather than WeasyPrint's level 9: photos
compress to the same size about twice as fast, text streams are about
9% larger. Choose another level with `--compression-level` or
`PDFOptions.CompressionLevel`.

Paragraphs with `text-wrap-style: pretty` keep the widths of measured
lines and the ratings of break points while the paragraph is broken
into lines, and the width of the hyphenation character is measured once
per text item. On the benchmarks below (2 CPUs) this release went from:

| Benchmark | Before | After |
| --- | --- | --- |
| 24 photos, 800×600 PNG | 2.05 s | 1.10 s |
| 24 charts, 1600×1000 PNG | 2.89 s | 0.78 s |
| 60 justified German paragraphs, `hyphens: auto`, `pretty` | 4.04 s | 0.23 s |
| the same paragraphs, `auto` | 0.32 s | 0.15 s |

## Supported features

**HTML**: tolerant HTML5-style parsing (implied tags, tables, entities,
encodings), `<base>`, `<style>` and `<link rel=stylesheet>` with media
queries, `<img>`, `<object>`, `<embed>`, inline `<svg>`, metadata from
`<title>`/`<meta>` (title, author, description, keywords, generator,
dates, language), presentational hints (opt-in).

**CSS syntax and cascade**: full CSS Syntax 3 tokenizer, selectors level 4
(combinators, attribute selectors with `i`/`s`, structural pseudo-classes,
`:nth-child(An+B of S)`, `:not()`, `:is()`, `:where()`, `:has()`,
`:lang()`), `::before`, `::after`, `::marker`, `::first-letter` (inline or
floated), `::first-line`, `!important`, origins and
specificity, custom properties and `var()`, `calc()`/`min()`/`max()`/
`clamp()` (also mixing lengths and percentages), CSS nesting (`&`),
`@media`, `@import` (with `layer()`), `@supports`, `@layer` (ordered like
WeasyPrint), `@font-face`, `@counter-style`, `@page`. As in WeasyPrint,
`@container` and `@scope` rules are ignored.

**Values**: all absolute and font-relative units (`ex`, `ch`, `ic`, `lh`
and their root variants measured on the fonts like WeasyPrint), viewport
units (relative to the page area of the first page; `pvw`, `pvh`... to its
page box), colors
(named, hex, `rgb()`, `hsl()`, `hwb()`, `lab()`, `lch()`, `oklab()`,
`oklch()`, `color()` with predefined color spaces or `@color-profile`,
`device-cmyk()`, `light-dark()` with `color-scheme`, `currentColor`,
system colors; Lab, CMYK and ICC colors are written in their own PDF
color spaces),
linear/radial/repeating gradients (with color hints and transparency),
`attr()`, counters and
`counter()`/`counters()` with all predefined counter styles.

**Layout**
* Block layout with margin collapsing, `margin-break`, `box-sizing`,
  min/max sizes, `overflow` clipping, `clip`, `text-overflow: ellipsis`,
  `line-clamp` (`max-lines`, `continue: discard`, `block-ellipsis`),
  `box-shadow`, `border-image`, `mask-border`, `box-decoration-break`.
* `mask-image` and the other `mask-*` properties (images and gradients,
  alpha and luminance masks; layers are always added, `mask-composite`
  and references to SVG masks are not supported). Masks are PDF soft
  masks: gradients stay vector graphics.
* `filter` with all filter functions (not `url()`), without rasterizing
  text and vector graphics: the color functions (`brightness()`,
  `contrast()`, `grayscale()`, `hue-rotate()`, `invert()`, `saturate()`,
  `sepia()`) change the colors written to the PDF file and the pixels of
  images, and `drop-shadow()` draws the element a second time in the
  color of the shadow. `blur()` and blurred drop shadows only work on
  raster images (`<img>`) without background, border and box shadow;
  elsewhere they are ignored with a warning. Gradients are filtered at
  their color stops, and colors in other color spaces (such as CMYK)
  become RGB.
* Logical properties (`margin-block`, `padding-inline`, `inset-inline`,
  `inline-size`, `border-block-*`, logical radii…), resolved with
  `direction`.
* Inline layout: line breaking (UAX #14 style; the words of Thai, Lao,
  Khmer and Burmese text, written without spaces, are found with ICU's
  dictionaries and break engines, like in browsers), bidirectional text
  (UAX #9, `direction`, `dir`), Arabic shaping (joining forms, lam-alef),
  `white-space`,
  `text-align` including `justify`, `text-indent`, `letter-spacing`,
  `word-spacing`, `text-transform` (full Unicode case mappings, "ß" →
  "SS", and WeasyPrint's Greek, Turkish, Azerbaijani, Lithuanian and
  Dutch tailorings; in German, "ß" → "ẞ" when the font has the capital
  sharp s, also for emulated small caps), soft hyphens, automatic
  hyphenation
  (`hyphens: auto` with the `lang` attribute, `hyphenate-character`,
  `hyphenate-limit-chars`, `hyphenate-limit-zone`; LaTeX's patterns for
  about 70 languages are built in, see below), `overflow-wrap`,
  `word-break`, `tab-size`, all `vertical-align` values, inline blocks.
* OpenType shaping with GSUB, GPOS and GDEF, following HarfBuzz's model
  for Latin, Greek, Cyrillic and other simple scripts and for Arabic:
  the default features (`ccmp`, `locl`, `rlig`, `liga`, `clig`, `calt`,
  `rclt`, `kern`, `mark`, `mkmk`, `curs`, `dist`, automatic fractions…)
  for the script and language, `font-feature-settings`,
  `font-variant-ligatures`/`-position`/`-caps`/`-numeric`/`-alternates`/
  `-east-asian`, `font-kerning`, `font-language-override`, and the
  `font-variant` and `font-feature-settings` descriptors of `@font-face`.
  Code ligatures (Fira Code, JetBrains Mono…) work through `calt`. Small
  caps without `smcp` are emulated like Pango does.
* Variable fonts (TrueType and CFF2): `font-weight`, `font-stretch`,
  italic and the optical size (`font-optical-sizing`) set the `wght`,
  `wdth`, `ital`/`slnt` and `opsz` axes, then `font-variation-settings`;
  avar, gvar, CFF2 blends, HVAR, MVAR, feature variations and GDEF/GPOS
  variation deltas are applied, and a static instance is embedded
  (TrueType outlines identical to fontTools' instancer on the tested
  fonts; CFF2 fonts become CID-keyed CFF fonts without hints). Unlike
  WeasyPrint, weights between named instances (`font-weight: 650`) are
  drawn at that weight, and italic uses the `slnt` axis when there is no
  `ital` axis.
* Combining marks in decomposed text (accents stored as separate
  characters, as in macOS file names): characters are composed when the
  font has the precomposed glyph and decomposed when it hasn't, marks are
  attached with GPOS mark-to-base/mark-to-mark positioning or, for fonts
  without GPOS, placed around the base with its glyph extents. A base and
  its marks form one cluster for line breaking, hyphenation, spacing and
  text extraction.
* Floats and `clear`; relative, absolute and fixed positioning
  (fixed boxes repeat on every page); `z-index` stacking.
* Lists with inside and outside markers.
* Tables: automatic and fixed layout, `colspan`/`rowspan`, separated and
  collapsed borders, captions, `border-spacing`, repeated
  `thead`/`tfoot` on every page.
* Flexbox (direction, wrap, grow/shrink/basis, alignment, gaps, order).
  The margins of flex items never collapse. Items with an auto
  `min-width` (`min-height` in column containers) are not smaller than
  their automatic minimum size: the smaller of their specified size and
  the min-content size of their content (0 for scroll containers), so
  `width: 5cm; flex: 0 0 0` gives the width of the longest word, up to
  5cm. Items of a column container
  with an auto width are as wide as their content unless they are
  stretched. A column container taller than the page is paginated as a
  block when its height is auto; with a definite height, it keeps its
  flex layout (alignment, absolutely positioned children) and is cut
  into pages between items, an item that does not fit moving to the next
  page with the content after it.
* Grid (template rows/columns with `fr`, `minmax()`, `repeat()`,
  `auto-fill`, named areas, line placement and spans, auto-placement,
  gaps, alignment, `place-self`; `subgrid` is accepted and laid out as
  `none`, like WeasyPrint).
* Multi-column layout with balancing, column rules and
  `column-span: all`.
* `transform` (2D) and `opacity`.
* `aspect-ratio` (not supported by WeasyPrint): the auto width or height
  of blocks, floats, inline blocks, absolutely positioned boxes, flex and
  grid items and containers is given by the other size, transferring
  the min and max sizes; with `min-width`/`min-height: auto`, the size is
  not smaller than the content (unless the box clips it). It also
  overrides the natural ratio of images.

**Paged media**: `@page` with `size` (named sizes, orientation),
margins, `:first`/`:left`/`:right`/`:blank`/`:nth()` and named pages
(`page` property), the 16 page-margin boxes, `counter(page)` and
`counter(pages)`, `break-before/after/inside` (incl. `left`/`right`/
`recto`/`verso` with blank pages), `orphans`/`widows`, `string-set` and
`string()`, running elements (`position: running()` / `element()`),
`leader()`, `target-counter()`, `target-counters()`, `target-text()`,
footnotes (`float: footnote`, `::footnote-call`, `::footnote-marker`,
the `footnote` counter, the `@footnote` area, `footnote-display`,
`footnote-policy`), `bleed` (PDF `TrimBox` and `BleedBox`) and crop and
cross `marks`.

**PDF output**: embedded and subset fonts (TrueType and CFF, including
CID-keyed CJK fonts) with `ToUnicode` maps for text extraction, JPEG
pass-through, PNG/GIF with alpha, internal and external links,
named destinations, bookmarks (`bookmark-level`, `bookmark-label`,
`bookmark-state`), document information dictionary and XMP metadata,
PDF/A, PDF/UA and PDF/X variants (see below), tagged PDF, form fields, attachments
(`<link rel=attachment>`, `<a rel=attachment>`, `--attachment`), output
intents (`srgb` or `@color-profile`), compressed object streams.

PDF/X files are only valid with an output intent, the ICC profile of the
printing condition, given by a rule such as `@color-profile device-cmyk {
src: url(profile.icc) }`. RGB colors and images are not converted to
CMYK: use `device-cmyk()` colors and CMYK images. A missing output
intent, RGB content that doesn't match it, and transparency in PDF/X-1a
and PDF/X-3 files are reported as errors by the command line (and passed
to `Options.Warn`); the file is written anyway.

**Images**: PNG, JPEG, GIF, BMP (including RLE and bit fields), TIFF
(uncompressed, PackBits, LZW, Deflate, JPEG, CCITT Group 3/4 fax; strips
or tiles; 1 to 16 bits; palette, gray, RGB, CMYK, alpha), WebP (lossy,
lossless, alpha, first frame of animations; decoded exactly like
libwebp) and SVG (shapes, paths, text, gradients, patterns, markers,
masks, the `feOffset` and `feBlend` filters (the ones WeasyPrint
supports), `use`/`symbol`, nested `svg`, clip paths, transforms (with
`transform-origin` and CSS transform functions), `<style>` (including
`@font-face` rules), `<image>`, `tspan` with `x`/`y`/`dx`/`dy` lists and
per-chunk `text-anchor`, gradients with `spreadMethod`, `fr` and stop
opacities), with
`object-fit`/`object-position`, `image-resolution` and
`image-orientation` (EXIF orientation of JPEG, PNG and WebP images).
An SVG image with a `viewBox` but no `width` or `height` has an
intrinsic ratio but no intrinsic size: with an auto width and height it
is as wide as a block in normal flow (the containing block's width minus
its margins, borders and padding) and its height follows the ratio; an
absolutely positioned one fills the room between its offsets.
The rarer formats read by Pillow are decoded too: JPEG 2000 (JP2 and
codestreams), ICO, CUR, DIB, ICNS, TGA, PBM/PGM/PPM/PFM, PCX, DCX, SGI,
Sun raster, QOI, XBM, XPM, PSD (composite image), DDS (BC1–BC7,
uncompressed), BLP, FTEX, FLI/FLC (first frame), PhotoCD, MSP, IM, IMT,
FITS, SPIDER, GBR, McIdas, PIXAR, XV thumbnails and IPTC; gzip-compressed
images such as SVGZ files are decompressed. AVIF and WMF will not be
supported.

**EPS images** (and other PostScript files with a `%%BoundingBox`, also
with a DOS EPS header) are run by a built-in PostScript interpreter
(`internal/ps`, LanguageLevel 3) and embedded as vector graphics: paths,
clipping, all color spaces (Indexed, Separation and DeviceN through their
tint transforms, CIE and ICC spaces as device colors), images and stencil
masks (JPEG data is embedded as is), shadings of all types, tiling and
shading patterns, filters (ASCIIHex, ASCII85, RunLength, LZW, Flate, DCT,
CCITTFax, SubFile) and fonts: Type 1 (eexec, flex, hint replacement,
seac), Type 3, Type 42, composite fonts (FMapType 2, 4, 5, 9 with CMaps)
with CIDFontType 0 and 2 descendants. Fonts the program uses without
embedding them (`/Helvetica findfont`) are taken from the system: the
URW base 35 fonts for the standard names, then fontconfig families
(glyph names go through the Adobe Glyph List). Like Pillow, the
intrinsic size is the bounding box at one pixel per point (or the
`%ImageData` size of Photoshop files). The interpreter was tested on the
EPS files of TeX Live and on EPS files made by dvips, matplotlib, cairo
and pdftops (levels 2 and 3) from PDF files, compared with the PDF
files.

**Fonts**: system fonts are discovered in the usual directories of Linux,
macOS and Windows (plus `WEASYPRINT_FONT_PATH`) and matched with the CSS
font matching algorithm. Like Pango, family lists are expanded with the
system's fontconfig rules (aliases, generic families, metric-compatible
substitutes, `<dir>` font directories), and per-character fallback
follows the same order, by script and language; elsewhere a built-in
table is used. Color emoji fonts (CBDT/PNG, like Noto Color Emoji) are
drawn as images. As in WeasyPrint, bold and italic are not synthesized.
`@font-face` supports TTF, OTF, TTC, WOFF and WOFF2 (including
collections) sources and `local()`.

## Differences from WeasyPrint and limitations

Supported by WeasyPrint (through Pango, HarfBuzz and Pillow) but not
here:

* Text: the complex shapers of Indic, Southeast Asian and other scripts
  (their reordering and syllable-based features; the OpenType features
  of their fonts are applied like for simple scripts),
  hyphenation that changes letters (Hungarian "asz-szony"; see
  "Hyphenation that changes letters" below).

Not planned (WeasyPrint supports them, but they will not be implemented):

* Images: AVIF (it needs an AV1 decoder) and WMF (Pillow only reads it
  with external programs).
* PDF: the `debug` variant of `--pdf-variant` (link annotations on every
  id).

EPS images differ on purpose: WeasyPrint gets them from Pillow, which
has Ghostscript render them at 72 dpi on an opaque white background (and
fails without Ghostscript); here they are vector graphics on a
transparent background. Limitations of the interpreter: `strokepath` keeps
the path instead of its outline, the masks of masked images (ImageType 3)
are ignored, `restore` restores the graphics state but not the changes
made to dictionaries and strings, the escape mappings of composite fonts
(FMapType 3, 7, 8) are approximated and SubsVector mappings (FMapType 6)
are not supported, and fonts that
are neither embedded nor found on the system are replaced by Helvetica,
Times or Courier (Ghostscript uses Courier).

`--optimize-images` behaves differently on purpose: WeasyPrint re-encodes
JPEG images with Pillow's default quality (75, or `--jpeg-quality`), which
makes them smaller but loses quality despite the option's description.
Here JPEG images are kept unchanged; other images are always compressed
losslessly, with or without the option.

Supported here but ignored by WeasyPrint (documents using them render
differently): media features in `@media` (WeasyPrint only checks media
types), `@supports`, `display: contents`, `text-shadow`, gradients with
two positions per color stop, `fit-content`/`min-content`/`max-content`
widths, `overflow: clip`, `word-break: keep-all`,
`white-space: break-spaces`, `unicode-bidi`, line breaks between the
words of Lao, Khmer and Burmese text, `place-items`/
`place-content`, grid templates with named areas, the `:required`,
`:optional`, `:read-only`, `:read-write`, `:placeholder-shown`,
`:default` and `:indeterminate` selectors, `filter`, `mask-image`, the
`--page-size`
option, gzip-compressed (SVGZ) images, WOFF2 font collections, the
functions of `font-variant-alternates` (`stylistic()`, `styleset()`,
`character-variant()`, `swash()`, `ornaments()`, `annotation()`) with
`@font-feature-values`.

`text-wrap-style: pretty` (and `text-wrap`, `text-wrap-mode`,
`hyphenate-limit-lines`), ignored by WeasyPrint, breaks lines like TeX
within a window of three lines: each possible break is rated by the
stretching or shrinking of its spaces (justified lines may shrink them by
up to a ninth of an em, ragged lines have a 2em flexible margin like
`\raggedright`), with demerits for hyphens, consecutive hyphens, changes
of tightness, a hyphen on the last line of a page and very short last
lines. Lines that would be too loose are only used when nothing better
fits, and then the usual break is taken: unlike TeX without `\sloppy`,
text never runs out of its box. `text-wrap-style: balance` gives the
lines of short blocks (up to 10 lines, e.g. headings) equal lengths.

With `word-break: break-all` or `overflow-wrap: anywhere`, a line is
broken between two letters only when no space or hyphenation point fits
in it, with greedy and pretty wrapping alike, like WeasyPrint does;
these breaks still count for min-content widths. CSS Text leaves the
priority of break opportunities to the user agent, but says that
prioritizing word separators "is not expected" with break-all, and that
hyphenation is not applied with it: here, as in WeasyPrint, words
are still hyphenated with `hyphens: auto`. For `overflow-wrap:
anywhere` this is what the specification requires (earlier versions of
WeasyPrint-Go broke such text anywhere).

A combining mark drawn with another font than its base is placed on the
base here, and a grapheme cluster (a letter and its marks, or a
precomposed letter the preferred font can draw decomposed) is drawn with
a single font when one can draw it whole: Pango chooses a font for each
character, so that WeasyPrint draws marks missing from the base's font
as spacing characters next to it.

German text uses the capital sharp s "ẞ" (U+1E9E, part of German
orthography since 2017) for "ß" in uppercase and emulated small caps when
the primary font has the glyph; WeasyPrint, like Unicode's case mapping
and browsers, always writes "SS". Fonts without "ẞ" and other languages
get "SS" here too.

Thai words are found with ICU's dictionary, like in browsers; Pango
(and so WeasyPrint) uses libthai's dictionary, so Thai lines sometimes
break at other places.

Hyphenation differs on purpose. WeasyPrint uses the Hunspell patterns of
Pyphen for every language; here languages use TeX's patterns from
hyph-utf8 by default, as LaTeX does, with their exception lists and
minimum fragment lengths (about 70 languages, listed in
`internal/hyphen/tex/README.md`; a few with GPL-only patterns keep
Pyphen's): for German
the experimental patterns of dehyph-exptl (2024-02-28), which babel loads
with `\babelprovide[hyphenrules=ngerman-x-latest]{ngerman}` (reformed
spelling for `de`, `de-DE`, `de-AT`, `de-CH`…; traditional spelling for
`de-1901`, and the Swiss variant for `de-CH-1901`), and for English
Knuth's and Kuiken's American patterns (`en`, `en-US`) or the British
ones (`en-GB`, `en-AU`, `en-NZ`…) with their exception lists. They avoid
wrong breaks such as "Urin-stinkt", "Staub-ecken" or "Druck-e-r-zeug-nis"
(ambiguous compound joints are not hyphenated at all, like in LaTeX). With
`hyphenate-limit-chars: auto` (the default), TeX's minimum fragment
lengths are used: 2 letters before and after the hyphen in German, 2
before and 3 after in English, with no other minimum word length (Pyphen
uses 5 letters per word, 2 before and 2 after). `--hyphenation pyphen`
(`Options.Hyphenation`) restores WeasyPrint's hyphenation for all
languages.

### Hyphenation that changes letters

Some orthographies change the letters of a word when it is hyphenated.
None of these changes are implemented yet: such words are only broken
where no letter changes (or, in Pyphen mode, not at the affected joint).

| Language | Change at the break | Example |
|---|---|---|
| Hungarian | long double digraphs (ssz, ggy, nny, tty, lly, ccs, zzs, ddz…) are written in full on both sides | asszony → asz-szony, meggyes → megy-gyes |
| Catalan | the middle dot of "l·l" is dropped | col·lecció → col-lecció |
| Dutch | the diaeresis is dropped; some diminutives change | ideeën → idee-en, cafeetje → café-tje |
| Norwegian (Bokmål, Nynorsk) | a consonant dropped in compounds comes back | busstasjon → buss-stasjon |
| Swedish | the same | glasskål → glass-skål |
| German, traditional spelling (before 1996) | "ck" → "k-k"; a dropped third consonant comes back | Zucker → Zuk-ker, Schiffahrt → Schiff-fahrt |

The reformed German spelling (`de`) has no such changes: "ck" is kept
together ("Zu-cker") and triple consonants are always written
("Schifffahrt"). Czech, Slovak, Polish, Portuguese and Croatian repeat a
hyphen at the start of the next line when a line is broken at a hyphen
("česko-" / "-slovenský"), which changes no letter and is not implemented
either.

The data available:

* Pyphen's Hunspell dictionaries (and so WeasyPrint) have nonstandard
  patterns (`pattern/replacement,start,cut`) only for Hungarian (about
  2,700) and Catalan (2: `l·l` and `ŀl`); not for Dutch, Norwegian,
  Swedish or German. Here, Pyphen mode skips these patterns.
* TeX's patterns cannot change letters at all: LaTeX uses babel
  shorthands typed in the text (`"ck`, `"ff` for traditional German) or
  engine extensions, and hyph-utf8's Hungarian, Catalan, Dutch, Norwegian
  and Swedish patterns only give positions. dehyph-exptl's traditional
  German patterns (`de-1901`) therefore never break "ck".

Implementing it would mean applying Pyphen's Hungarian and Catalan
replacements (correctly, unlike WeasyPrint, see below), writing rule
lists for Dutch, Norwegian and Swedish, and an opt-in "ck" → "k-k" for
traditional German. The replacement also has to change the text of the
line (and its PDF text) on both sides of the break.

The output was compared with WeasyPrint 70 page by page. The remaining
differences come from WeasyPrint bugs that are intentionally not
reproduced:

* Images, where Pillow decodes differently: 16-bit gray PNM, FITS and
  McIdas samples are clipped (most images turn white) instead of scaled;
  floating point images (PFM, FITS, SPIDER) cannot be embedded; Lab PSD
  files are not converted to RGB; the transparency masks of 24-bit
  cursors are ignored; XBM bitmaps are inverted (set bits are the black
  foreground); XPM files with transparent colors fail; icons with
  several images of the largest size use the one with fewest colors;
  16-bit TGA colors are not fully expanded and their attribute bit is
  inverted; negative BC6H values become white. JPEG 2000 images decoded
  with the 9/7 wavelet can differ from OpenJPEG by one level on a few
  pixels (rounding).
* With `word-break: break-all`, lines can start with closing
  punctuation ("foo (buzz)" / ", bar"), which CSS forbids; with
  `overflow-wrap: anywhere` or `break-word`, the emergency break avoids
  such positions here when the word can break elsewhere.
* Glyph widths are written rounded and the correction is truncated, so
  glyphs drift from their laid-out positions (up to 0.5/1000 em each).
* Tab stops are 2.4% too wide (`tab-size: 100px` gives 102.4px).
* `groove`/`ridge`/`inset`/`outset` colors are nearly black (RGB values
  between 0 and 1 are written as percentages).
* Footnotes that fit are often moved to the next page (a floating-point
  comparison without tolerance in the footnote area).
* Leaving a named page for the unnamed one does not break the page (the
  empty page name is taken as "no change").
* Margins of multi-column containers do not collapse with their
  siblings, unlike other block formatting contexts.
* Column balancing overshoots the minimal height, and columns on later
  pages keep top margins at column breaks.
* Overlapping text with many floats, row-spanning cells keeping padding
  from rows moved to the next page, short flex items moved to the last
  page of a fragmented flex line, footnotes called from absolutely
  positioned boxes being lost.
* The automatic minimum size of flex items ignores `overflow` (items with
  `overflow: hidden` keep their content's width), and in column
  containers it is the height of one line whatever the content.
* A `column-reverse` flex container with a definite height taller than
  the page and three items never finishes rendering; with
  `flex-direction: column`, absolutely positioned children of such a
  container are lost.
* Outside list markers are placed at the top of the item instead of on
  the baseline of its first line, and flex items are painted in reverse
  order in some cases.
* Files without a charset are decoded as Windows-1252 even when they are
  valid UTF-8, and inline SVG text does not inherit fonts from the
  document.
* With `word-break: break-all`, lines are broken as if a hyphen was
  added at the end (Pango reserves its width) although none is drawn.
* Gradients with three or more stops are not interpolated linearly: a
  default color hint at 50% of the whole gradient line is used for every
  segment instead of the middle of each segment.
* Repeating gradients whose stops are all at the same position are
  painted with the average color of the stops; here, like in browsers
  (and web-platform-tests), with the last color.
* `text-transform: capitalize` uppercases digraphs such as "ǆ" instead of
  using their titlecase form ("ǅ"; "ß" gives "Ss", not "SS").
* The `cap` unit is the advance width of "O" instead of the cap height.
* Hungarian hyphenation drops a letter where a long double consonant is
  split: "asszony" is broken as "asz-" / "zony" instead of "asz-" /
  "szony".
* Glyph offsets (combining marks attached by GPOS, superscript
  positioning) are converted from Pango units with a factor of 1/1000
  instead of 1/1024, so marks are moved 2.4% too far from their pen
  position (about 0.1pt for an accent at 18pt).
* With emulated small caps, a glyph keeps the text of its first use in
  the PDF without ActualText, so the extracted text can have the wrong
  case ("CapS" for "Caps"); here, the glyphs stand for their capital and
  the original text is given as ActualText.
* `::first-line` styles are applied again to the first line of every
  page a paragraph continues on, override the styles of the elements on
  the line (and of `::first-letter`), and a floated first letter is
  overlapped by the first line.
* `max-lines` is applied without `continue: discard` (it only applies to
  boxes that discard their overflow).
* Logical properties win over physical ones regardless of the declaration
  order; `clip: rect()` with `auto` values swaps the sides, and
  `place-self` is ignored.
* `image-orientation` angles rotate counterclockwise, and the image cache
  ignores the orientation (an image keeps the first orientation used).
* `color()` values in `display-p3`, `a98-rgb`, `prophoto-rgb`, `rec2020`
  and `srgb-linear` are used as sRGB values without conversion;
  `@color-profile` colors are written so that some viewers show them
  black, and a profile without `components` makes WeasyPrint crash.
* `border-image` with a gradient is painted black; `repeat` tiles are not
  centered; regions are not scaled down when opposite widths overlap.
* `mask-border` also masks the content drawn after the element (the mask
  is never removed); SVG masks are not applied to groups, and elements
  with a `maskContentUnits="objectBoundingBox"` mask disappear.
* An absolutely positioned SVG image with only a `viewBox` and a `left`
  offset gets an arbitrary tiny size.
* SVG patterns ignore `x`/`y` and are aligned on the bounding box even in
  `userSpaceOnUse`; strokes painted with patterns are drawn as thin dashed
  lines; marker angles are averaged without wrapping (wrong for turns
  near 180°).
* Page-margin boxes with an auto width are never wider than their
  max-content width: the free space of a page side is not shared between
  them, so a header in `@top-left` with a border or background is only
  as wide as its text instead of filling the width of the page.
* With asymmetric `bleed`, the PDF `MediaBox` uses the top bleed at the
  bottom (and the reverse), cropping the page.
* Floats and absolutely positioned boxes split across pages lose their
  remaining parts when the in-flow content ends on an earlier page (no
  page is added for them).
* `::marker` rules setting `content` (such as `li::marker { content: "→ " }`)
  make WeasyPrint crash.

## Architecture

| Package | Role | WeasyPrint equivalent |
| --- | --- | --- |
| `weasyprint` (root) | Public API, stylesheet collection, presentational hints | `__init__.py`, `html.py` |
| `cmd/weasyprint` | Command line tool | `__main__.py` |
| `internal/html` | HTML tokenizer and tree builder | html5lib |
| `internal/css` | Tokenizer, parser, selectors, cascade, computed values, counter styles, UA stylesheet | `css/`, tinycss2, cssselect2 |
| `internal/fonts` | OpenType parsing, system font library and matching, TrueType/CFF subsetting | fontconfig, fontTools |
| `internal/text` | Font selection and fallback, runs, spacing, small caps emulation, line break opportunities | Pango |
| `internal/otl` | OpenType shaping: normalization, GSUB, GPOS, GDEF, kern table, fallback mark positioning | HarfBuzz |
| `internal/unorm` | Unicode canonical (de)composition and combining classes | GLib, HarfBuzz |
| `internal/hyphen` | Hyphenation patterns (Liang's algorithm, TeX and Hunspell patterns) | Pyphen |
| `internal/bidi` | Unicode bidirectional algorithm and Arabic joining data | FriBidi |
| `internal/layout` | Box generation and anonymous boxes, block/inline/float/table/flex/grid/column/absolute/page layout | `formatting_structure/`, `layout/` |
| `internal/draw` | Painting order, backgrounds, borders, text, images, SVG, links and bookmarks | `draw/`, `svg/`, `pdf/` |
| `internal/pdf` | Low-level PDF objects and content streams | pydyf |
| `internal/images` | Image decoding (BMP, TIFF, WebP decoders; VP8/VP8L from golang.org/x/image) and SVG parsing | `images.py`, Pillow |
| `internal/fetch` | URL resolution and fetching (`file:`, `data:`, `http(s):`) | `urls.py` |

## Development

```sh
go test ./...
go vet ./... && golangci-lint run ./...    # both pass with their default checks
go test -run '^$' -bench . -benchtime 3x   # speed of images and line breaking
go test -race -run 'Prefetch|Deterministic|Concurrent' . ./internal/images ./internal/otl
WEASYPRINT_GO_DEBUG=1 weasyprint doc.html out.pdf   # dump the laid-out box tree
WEASYPRINT_GO_CPUPROFILE=cpu.prof weasyprint doc.html out.pdf
```

### WeasyPrint's drawing tests

`tools/wpdrawtests` runs the 667 drawing tests of WeasyPrint's own test
suite (`tests/draw` of the WeasyPrint 70 source distribution) with this
engine, rasterizing with Poppler instead of Ghostscript. With
`WPGO_COMPARE=1`, each page is compared with WeasyPrint's own rendering
(both rasterized the same way) instead of the expected pixels, and both
images are written to `tests/draw/results`:

```sh
go build -o /tmp/wpdraw ./tools/wpdrawtests
cd weasyprint-70.0
WPGO_COMPARE=1 WPGO_BIN=/tmp/wpdraw PYTHONPATH=/path/to/weasyprint-go/tools/wpdrawtests \
  pytest -p plugin tests/draw -q -p no:cacheprovider
```

### web-platform-tests

`tools/wptrun` runs the CSS reftests of
[web-platform-tests](https://github.com/web-platform-tests/wpt), the test
suite shared by browser vendors: a test passes when it renders to the same
pixels as its reference page (within the tolerance of its
`<meta name=fuzzy>`). The pages are served by a local HTTP server,
rendered with the command line, rasterized with `pdftoppm` (Poppler) at 96
dpi without anti-aliasing at 4× the resolution and averaged down, and
compared, ignoring differences smaller than a quarter-pixel shift
(browsers snap boxes to whole pixels). Ordinary reftests are compared in
an 800×600 viewport (the first page of an 800×600px page without margins,
screen media); print reftests (`*-print.html`) on 5in×3in pages with
0.5in margins, all pages. Tests needing JavaScript, server substitutions
or manual checks are skipped, and XHTML tests are converted to HTML (both
engines parse them as HTML, which breaks their CDATA sections). Install
the Ahem font of WPT (`fonts/Ahem.ttf`) as a system font first.

```sh
git clone --depth 1 --filter=blob:none --sparse https://github.com/web-platform-tests/wpt.git ../wpt
git -C ../wpt sparse-checkout set css/css-page css/css-break css/CSS2 css/css-flexbox \
    css/css-text css/css-sizing css/css-images css/css-multicol css/support css/reference fonts images
go run ./tools/wptrun -wpt ../wpt -results results.txt \
    -expect tools/wptrun/expectations/weasyprint-go.txt   # report fixed and regressed tests
go run ./tools/wptrun -wpt ../wpt -dirs css/css-flexbox -save-failures /tmp/failures
go run ./tools/wptrun -wpt ../wpt -engine weasyprint -results weasyprint.txt
```

`tools/wptrun/expectations` holds the results of both engines (the WPT
revision is in their first line); after fixing a bug, refresh
`weasyprint-go.txt` with `-expect ... -update` (which only changes the
tests run).

Results with WPT 53fe64f3 (December 2026), WeasyPrint 70.0, tests
needing JavaScript excluded (757):

| Directory | Tests | WeasyPrint-Go | WeasyPrint | Only Go passes | Only WeasyPrint passes |
| --- | ---: | ---: | ---: | ---: | ---: |
| `css/CSS2` | 5933 | 4609 (78%) | 4472 (75%) | 207 | 70 |
| `css/css-break` | 1191 | 240 (20%) | 171 (14%) | 93 | 24 |
| `css/css-flexbox` | 958 | 593 (62%) | 588 (61%) | 75 | 70 |
| `css/css-images` | 425 | 228 (54%) | 107 (25%) | 129 | 8 |
| `css/css-multicol` | 404 | 130 (32%) | 119 (29%) | 21 | 10 |
| `css/css-page` | 223 | 98 (44%) | 114 (51%) | 17 | 33 |
| `css/css-sizing` | 572 | 240 (42%) | 138 (24%) | 109 | 7 |
| `css/css-text` | 1452 | 920 (63%) | 717 (49%) | 223 | 20 |
| total | 11158 | 7058 (63%) | 6426 (58%) | 874 | 242 |

Browsers pass most of these tests; many failures of both engines are
features they do not support (vertical writing modes, `contain`,
`text-wrap: balance` in browsers' way...), and print reftests expect pages created by overflowing
absolutely positioned boxes, which neither engine does. WeasyPrint does
not finish 54 tests in 20 seconds (fragmented grid and flex containers,
floats and `box-decoration-break: clone` among them).

## License

BSD 3-Clause, like WeasyPrint. The user agent and presentational hints
stylesheets in `internal/css/ua` come from WeasyPrint (see
`internal/css/ua/LICENSE.weasyprint`), and the layout algorithms follow
WeasyPrint's implementation. The hyphenation dictionaries in
`internal/hyphen/dictionaries` come from Pyphen (LibreOffice/Hunspell
patterns) and keep their own licenses, given in the README files next to
them (mostly LGPL/MPL/GPL tri-licenses); the TeX patterns in
`internal/hyphen/tex` come from hyph-utf8 and dehyph-exptl (MIT, LPPL,
LGPL, BSD and other permissive licenses, per language; see
`internal/hyphen/tex/README.md` and the header files there). The VP8 and VP8L decoders in
`internal/images/vp8` and `internal/images/vp8l` come from
golang.org/x/image (BSD 3-Clause, The Go Authors), and the sRGB profile
in `internal/draw` is the International Color Consortium's
`sRGB2014.icc`, freely redistributable. The Brotli static dictionary and
tables in `internal/brotli` come from the Brotli reference implementation
(MIT, see `internal/brotli/LICENSE`); the language tag table in
`internal/otl` comes from HarfBuzz (Old MIT, see
`internal/otl/LICENSE.harfbuzz`); the BC6H/BC7 partition and bit
layout tables in `internal/images/bc_tables.go` come from Pillow
(MIT-CMU license); the glyph name table of `internal/ps` is generated from
the Adobe Glyph List (BSD 3-Clause, see `internal/ps/LICENSE.agl`); the
Thai, Lao, Khmer and Burmese word lists in `internal/text/dictionaries`
and the break engine ported from them in `internal/text/dictbreak.go`
come from ICU (Unicode License V3, with BSD-style notices for the Lao and
Burmese lists, see `internal/text/dictionaries/LICENSE`).
