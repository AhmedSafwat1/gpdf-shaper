package gpdfshaper

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"

	gtfont "github.com/go-text/typesetting/font"
	"github.com/gpdf-dev/gpdf/pdf/font"
	"github.com/gpdf-dev/gpdf/template"
)

func load(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func amiri(t testing.TB) font.ShapeFace {
	return font.ShapeFace{Key: "Amiri", Data: load(t, "Amiri-Regular.ttf")}
}

func roboto(t testing.TB) font.ShapeFace {
	return font.ShapeFace{Key: "Roboto", Data: load(t, "Roboto-Regular.ttf")}
}

// shapeAll shapes a whole text as one run.
func shapeAll(t testing.TB, s *Shaper, text string, face font.ShapeFace, dir font.Direction) []font.Glyph {
	t.Helper()
	runes := []rune(text)
	glyphs, err := s.Shape(font.ShapeRun{Paragraph: runes, End: len(runes), Face: face, Direction: dir})
	if err != nil {
		t.Fatal(err)
	}
	return glyphs
}

// clusters returns the cluster index of each glyph.
func clusters(glyphs []font.Glyph) []int {
	var out []int
	for _, g := range glyphs {
		out = append(out, g.Cluster)
	}
	return out
}

// bidiCases are the cases sent to gpdf in gpdf-dev/gpdf#55, which drive
// gpdf's reordering tests. Here they check the levels.
var bidiCases = []struct {
	name      string
	text      string
	dir       font.Direction
	paraLevel uint8
	levels    []uint8
}{
	{"latin only", "abc", font.DirectionLTR, 0, []uint8{0, 0, 0}},
	{"arabic only, rtl", "ابت", font.DirectionRTL, 1, []uint8{1, 1, 1}},
	{"arabic only, auto", "ابت", font.DirectionAuto, 1, []uint8{1, 1, 1}},
	{"arabic only, forced ltr", "ابت", font.DirectionLTR, 0, []uint8{1, 1, 1}},
	{"number in arabic", "اب 12 ت", font.DirectionRTL, 1, []uint8{1, 1, 1, 2, 2, 1, 1}},
	{"latin in arabic", "اب cd ت", font.DirectionRTL, 1, []uint8{1, 1, 1, 2, 2, 1, 1}},
	{"arabic in latin", "ab جد ef", font.DirectionLTR, 0, []uint8{0, 0, 0, 1, 1, 0, 0, 0}},
	{"arabic phrase with number in latin", "ab جد 12 هو ef", font.DirectionLTR, 0, []uint8{0, 0, 0, 1, 1, 1, 2, 2, 1, 1, 1, 0, 0, 0}},
	{"amount with separators", "اب 1,250.00", font.DirectionRTL, 1, []uint8{1, 1, 1, 2, 2, 2, 2, 2, 2, 2, 2}},
	{"percent in arabic", "اب 15%", font.DirectionRTL, 1, []uint8{1, 1, 1, 2, 2, 1}},
	{"brackets around latin in arabic", "اب (cd) ت", font.DirectionRTL, 1, []uint8{1, 1, 1, 1, 2, 2, 1, 1, 1}},
	{"brackets around arabic in latin", "ab (جد) ef", font.DirectionLTR, 0, []uint8{0, 0, 0, 0, 1, 1, 0, 0, 0, 0}},
	{"auto skips leading digits", "12 اب cd", font.DirectionAuto, 1, []uint8{2, 2, 1, 1, 1, 1, 2, 2}},
	{"wrapped rtl paragraph", "اب cd ef تث", font.DirectionAuto, 1, []uint8{1, 1, 1, 2, 2, 2, 2, 2, 1, 1, 1}},
	{"empty, auto", "", font.DirectionAuto, 0, []uint8{}},
	{"empty, rtl", "", font.DirectionRTL, 1, []uint8{}},
	{"digits only, auto", "123", font.DirectionAuto, 0, []uint8{0, 0, 0}},
	{"trailing space in rtl", "اب ", font.DirectionRTL, 1, []uint8{1, 1, 1}},
}

func TestBidiLevels(t *testing.T) {
	s := New()
	for _, c := range bidiCases {
		levels, para := s.BidiLevels([]rune(c.text), c.dir)
		if !reflect.DeepEqual(levels, c.levels) || para != c.paraLevel {
			t.Errorf("%s: got levels %v para %d, want %v para %d", c.name, levels, para, c.levels, c.paraLevel)
		}
	}
}

func TestArabicContextualForms(t *testing.T) {
	face := amiri(t)
	glyphs := shapeAll(t, New(), "كتب", face, font.DirectionRTL)
	if len(glyphs) != 3 {
		t.Fatalf("want 3 glyphs, got %+v", glyphs)
	}
	// Visual order: the last letter is drawn first (leftmost).
	if got := clusters(glyphs); !reflect.DeepEqual(got, []int{2, 1, 0}) {
		t.Errorf("clusters = %v, want [2 1 0]", got)
	}
	parsed, err := gtfont.ParseTTF(bytes.NewReader(face.Data))
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range []rune("كتب") {
		nominal, _ := parsed.NominalGlyph(r)
		if g := glyphs[2-i]; uint16(nominal) == g.ID {
			t.Errorf("%q drawn with its isolated glyph %d", r, g.ID)
		}
	}
}

func TestParagraphContext(t *testing.T) {
	// "ب" alone is isolated; as the second rune of "كبت" it is medial,
	// even when shaped as a run of its own (a bold letter in a word).
	s := New()
	face := amiri(t)
	alone := shapeAll(t, s, "ب", face, font.DirectionRTL)
	word := []rune("كبت")
	mid, err := s.Shape(font.ShapeRun{Paragraph: word, Start: 1, End: 2, Face: face, Direction: font.DirectionRTL})
	if err != nil {
		t.Fatal(err)
	}
	if len(mid) != 1 || mid[0].Cluster != 1 {
		t.Fatalf("want one glyph for cluster 1, got %+v", mid)
	}
	if mid[0].ID == alone[0].ID {
		t.Errorf("medial and isolated forms are both glyph %d", mid[0].ID)
	}
}

func TestMarksShareCluster(t *testing.T) {
	glyphs := shapeAll(t, New(), "مُحَمَّد", amiri(t), font.DirectionRTL)
	var marks int
	for _, g := range glyphs {
		if g.XAdvance == 0 && (g.XOffset != 0 || g.YOffset != 0) {
			marks++
		}
	}
	if marks == 0 {
		t.Error("no positioned mark glyph")
	}
	// Clusters point at base letters: 0 (م), 2 (ح), 4 (م), 7 (د).
	seen := map[int]bool{}
	for _, c := range clusters(glyphs) {
		seen[c] = true
	}
	if !reflect.DeepEqual(seen, map[int]bool{0: true, 2: true, 4: true, 7: true}) {
		t.Errorf("clusters %v", clusters(glyphs))
	}
}

func TestLigature(t *testing.T) {
	glyphs := shapeAll(t, New(), "fi", roboto(t), font.DirectionLTR)
	if len(glyphs) != 1 || glyphs[0].Cluster != 0 {
		t.Fatalf("want one ligature glyph for cluster 0, got %+v", glyphs)
	}
}

func TestMixedScriptsInOneRun(t *testing.T) {
	// Latin and Greek in one left-to-right run, Arabic and Hebrew in one
	// right-to-left run: parts stay in visual order.
	s := New()
	ltr := shapeAll(t, s, "ab αβ", roboto(t), font.DirectionLTR)
	if got := clusters(ltr); !reflect.DeepEqual(got, []int{0, 1, 2, 3, 4}) {
		t.Errorf("ltr clusters = %v", got)
	}
	rtl := shapeAll(t, s, "اب אב", amiri(t), font.DirectionRTL)
	if got := clusters(rtl); !reflect.DeepEqual(got, []int{4, 3, 2, 1, 0}) {
		t.Errorf("rtl clusters = %v", got)
	}
}

func TestBracketMirroring(t *testing.T) {
	s := New()
	face := amiri(t)
	ltr := shapeAll(t, s, "(", face, font.DirectionLTR)
	rtl := shapeAll(t, s, "(", face, font.DirectionRTL)
	right := shapeAll(t, s, ")", face, font.DirectionLTR)
	if rtl[0].ID == ltr[0].ID || rtl[0].ID != right[0].ID {
		t.Errorf("( in RTL is glyph %d; want %d (as ')'), not %d", rtl[0].ID, right[0].ID, ltr[0].ID)
	}
}

func TestDesignUnitsAndKerning(t *testing.T) {
	face := roboto(t)
	parsed, err := gtfont.ParseTTF(bytes.NewReader(face.Data))
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	h := shapeAll(t, s, "H", face, font.DirectionLTR)
	gid, _ := parsed.NominalGlyph('H')
	if want := int(parsed.HorizontalAdvance(gid)); h[0].XAdvance != want {
		t.Errorf("H advance %d, want %d", h[0].XAdvance, want)
	}
	a, _ := parsed.NominalGlyph('A')
	if av := shapeAll(t, s, "AV", face, font.DirectionLTR); av[0].XAdvance >= int(parsed.HorizontalAdvance(a)) {
		t.Errorf("A before V not kerned: %d", av[0].XAdvance)
	}
}

func TestErrors(t *testing.T) {
	s := New()
	bad := font.ShapeFace{Key: "Bad", Data: []byte("not a font")}
	text := []rune("abc")
	for i := 0; i < 2; i++ { // the second call hits the cached failure
		_, err := s.Shape(font.ShapeRun{Paragraph: text, End: 3, Face: bad, Direction: font.DirectionLTR})
		if err == nil || !strings.Contains(err.Error(), `"Bad"`) {
			t.Errorf("bad font: err = %v", err)
		}
	}
	if _, err := s.Shape(font.ShapeRun{Paragraph: text, End: 3, Face: font.ShapeFace{Key: "Empty"}}); err == nil {
		t.Error("empty font: no error")
	}
	if _, err := s.Shape(font.ShapeRun{Paragraph: text, End: 9, Face: roboto(t)}); err == nil {
		t.Error("run past the paragraph: no error")
	}
	if g, err := s.Shape(font.ShapeRun{Paragraph: text, Start: 1, End: 1, Face: roboto(t)}); err != nil || g != nil {
		t.Errorf("empty run: %v, %v", g, err)
	}
}

func TestReloadedFontIsParsedOnce(t *testing.T) {
	s := New()
	for i := 0; i < 3; i++ {
		shapeAll(t, s, "abc", roboto(t), font.DirectionLTR)
	}
	if len(s.byHash) != 1 || len(s.byData) != 3 {
		t.Errorf("parsed %d fonts, remembered %d slices; want 1 and 3", len(s.byHash), len(s.byData))
	}
}

func TestConcurrentUse(t *testing.T) {
	s := New()
	face := amiri(t)
	const text = "فاتورة ضريبية رقم 1024"
	want := shapeAll(t, s, text, face, font.DirectionRTL)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				runes := []rune(text)
				got, err := s.Shape(font.ShapeRun{Paragraph: runes, End: len(runes), Face: face, Direction: font.DirectionRTL})
				levels, _ := s.BidiLevels(runes, font.DirectionAuto)
				if err != nil || !reflect.DeepEqual(got, want) || len(levels) != len(runes) {
					t.Error("concurrent result differs")
					return
				}
			}
		}()
	}
	wg.Wait()
}

