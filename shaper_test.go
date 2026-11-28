package gpdfshaper

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/go-text/typesetting/bidi"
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

func amiriFace(t testing.TB) font.ShapeFace {
	return font.ShapeFace{Key: "Amiri", Data: load(t, "Amiri-Regular.ttf")}
}

func robotoFace(t testing.TB) font.ShapeFace {
	return font.ShapeFace{Key: "Roboto", Data: load(t, "Roboto-Regular.ttf")}
}

// visualText joins the text of the glyphs as they are drawn, left to right.
func visualText(runs []font.GlyphRun) string {
	var b strings.Builder
	for _, r := range runs {
		for _, g := range r.Glyphs {
			b.WriteString(g.Text)
		}
	}
	return b.String()
}

// runFaces returns the face index of each run.
func runFaces(runs []font.GlyphRun) []int {
	var faces []int
	for _, r := range runs {
		faces = append(faces, r.Face)
	}
	return faces
}

func TestArabicContextualForms(t *testing.T) {
	face := amiriFace(t)
	runs := New().Shape("كتب", []font.ShapeFace{face}, font.DirectionAuto)
	if len(runs) != 1 || len(runs[0].Glyphs) != 3 {
		t.Fatalf("want 1 run of 3 glyphs, got %+v", runs)
	}
	// Visual order: the last letter is drawn first (leftmost).
	if got := visualText(runs); got != "بتك" {
		t.Errorf("visual text = %q, want %q", got, "بتك")
	}
	// Joined letters use contextual glyphs, not the glyphs of the cmap.
	parsed, err := gtfont.ParseTTF(bytes.NewReader(face.Data))
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range runs[0].Glyphs {
		nominal, _ := parsed.NominalGlyph([]rune(g.Text)[0])
		if uint16(nominal) == g.ID {
			t.Errorf("%q drawn with its isolated glyph %d", g.Text, g.ID)
		}
		if g.XAdvance <= 0 {
			t.Errorf("%q has advance %d", g.Text, g.XAdvance)
		}
	}
}

func TestMarksStayWithBase(t *testing.T) {
	const text = "مُحَمَّد"
	runs := New().Shape(text, []font.ShapeFace{amiriFace(t)}, font.DirectionRTL)
	if len(runs) != 1 {
		t.Fatalf("want 1 run, got %d", len(runs))
	}
	// Each cluster (base letter and its marks) gives its text to one glyph;
	// reading the clusters right to left restores the logical text.
	var clusters []string
	var marks int
	for _, g := range runs[0].Glyphs {
		if g.Text != "" {
			clusters = append([]string{g.Text}, clusters...)
		}
		if g.XAdvance == 0 && (g.XOffset != 0 || g.YOffset != 0) {
			marks++
			if g.Text != "" {
				t.Errorf("mark glyph %d carries text %q", g.ID, g.Text)
			}
		}
	}
	if got := strings.Join(clusters, ""); got != text {
		t.Errorf("logical text = %q, want %q", got, text)
	}
	if marks == 0 {
		t.Error("no positioned mark glyph")
	}
}

func TestLigatureCarriesAllCharacters(t *testing.T) {
	runs := New().Shape("fi", []font.ShapeFace{robotoFace(t)}, font.DirectionAuto)
	if len(runs) != 1 || len(runs[0].Glyphs) != 1 || runs[0].Glyphs[0].Text != "fi" {
		t.Fatalf("want one glyph with text %q, got %+v", "fi", runs)
	}
}

func TestBidiNumbersInRTLParagraph(t *testing.T) {
	runs := New().Shape("فاتورة 123 رقم", []font.ShapeFace{amiriFace(t)}, font.DirectionRTL)
	// Words go right to left, letters inside them too, digits stay left to
	// right.
	if got, want := visualText(runs), "مقر 123 ةروتاف"; got != want {
		t.Errorf("visual text = %q, want %q", got, want)
	}
}

