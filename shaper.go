// Package gpdfshaper implements gpdf's font.Shaper with go-text/typesetting,
// a pure-Go HarfBuzz port with the Unicode Bidi Algorithm. It gives gpdf
// contextual forms, ligatures, mark positioning, kerning and bidirectional
// reordering for complex scripts such as Arabic, Hebrew and the Indic
// scripts.
//
//	doc := gpdf.NewDocument(
//	    gpdf.WithFont("Amiri", amiri),
//	    gpdf.WithDefaultFont("Amiri", 12),
//	    template.WithShaper(gpdfshaper.New()),
//	)
package gpdfshaper

import (
	"bytes"
	"crypto/sha256"
	"sync"
	"unicode"

	"github.com/go-text/typesetting/bidi"
	"github.com/go-text/typesetting/di"
	gtfont "github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
	"github.com/gpdf-dev/gpdf/pdf/font"
	"golang.org/x/image/math/fixed"
)

// Shaper shapes text with go-text/typesetting. It is safe for concurrent
// use and should be shared between documents: parsed fonts are cached.
//
// The zero value is not usable; create a Shaper with [New].
type Shaper struct {
	onError func(key string, err error)

	mu sync.RWMutex
	// byData finds a parsed font from the identity of the data slice, so
	// that the common case (the same slice on every call) costs one map
	// lookup. It is cleared when it grows past maxDataAliases, which
	// bounds memory when a caller reloads font files for every document.
	byData map[dataID]*gtfont.Font
	// byHash finds a parsed font from the content of the data, so that a
	// reloaded copy of a font file is not parsed again.
	byHash map[[sha256.Size]byte]*gtfont.Font

	pool sync.Pool // *state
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

// Option configures a [Shaper].
type Option func(*Shaper)

// WithErrorHandler sets a function called when a font cannot be parsed.
// The face is then skipped; text falls to the next face, and nothing is
// drawn when no face is left. font.Shaper has no error return, so this is
// the only way to learn about such a failure. The handler may be called
// from several goroutines.
func WithErrorHandler(fn func(key string, err error)) Option {
	return func(s *Shaper) { s.onError = fn }
}

// New returns a Shaper.
func New(opts ...Option) *Shaper {
	s := &Shaper{
		byData: map[dataID]*gtfont.Font{},
		byHash: map[[sha256.Size]byte]*gtfont.Font{},
	}
	s.pool.New = func() any { return &state{faces: map[*gtfont.Font]*gtfont.Face{}} }
	for _, opt := range opts {
		opt(s)
	}
	return s
}

var _ font.Shaper = (*Shaper)(nil)

// state holds the go-text objects that are not safe for concurrent use.
// Each Shape call takes one from the pool.
type state struct {
	hb    shaping.HarfbuzzShaper
	seg   shaping.Segmenter
	para  bidi.Paragraph
	faces map[*gtfont.Font]*gtfont.Face
}

func (st *state) face(f *gtfont.Font) *gtfont.Face {
	face, ok := st.faces[f]
	if !ok {
		face = gtfont.NewFace(f)
		st.faces[f] = face
	}
	return face
}

// fontmap picks, for each rune, the first face that has a glyph for it.
// Runes no face covers go to the first face, which draws its .notdef glyph.
type fontmap []*gtfont.Face

func (fm fontmap) ResolveFace(r rune) *gtfont.Face {
	for _, f := range fm {
		if _, ok := f.NominalGlyph(r); ok {
			return f
		}
	}
	return fm[0]
}

// Shape implements font.Shaper. It splits the line into runs of one
// direction, script and face, shapes each run with HarfBuzz and returns the
// runs in visual order. Distances are in font design units.
func (s *Shaper) Shape(text string, faces []font.ShapeFace, dir font.Direction) []font.GlyphRun {
	if text == "" || len(faces) == 0 {
		return nil
	}
	st := s.pool.Get().(*state)
	defer s.pool.Put(st)

	// Faces that fail to parse are skipped; index keeps the position of
	// each usable face in the caller's slice.
	var fm fontmap
	index := map[*gtfont.Font]int{}
	for i, f := range faces {
		parsed := s.font(f)
		if parsed == nil {
			continue
		}
		if _, dup := index[parsed]; dup {
			continue
		}
		index[parsed] = i
		fm = append(fm, st.face(parsed))
	}
	if len(fm) == 0 {
		return nil
	}

	runes := []rune(text)
	rtl := baseRTL(runes, dir)
	base, bidiBase, baseLevel := di.DirectionLTR, bidi.LeftToRight, bidi.Level(0)
	if rtl {
		base, bidiBase, baseLevel = di.DirectionRTL, bidi.RightToLeft, 1
	}

	inputs := st.seg.Split(shaping.Input{
		Text:      runes,
		RunEnd:    len(runes),
		Direction: base,
		Face:      fm[0],
	}, fm)

	// The segmenter returns runs in logical order and keeps only their
	// direction. Reordering needs the embedding levels (digits inside
	// Arabic are one level deeper than the Arabic around them), so run the
	// bidi algorithm again to get them. Both passes use the same base
	// direction, so every segmenter run lies inside one bidi run.
	bidiRuns := st.para.Segment(runes, bidiBase)
	levels := make([]bidi.Level, len(inputs))
	next := 0
	for i, in := range inputs {
		levels[i] = baseLevel
		for next < bidiRuns.NumRuns() && bidiRuns.Run(next).End <= in.RunStart {
			next++
		}
		if next < bidiRuns.NumRuns() {
			levels[i] = bidiRuns.Run(next).Level
		}
	}

	var out []font.GlyphRun
	for _, i := range visualOrder(levels) {
		in := inputs[i]
		// With a size of one em in font units, go-text returns distances
		// in font units (as 26.6 fixed point with a zero fraction).
		in.Size = fixed.I(int(in.Face.Upem()))
		shaped := st.hb.ShapeNoExtents(in)
		glyphs := convert(shaped, runes)
		if len(glyphs) == 0 {
			continue
		}
		face := index[in.Face.Font]
		if n := len(out); n > 0 && out[n-1].Face == face {
			out[n-1].Glyphs = append(out[n-1].Glyphs, glyphs...)
			continue
		}
		out = append(out, font.GlyphRun{Face: face, Glyphs: glyphs})
	}
	return out
}

// convert turns go-text glyphs, already in visual order, into gpdf glyphs.
// The text of each cluster goes to the cluster's first glyph in logical
// order (its base glyph); the other glyphs of the cluster carry no text.
func convert(shaped shaping.Output, runes []rune) []font.Glyph {
	rtl := shaped.Direction.Progression() == di.TowardTopLeft
	glyphs := make([]font.Glyph, len(shaped.Glyphs))
	for i := 0; i < len(shaped.Glyphs); {
		g := shaped.Glyphs[i]
		end := i + 1
		for end < len(shaped.Glyphs) && shaped.Glyphs[end].TextIndex() == g.TextIndex() {
			end++
		}
		for j := i; j < end; j++ {
			sg := shaped.Glyphs[j]
			glyphs[j] = font.Glyph{
				ID:       uint16(sg.GlyphID),
				XAdvance: sg.Advance.Round(),
				XOffset:  sg.XOffset.Round(),
				YOffset:  sg.YOffset.Round(),
			}
		}
		first := i
		if rtl {
			first = end - 1
		}
		from, to := g.TextIndex(), g.TextIndex()+g.RunesCount()
		if from >= 0 && to <= len(runes) && from < to {
			glyphs[first].Text = string(runes[from:to])
		}
		i = end
	}
	return glyphs
}

// visualOrder returns the indices of runs in visual order, left to right,
// from their embedding levels in logical order (Unicode Bidi rule L2): from
// the highest level down to the lowest odd level, every sequence of runs at
// that level or higher is reversed.
func visualOrder(levels []bidi.Level) []int {
	order := make([]int, len(levels))
	if len(levels) == 0 {
		return order
	}
	highest, lowestOdd := levels[0], bidi.Level(0)
	hasOdd := false
	for i, l := range levels {
		order[i] = i
		if l > highest {
			highest = l
		}
		if l%2 == 1 && (!hasOdd || l < lowestOdd) {
			lowestOdd, hasOdd = l, true
		}
	}
	if !hasOdd {
		return order
	}
	for level := highest; level >= lowestOdd; level-- {
		for i := 0; i < len(order); {
			if levels[order[i]] < level {
				i++
				continue
			}
			j := i
			for j < len(order) && levels[order[j]] >= level {
				j++
			}
			for a, b := i, j-1; a < b; a, b = a+1, b-1 {
				order[a], order[b] = order[b], order[a]
			}
			i = j
		}
	}
	return order
}

// rtlScripts are the right-to-left scripts in use today.
var rtlScripts = []*unicode.RangeTable{
	unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana,
	unicode.Nko, unicode.Samaritan, unicode.Mandaic, unicode.Adlam,
	unicode.Hanifi_Rohingya,
}

// baseRTL reports whether the base direction of the line is right to left.
// For font.DirectionAuto it is the direction of the first letter (rules P2
// and P3 of the Unicode Bidi Algorithm, without isolate handling); a line
// with no letter is left to right.
func baseRTL(runes []rune, dir font.Direction) bool {
	switch dir {
	case font.DirectionLTR:
		return false
	case font.DirectionRTL:
		return true
	}
	for _, r := range runes {
		if unicode.IsLetter(r) {
			return unicode.In(r, rtlScripts...)
		}
	}
	return false
}

// font returns the parsed font of a face, or nil when it cannot be parsed.
func (s *Shaper) font(f font.ShapeFace) *gtfont.Font {
	if len(f.Data) == 0 {
		return nil
	}
	id := dataID{key: f.Key, ptr: &f.Data[0], size: len(f.Data)}
	s.mu.RLock()
	parsed, ok := s.byData[id]
	s.mu.RUnlock()
	if ok {
		return parsed
	}

	hash := sha256.Sum256(f.Data)
	s.mu.Lock()
	defer s.mu.Unlock()
	parsed, ok = s.byHash[hash]
	if !ok {
		face, err := gtfont.ParseTTF(bytes.NewReader(f.Data))
		if err != nil {
			if s.onError != nil {
				s.onError(f.Key, err)
			}
		} else {
			parsed = face.Font
		}
		// A failure is cached too (as nil), so a bad font is parsed once.
		s.byHash[hash] = parsed
	}
	if len(s.byData) >= maxDataAliases {
		s.byData = map[dataID]*gtfont.Font{}
	}
	s.byData[id] = parsed
	return parsed
}