// TestHarfBuzzReference compares glyphs and positions with the hb-shape
// tool of the C HarfBuzz library. It is skipped when hb-shape is not
// installed.
func TestHarfBuzzReference(t *testing.T) {
	hbShape, err := exec.LookPath("hb-shape")
	if err != nil {
		t.Skip("hb-shape not installed")
	}
	tests := []struct{ font, text, direction string }{
		{"Amiri-Regular.ttf", "كتب", "rtl"},
		{"Amiri-Regular.ttf", "لا إله إلا الله", "rtl"},
		{"Amiri-Regular.ttf", "مُحَمَّد", "rtl"},
		{"Amiri-Regular.ttf", "فاتورة ضريبية", "rtl"},
		{"Amiri-Regular.ttf", "المجموع الكلي", "rtl"},
		{"Amiri-Regular.ttf", "شركة التقنية المحدودة", "rtl"},
		{"Amiri-Regular.ttf", "الإجمالي المستحق", "rtl"},
		{"Amiri-Regular.ttf", "(مثال)", "rtl"},
		{"Roboto-Regular.ttf", "AV office Type", "ltr"},
	}
	s := New()
	for _, tt := range tests {
		out, err := exec.Command(hbShape, "--font-file=testdata/"+tt.font, "--direction="+tt.direction,
			"--output-format=json", "--no-glyph-names", tt.text).Output()
		if err != nil {
			t.Fatalf("hb-shape %q: %v", tt.text, err)
		}
		var ref []struct {
			G  uint16 `json:"g"`
			Cl int    `json:"cl"` // rune index
			AX int    `json:"ax"`
			DX int    `json:"dx"`
			DY int    `json:"dy"`
		}
		if err := json.Unmarshal(out, &ref); err != nil {
			t.Fatalf("hb-shape %q: %v", tt.text, err)
		}
		var want []font.Glyph
		for _, g := range ref {
			want = append(want, font.Glyph{ID: g.G, Cluster: g.Cl, XAdvance: g.AX, XOffset: g.DX, YOffset: g.DY})
		}
		dir := font.DirectionLTR
		if tt.direction == "rtl" {
			dir = font.DirectionRTL
		}
		got := shapeAll(t, s, tt.text, font.ShapeFace{Key: tt.font, Data: load(t, tt.font)}, dir)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q:\n got %v\nwant %v", tt.text, got, want)
		}
	}
}