func TestBidiNumbersInLTRParagraph(t *testing.T) {
	faces := []font.ShapeFace{robotoFace(t), amiriFace(t)}
	runs := New().Shape("Total المبلغ 123 ريال end", faces, font.DirectionLTR)
	// The Arabic phrase is one right-to-left sequence inside the line: its
	// last word comes first, and the number keeps its place in the middle.
	// This needs the embedding levels, not only the run directions.
	if got, want := visualText(runs), "Total لاير 123 غلبملا end"; got != want {
		t.Errorf("visual text = %q, want %q", got, want)
	}
	if got, want := runFaces(runs), []int{0, 1, 0, 1, 0}; !reflect.DeepEqual(got, want) {
		t.Errorf("run faces = %v, want %v", got, want)
	}
}

func TestAutoDirection(t *testing.T) {
	faces := []font.ShapeFace{robotoFace(t), amiriFace(t)}
	s := New()
	// The first letter decides: digits and punctuation are skipped.
	if got, want := visualText(s.Shape("12 كتب abc", faces, font.DirectionAuto)), "abc بتك 12"; got != want {
		t.Errorf("RTL first: visual text = %q, want %q", got, want)
	}
	if got, want := visualText(s.Shape("abc كتب", faces, font.DirectionAuto)), "abc بتك"; got != want {
		t.Errorf("LTR first: visual text = %q, want %q", got, want)
	}
}

func TestDistancesAreInDesignUnits(t *testing.T) {
	face := robotoFace(t)
	parsed, err := gtfont.ParseTTF(bytes.NewReader(face.Data))
	if err != nil {
		t.Fatal(err)
	}
	runs := New().Shape("H", []font.ShapeFace{face}, font.DirectionLTR)
	if len(runs) != 1 || len(runs[0].Glyphs) != 1 {
		t.Fatalf("want one glyph, got %+v", runs)
	}
	g := runs[0].Glyphs[0]
	gid, _ := parsed.NominalGlyph('H')
	if want := int(parsed.HorizontalAdvance(gid)); uint16(gid) != g.ID || g.XAdvance != want {
		t.Errorf("glyph %d advance %d, want glyph %d advance %d", g.ID, g.XAdvance, gid, want)
	}
	// Kerning changes the advance of a pair.
	pair := New().Shape("AV", []font.ShapeFace{face}, font.DirectionLTR)[0].Glyphs
	a, _ := parsed.NominalGlyph('A')
	if nominal := int(parsed.HorizontalAdvance(a)); pair[0].XAdvance >= nominal {
		t.Errorf("A before V has advance %d, want less than %d", pair[0].XAdvance, nominal)
	}
}

func TestEmptyInput(t *testing.T) {
	s := New()
	if runs := s.Shape("", []font.ShapeFace{robotoFace(t)}, font.DirectionAuto); runs != nil {
		t.Errorf("empty text: got %+v", runs)
	}
	if runs := s.Shape("abc", nil, font.DirectionAuto); runs != nil {
		t.Errorf("no faces: got %+v", runs)
	}
}

func TestUnparsableFont(t *testing.T) {
	var failed []string
	s := New(WithErrorHandler(func(key string, err error) { failed = append(failed, key) }))
	bad := font.ShapeFace{Key: "Bad", Data: []byte("not a font")}

	// The bad face is skipped; indices still refer to the caller's slice.
	runs := s.Shape("abc", []font.ShapeFace{bad, robotoFace(t)}, font.DirectionLTR)
	if !reflect.DeepEqual(runFaces(runs), []int{1}) {
		t.Errorf("run faces = %v, want [1]", runFaces(runs))
	}
	if runs := s.Shape("abc", []font.ShapeFace{bad}, font.DirectionLTR); runs != nil {
		t.Errorf("only a bad face: got %+v", runs)
	}
	// The failure is reported once, then cached.
	if !reflect.DeepEqual(failed, []string{"Bad"}) {
		t.Errorf("reported failures = %v, want [Bad]", failed)
	}
}

