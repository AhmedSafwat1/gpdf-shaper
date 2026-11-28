// Command invoice writes an Arabic invoice to invoice.pdf. Run it from the
// repository root:
//
//	go run ./examples/invoice
package main

import (
	"flag"
	"log"
	"os"

	gpdfshaper "github.com/AhmedSafwat1/gpdf-shaper"
	"github.com/gpdf-dev/gpdf/document"
	"github.com/gpdf-dev/gpdf/template"
)

func main() {
	arabic := flag.String("arabic", "testdata/Amiri-Regular.ttf", "Arabic TrueType font")
	latin := flag.String("latin", "testdata/Roboto-Regular.ttf", "Latin TrueType font")
	out := flag.String("o", "invoice.pdf", "output file")
	flag.Parse()

	arabicData, err := os.ReadFile(*arabic)
	if err != nil {
		log.Fatal(err)
	}
	latinData, err := os.ReadFile(*latin)
	if err != nil {
		log.Fatal(err)
	}

	doc := template.New(
		template.WithFont("Arabic", arabicData),
		template.WithFont("Latin", latinData),
		template.WithDefaultFont("Arabic", 12),
		template.WithFallbackFonts("Latin"),
		template.WithShaper(gpdfshaper.New()),
		template.WithPageSize(document.A4),
		template.WithMargins(document.UniformEdges(document.Mm(20))),
	)

	rtl := []template.TextOption{template.RTL(), template.AlignRight()}
	with := func(opts ...template.TextOption) []template.TextOption {
		return append(append([]template.TextOption{}, rtl...), opts...)
	}

	page := doc.AddPage()
	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(12, func(c *template.ColBuilder) {
			c.Text("فاتورة ضريبية", with(template.FontSize(24))...)
			c.Text("شركة التقنية المحدودة", with(template.FontSize(14))...)
			c.Spacer(document.Mm(4))
			c.Text("رقم الفاتورة: INV-2026-1024", rtl...)
			c.Text("التاريخ: 28/11/2026", rtl...)
			c.Text("العميل: مُحَمَّد عبد الله (Customer ID 4417)", rtl...)
			c.Spacer(document.Mm(6))
			// Columns are listed left to right, so the first column of an
			// Arabic table comes last.
			c.Table(
				[]string{"الإجمالي", "السعر", "الكمية", "الوصف"},
				[][]string{
					{"1,000.00", "500.00", "2", "تصميم موقع إلكتروني"},
					{"750.00", "250.00", "3", "استضافة لمدة سنة (Hosting)"},
					{"120.00", "120.00", "1", "شهادة SSL"},
				},
				template.ColumnWidths(20, 20, 15, 45),
				template.ColumnAlign(document.AlignRight, document.AlignRight, document.AlignRight, document.AlignRight),
			)
			c.Spacer(document.Mm(6))
			c.Text("المجموع قبل الضريبة: 1,870.00 ريال", rtl...)
			c.Text("ضريبة القيمة المضافة (15%): 280.50 ريال", rtl...)
			c.Text("الإجمالي المستحق: 2,150.50 ريال", with(template.FontSize(14))...)
			c.Spacer(document.Mm(6))
			c.Text("شكراً لتعاملكم معنا. يرجى سداد المبلغ خلال 30 يوماً من تاريخ الفاتورة عبر التحويل البنكي إلى الحساب الموضح أدناه، مع ذكر رقم الفاتورة في خانة الملاحظات.", rtl...)
		})
	})

	data, err := doc.Generate()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
}
