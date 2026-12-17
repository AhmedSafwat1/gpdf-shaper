// Package gpdfshaper implements gpdf's font.Shaper with go-text/typesetting,
// a pure-Go HarfBuzz port with the Unicode Bidi Algorithm. It gives gpdf
// bidi level resolution, contextual forms, ligatures, mark positioning and
// kerning for complex scripts such as Arabic, Hebrew and the Indic scripts.
//
//	doc := template.New(
//	    template.WithFont("Amiri", amiri),
//	    template.WithDefaultFont("Amiri", 12),
//	    template.WithShaper(gpdfshaper.New()),
//	)
//
// Line breaking, font fallback and the visual reordering of runs are done
// by gpdf.
package gpdfshaper

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/di"
	gtfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"github.com/gpdf-dev/gpdf/pdf/font"
	"golang.org/x/image/math/fixed"
)

// Shaper shapes text with go-text/typesetting. It is safe for concurrent
// use and should be shared between documents: parsed fonts are cached.
//
// The zero value is not usable; create a Shaper with [New].
type Shaper struct {
	mu sync.RWMutex
	// byData finds a parsed font from the identity of the data slice, so
	// that the common case (the same slice on every call) costs one map
	// lookup. It is cleared when it grows past maxDataAliases, which
	// bounds memory when a caller reloads font files for every document.
	byData map[dataID]parsed
	// byHash finds a parsed font from the content of the data, so that a
	// reloaded copy of a font file is not parsed again.
	byHash map[[sha256.Size]byte]parsed

	pool sync.Pool // *state
}

// parsed is the result of parsing a font: the font or the parse error.
type parsed struct {
	font *gtfont.Font
	err  error
}

// maxDataAliases is the number of distinct font data slices remembered
// before the identity cache is cleared.
const maxDataAliases = 256

// dataID identifies a font data slice without reading its content.
type dataID struct {
	key  string
	ptr  *byte
	size int
}

// New returns a Shaper.
func New() *Shaper {
	s := &Shaper{
		byData: map[dataID]parsed{},
		byHash: map[[sha256.Size]byte]parsed{},
	}
	s.pool.New = func() any { return &state{faces: map[*gtfont.Font]*gtfont.Face{}} }
	return s
}

var _ font.Shaper = (*Shaper)(nil)

// state holds the go-text objects that are not safe for concurrent use.
// Each call takes one from the pool.
type state struct {
	hb    shaping.HarfbuzzShaper
	para  bidi.Paragraph
	faces map[*gtfont.Font]*gtfont.Face
	text  []rune
}

func (st *state) face(f *gtfont.Font) *gtfont.Face {
	face, ok := st.faces[f]
	if !ok {
		face = gtfont.NewFace(f)
		st.faces[f] = face
	}
	return face
}

// BidiLevels implements font.Shaper. It resolves the embedding level of
// each rune with the Unicode Bidi Algorithm up to rule L1, and the
// paragraph level (from the first strong character for DirectionAuto).
func (s *Shaper) BidiLevels(paragraph []rune, dir font.Direction) ([]uint8, uint8) {
	base := bidi.Neutral
	switch dir {
	case font.DirectionLTR:
		base = bidi.LeftToRight
	case font.DirectionRTL:
		base = bidi.RightToLeft
	}
	levels := make([]uint8, len(paragraph))
	st := s.pool.Get().(*state)
	defer s.pool.Put(st)

	// go-text does not report the paragraph level. Rule L1 gives trailing
	// whitespace the paragraph level, so it is read from a space appended
	// to the text; the space changes no other level, since the runes
	// before it that are whitespace at the end of the paragraph already
	// get the paragraph level.
	st.text = append(append(st.text[:0], paragraph...), ' ')
	runs := st.para.Segment(st.text, base)
	if runs.NumRuns() == 0 {
		if dir == font.DirectionRTL {
			return levels, 1
		}
		return levels, 0
	}
	var paraLevel uint8
	for i := 0; i < runs.NumRuns(); i++ {
		r := runs.Run(i)
		for j := r.Start; j < r.End; j++ {
			if j < len(levels) {
				levels[j] = uint8(r.Level)
			} else {
				paraLevel = uint8(r.Level)
			}
		}
	}
	return levels, paraLevel
}