func TestReloadedFontIsParsedOnce(t *testing.T) {
	s := New()
	for i := 0; i < 3; i++ {
		// A new slice with the same content, as when a server reads the
		// font file for every document.
		s.Shape("abc", []font.ShapeFace{robotoFace(t)}, font.DirectionLTR)
	}
	if len(s.byHash) != 1 {
		t.Errorf("parsed %d fonts, want 1", len(s.byHash))
	}
	if len(s.byData) != 3 {
		t.Errorf("remembered %d data slices, want 3", len(s.byData))
	}
}

func TestConcurrentUse(t *testing.T) {
	faces := []font.ShapeFace{robotoFace(t), amiriFace(t)}
	s := New()
	const text = "Total المبلغ 123 ريال end"
	want := s.Shape(text, faces, font.DirectionLTR)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if got := s.Shape(text, faces, font.DirectionLTR); !reflect.DeepEqual(got, want) {
					t.Error("concurrent result differs")
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestVisualOrder(t *testing.T) {
	tests := []struct {
		levels []bidi.Level
		want   []int
	}{
		{nil, []int{}},
		{[]bidi.Level{0, 0, 0}, []int{0, 1, 2}},
		{[]bidi.Level{1, 1, 1}, []int{2, 1, 0}},
		{[]bidi.Level{0, 1, 0}, []int{0, 1, 2}},
		{[]bidi.Level{0, 1, 1, 0}, []int{0, 2, 1, 3}},
		// Arabic, number, Arabic in a left-to-right line.
		{[]bidi.Level{0, 1, 2, 1, 0}, []int{0, 3, 2, 1, 4}},
		// Two-run number inside right-to-left text keeps its own order.
		{[]bidi.Level{1, 2, 2, 1}, []int{3, 1, 2, 0}},
	}
	for _, tt := range tests {
		if got := visualOrder(tt.levels); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("visualOrder(%v) = %v, want %v", tt.levels, got, tt.want)
		}
	}
}

// TestHarfBuzzReference compares glyphs and positions with the hb-shape
// tool of the C HarfBuzz library. It is skipped when hb-shape is not
// installed.
func TestHarfBuzzReference(t *testing.T) {
	hbShape, err := exec.LookPath("hb-shape")
	if err != nil {
		t.Skip("hb-shape not installed")
	}
	tests := []struct {
		font, text, direction string
	}{
		{"Amiri-Regular.ttf", "كتب", "rtl"},
		{"Amiri-Regular.ttf", "لا إله إلا الله", "rtl"},
		{"Amiri-Regular.ttf", "مُحَمَّد", "rtl"},
		{"Amiri-Regular.ttf", "فاتورة ضريبية", "rtl"},
		{"Amiri-Regular.ttf", "المجموع الكلي", "rtl"},
		{"Amiri-Regular.ttf", "شركة التقنية المحدودة", "rtl"},
		{"Roboto-Regular.ttf", "AV office Type", "ltr"},
	}
	s := New()
	for _, tt := range tests {
		out, err := exec.Command(hbShape,
			"--font-file=testdata/"+tt.font, "--direction="+tt.direction,
			"--output-format=json", "--no-glyph-names", tt.text).Output()
		if err != nil {
			t.Fatalf("hb-shape %q: %v", tt.text, err)
		}
		var ref []struct {
			G  uint16 `json:"g"`
			AX int    `json:"ax"`
			DX int    `json:"dx"`
			DY int    `json:"dy"`
		}
		if err := json.Unmarshal(out, &ref); err != nil {
			t.Fatalf("hb-shape %q: %v in %s", tt.text, err, out)
		}
		var want []font.Glyph
		for _, g := range ref {
			want = append(want, font.Glyph{ID: g.G, XAdvance: g.AX, XOffset: g.DX, YOffset: g.DY})
		}

		dir := font.DirectionLTR
		if tt.direction == "rtl" {
			dir = font.DirectionRTL
		}
		var got []font.Glyph
		for _, r := range s.Shape(tt.text, []font.ShapeFace{{Key: tt.font, Data: load(t, tt.font)}}, dir) {
			for _, g := range r.Glyphs {
				g.Text = ""
				got = append(got, g)
			}
		}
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
		t.Fatalf("not a PDF: %q", out[:min(len(out), 16)])
	}
}