// TestGenerateWithGpdf runs the shaper through gpdf end to end.
func TestGenerateWithGpdf(t *testing.T) {
	doc := template.New(
		template.WithFont("Roboto", load(t, "Roboto-Regular.ttf")),
		template.WithFont("Amiri", load(t, "Amiri-Regular.ttf")),
		template.WithDefaultFont("Amiri", 12),
		template.WithFallbackFonts("Roboto"),
		template.WithShaper(New()),
	)
	doc.AddPage().AutoRow(func(r *template.RowBuilder) {
		r.Col(12, func(c *template.ColBuilder) {
			c.Text("فاتورة ضريبية رقم 1024", template.RTL(), template.AlignRight())
			c.Text("المجموع: 1,250.00 ريال (VAT 15%)", template.RTL(), template.AlignRight())
			c.Text(strings.Repeat("نص عربي طويل يجب أن ينتقل إلى السطر التالي ", 6), template.RTL(), template.AlignRight())
		})
	})
	out, err := doc.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF-")) {
		t.Fatal("not a PDF")
	}
}

// TestGenerateFailsOnBadFont checks that gpdf surfaces a Shape error.
func TestGenerateFailsOnBadFont(t *testing.T) {
	s := New()
	// Poison the cache: the font parses for gpdf but go-text is told it
	// failed.
	data := load(t, "Roboto-Regular.ttf")
	doc := template.New(
		template.WithFont("Roboto", data),
		template.WithDefaultFont("Roboto", 12),
		template.WithShaper(s),
	)
	s.byData[dataID{key: "Roboto", ptr: &data[0], size: len(data)}] = parsed{err: errors.New("rejected")}
	doc.AddPage().AutoRow(func(r *template.RowBuilder) {
		r.Col(12, func(c *template.ColBuilder) { c.Text("abc") })
	})
	if _, err := doc.Generate(); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Errorf("Generate error = %v, want the shaper's error", err)
	}
}
