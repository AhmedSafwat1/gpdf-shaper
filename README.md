# gpdf-shaper

A text shaper for [gpdf](https://github.com/gpdf-dev/gpdf), built on
[go-text/typesetting](https://github.com/go-text/typesetting) (a pure-Go
HarfBuzz port with the Unicode Bidi Algorithm). No cgo.

gpdf maps each character to one glyph and draws left to right. That is not
enough for Arabic, Hebrew or the Indic scripts. This module adds:

- contextual forms and ligatures (joined Arabic letters, lam-alef, `fi`);
- mark positioning (tashkeel) and kerning;
- bidirectional reordering, including numbers and Latin inside Arabic;
- font fallback across the faces gpdf passes in.

## Status

**Experimental.** The shaping hook is not in a gpdf release yet. It is
being designed in [gpdf#55](https://github.com/gpdf-dev/gpdf/issues/55), and
the API will change. Until it lands, this module builds against the
reference branch from [gpdf#60](https://github.com/gpdf-dev/gpdf/pull/60).

Go applies `replace` directives only from the main module, so to try it you
need the same line in your own `go.mod`:

```
replace github.com/gpdf-dev/gpdf => github.com/AhmedSafwat1/gpdf v0.0.0-20261119164738-af55c71ea483
```

## Usage

```go
import (
    gpdfshaper "github.com/AhmedSafwat1/gpdf-shaper"
    "github.com/gpdf-dev/gpdf/template"
)

doc := template.New(
    template.WithFont("Amiri", amiri),
    template.WithFont("Roboto", roboto),
    template.WithDefaultFont("Amiri", 12),
    template.WithFallbackFonts("Roboto"), // for characters Amiri lacks
    template.WithShaper(gpdfshaper.New()),
)

doc.AddPage().AutoRow(func(r *template.RowBuilder) {
    r.Col(12, func(c *template.ColBuilder) {
        c.Text("رقم الفاتورة: INV-2026-1024", template.RTL(), template.AlignRight())
    })
})
```

Create one `Shaper` and share it between documents and goroutines. It caches
parsed fonts by content, so loading the font file again for each document
does not parse it again.

`font.Shaper` has no error return. A font that go-text cannot parse is
skipped, and its text falls to the next face. To hear about it:

```go
gpdfshaper.New(gpdfshaper.WithErrorHandler(func(key string, err error) {
    log.Printf("font %s: %v", key, err)
}))
```

A complete Arabic invoice is in [examples/invoice](examples/invoice):

```
go run ./examples/invoice
```

## Behaviour

- **Direction.** `template.RTL()` and `template.Direction(...)` set the base
  direction of a line. With the default (auto), the first letter decides; a
  line with no letter is left to right.
- **Reordering** follows the Unicode Bidi Algorithm. Some results surprise
  at first: `(15%)` in an Arabic line is drawn `(%15)`, as browsers do.
- **Fallback.** Each character uses the first face that has a glyph for it.
  A character no face covers is drawn with the `.notdef` glyph of the first
  face.
- **Units.** Advances and offsets are returned in font design units.

## Limits

- Only horizontal text.
- No font features, language or script options yet.
- Font collections (`.ttc`) are not supported; gpdf takes single TrueType
  files.
- Line breaking belongs to gpdf, not to this module.

## Tests

```
go test -race ./...
```

`TestHarfBuzzReference` compares glyph IDs, advances and offsets with
`hb-shape` from the C HarfBuzz library. It is skipped when `hb-shape` is not
installed (`brew install harfbuzz`, `apt install libharfbuzz-bin`).

## License

MIT, see [LICENSE](LICENSE). The fonts in [testdata](testdata) keep their
own licenses.