// Shape implements font.Shaper. It splits the run by script, shapes each
// part with HarfBuzz using the whole paragraph as context, and returns the
// glyphs in visual order. Distances are in font design units.
func (s *Shaper) Shape(run font.ShapeRun) ([]font.Glyph, error) {
	if run.Start < 0 || run.End > len(run.Paragraph) || run.Start > run.End {
		return nil, fmt.Errorf("gpdfshaper: run [%d, %d) outside a paragraph of %d runes", run.Start, run.End, len(run.Paragraph))
	}
	if run.Start == run.End {
		return nil, nil
	}
	f, err := s.font(run.Face)
	if err != nil {
		return nil, err
	}
	st := s.pool.Get().(*state)
	defer s.pool.Put(st)
	face := st.face(f)

	dir := di.DirectionLTR
	rtl := run.Direction == font.DirectionRTL
	if rtl {
		dir = di.DirectionRTL
	}
	var lang language.Language
	if run.Language != "" {
		lang = language.NewLanguage(run.Language)
	}

	parts := splitScripts(run.Paragraph, run.Start, run.End)
	shaped := make([][]font.Glyph, len(parts))
	n := 0
	for i, p := range parts {
		out := st.hb.ShapeNoExtents(shaping.Input{
			Text:      run.Paragraph,
			RunStart:  p.start,
			RunEnd:    p.end,
			Direction: dir,
			Face:      face,
			// With a size of one em in font units, go-text returns
			// distances in font units.
			Size:     fixed.I(int(f.Upem())),
			Script:   p.script,
			Language: lang,
		})
		glyphs := make([]font.Glyph, len(out.Glyphs))
		for j, g := range out.Glyphs {
			glyphs[j] = font.Glyph{
				ID:       uint16(g.GlyphID),
				Cluster:  g.TextIndex(),
				XAdvance: g.Advance.Round(),
				XOffset:  g.XOffset.Round(),
				YOffset:  g.YOffset.Round(),
			}
		}
		shaped[i] = glyphs
		n += len(glyphs)
	}

	// Parts are in logical order; in a right-to-left run the last one is
	// drawn first.
	glyphs := make([]font.Glyph, 0, n)
	for i := range shaped {
		if rtl {
			i = len(shaped) - 1 - i
		}
		glyphs = append(glyphs, shaped[i]...)
	}
	return glyphs, nil
}

// part is a range of a run in a single script.
type part struct {
	start, end int
	script     language.Script
}

// splitScripts splits text[start:end] into parts of one script. Characters
// of the Common and Inherited scripts (spaces, digits, punctuation, marks)
// join the part before them, or the first part when they lead the run.
func splitScripts(text []rune, start, end int) []part {
	var parts []part
	cur := part{start: start, script: language.Common}
	for i := start; i < end; i++ {
		sc := language.LookupScript(text[i])
		if sc == language.Common || sc == language.Inherited || sc == cur.script {
			continue
		}
		if cur.script == language.Common {
			cur.script = sc // a leading Common part takes the first real script
			continue
		}
		cur.end = i
		parts = append(parts, cur)
		cur = part{start: i, script: sc}
	}
	cur.end = end
	return append(parts, cur)
}

// font returns the parsed font of a face. A font that cannot be parsed
// gives an error, every time it is used.
func (s *Shaper) font(f font.ShapeFace) (*gtfont.Font, error) {
	if len(f.Data) == 0 {
		return nil, fmt.Errorf("gpdfshaper: font %q has no data", f.Key)
	}
	id := dataID{key: f.Key, ptr: &f.Data[0], size: len(f.Data)}
	s.mu.RLock()
	p, ok := s.byData[id]
	s.mu.RUnlock()
	if !ok {
		hash := sha256.Sum256(f.Data)
		s.mu.Lock()
		p, ok = s.byHash[hash]
		if !ok {
			face, err := gtfont.ParseTTF(bytes.NewReader(f.Data))
			if err != nil {
				p.err = err
			} else {
				p.font = face.Font
			}
			// A failure is cached too, so a bad font is parsed once.
			s.byHash[hash] = p
		}
		if len(s.byData) >= maxDataAliases {
			s.byData = map[dataID]parsed{}
		}
		s.byData[id] = p
		s.mu.Unlock()
	}
	if p.err != nil {
		return nil, fmt.Errorf("gpdfshaper: parse font %q: %w", f.Key, p.err)
	}
	if p.font == nil {
		return nil, errors.New("gpdfshaper: no font")
	}
	return p.font, nil
}
