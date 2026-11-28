// Command invoice writes an Arabic tax invoice to invoice.pdf. Run it from
// the repository root:
//
//	go run ./examples/invoice
package main

import (
	"flag"
	"log"
	"os"

	gpdfshaper "github.com/AhmedSafwat1/gpdf-shaper"
	"github.com/gpdf-dev/gpdf/document"
	"github.com/gpdf-dev/gpdf/pdf"
	"github.com/gpdf-dev/gpdf/template"
)

var (
	navy   = pdf.RGBHex(0x1B3A5C)
	accent = pdf.RGBHex(0xC8963E)
	ink    = pdf.RGBHex(0x1F2933)
	muted  = pdf.RGBHex(0x6B7785)
	panel  = pdf.RGBHex(0xF2F5F9)
	rule   = pdf.RGBHex(0xD5DCE5)
	white  = pdf.RGBHex(0xFFFFFF)
)

// item is one line of the invoice.
type item struct {
	description, quantity, price, total string
}

// opts returns right-to-left, right-aligned text options plus extra ones.
// Every Arabic line of the invoice uses it.
func opts(extra ...template.TextOption) []template.TextOption {
	return append([]template.TextOption{template.RTL(), template.AlignRight(), template.TextColor(ink)}, extra...)
}

// pad is the inner spacing of table cells.
func pad(vertical, horizontal float64) template.TextOption {
	v, h := document.Mm(vertical), document.Mm(horizontal)
	return template.TextPadding(document.Edges{Top: v, Right: h, Bottom: v, Left: h})
}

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
		template.WithDefaultFont("Arabic", 11),
		template.WithFallbackFonts("Latin"),
		template.WithShaper(gpdfshaper.New()),
		template.WithPageSize(document.A4),
		template.WithMargins(document.UniformEdges(document.Mm(16))),
	)

	page := doc.AddPage()
	header(page)
	summary(page)
	parties(page)
	items(page, []item{
		{"تصميم وتطوير موقع إلكتروني", "1", "1,200.00", "1,200.00"},
		{"استضافة سحابية لمدة سنة (Cloud Hosting)", "1", "450.00", "450.00"},
		{"شهادة أمان SSL", "2", "60.00", "120.00"},
		{"دعم فني وصيانة شهرية", "3", "100.00", "300.00"},
	})
	totals(page)
	notes(page)
	footer(doc)

	data, err := doc.Generate()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
}

// header draws the seller on the right and the document title on the left.
// Columns are laid out left to right, so the right-hand column comes last.
func header(page *template.PageBuilder) {
	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(5, func(c *template.ColBuilder) {
			c.Text("فاتورة ضريبية", template.RTL(), template.AlignLeft(), template.FontSize(26), template.TextColor(navy))
			c.Spacer(document.Mm(2.5))
			c.Text("TAX INVOICE", template.AlignLeft(), template.FontFamily("Latin"),
				template.FontSize(8), template.LetterSpacing(2), template.TextColor(accent))
		})
		r.Col(7, func(c *template.ColBuilder) {
			c.Text("شركة التقنية المحدودة", opts(template.FontSize(17), template.TextColor(navy))...)
			c.Text("طريق الملك فهد، الرياض 12214، المملكة العربية السعودية", opts(template.FontSize(9), template.TextColor(muted))...)
			c.Text("الرقم الضريبي: 310122393500003", opts(template.FontSize(9), template.TextColor(muted))...)
		})
	})
	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(12, func(c *template.ColBuilder) {
			c.Spacer(document.Mm(4))
			c.Line(template.LineColor(navy), template.LineThickness(document.Pt(2)))
			c.Spacer(document.Mm(5))
		})
	})
}

// summary draws a band of three cells: invoice number, issue date and due
// date.
func summary(page *template.PageBuilder) {
	cell := func(c *template.ColBuilder, label, value string) {
		c.Box(func(c *template.ColBuilder) {
			c.Text(label, opts(template.FontSize(9), template.TextColor(muted))...)
			c.Text(value, opts(template.FontSize(13), template.TextColor(navy))...)
		},
			template.WithBoxBackground(panel),
			template.WithBoxPadding(document.Edges{Top: document.Mm(2.5), Right: document.Mm(4), Bottom: document.Mm(3), Left: document.Mm(4)}),
		)
	}
	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(4, func(c *template.ColBuilder) { cell(c, "تاريخ الاستحقاق", "28/12/2026") })
		r.Col(4, func(c *template.ColBuilder) { cell(c, "تاريخ الإصدار", "28/11/2026") })
		r.Col(4, func(c *template.ColBuilder) { cell(c, "رقم الفاتورة", "INV-2026-1024") })
	})
}

// parties draws the customer on the right and the order details on the left.
func parties(page *template.PageBuilder) {
	label := opts(template.FontSize(9), template.TextColor(accent))
	small := opts(template.FontSize(10), template.TextColor(muted))
	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(6, func(c *template.ColBuilder) {
			c.Spacer(document.Mm(6))
			c.Text("تفاصيل الطلب", label...)
			c.Text("مشروع المتجر الإلكتروني", opts(template.FontSize(13))...)
			c.Text("أمر الشراء: PO-88213", small...)
			c.Text("مدير الحساب: سارة العتيبي", small...)
		})
		r.Col(6, func(c *template.ColBuilder) {
			c.Spacer(document.Mm(6))
			c.Text("فاتورة إلى", label...)
			c.Text("مؤسسة مُحَمَّد عبد الله التجارية", opts(template.FontSize(13))...)
			c.Text("شارع التحلية، جدة 23326", small...)
			c.Text("الرقم الضريبي: 300456789100003", small...)
		})
	})
}

// items draws the table of invoice lines. It is built from grid rows, not
// from ColBuilder.Table, to give the cells padding.
func items(page *template.PageBuilder, lines []item) {
	// Column spans, left to right: total, price, quantity, description.
	spans := []int{2, 2, 2, 6}
	row := func(cells []string, style func(col int) []template.TextOption) {
		page.AutoRow(func(r *template.RowBuilder) {
			for i, span := range spans {
				text, cellOpts := cells[i], style(i)
				r.Col(span, func(c *template.ColBuilder) { c.Text(text, cellOpts...) })
			}
		})
	}
	// Numbers are centred; the description is right-aligned.
	align := func(col int) template.TextOption {
		if col == len(spans)-1 {
			return template.AlignRight()
		}
		return template.AlignCenter()
	}

	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(12, func(c *template.ColBuilder) { c.Spacer(document.Mm(7)) })
	})
	row([]string{"الإجمالي", "سعر الوحدة", "الكمية", "الوصف"}, func(col int) []template.TextOption {
		return []template.TextOption{template.RTL(), align(col), template.FontSize(10),
			template.TextColor(white), template.BgColor(navy), pad(2, 4)}
	})
	for n, line := range lines {
		background := white
		if n%2 == 1 {
			background = panel
		}
		row([]string{line.total, line.price, line.quantity, line.description}, func(col int) []template.TextOption {
			return []template.TextOption{template.RTL(), align(col), template.TextColor(ink),
				template.BgColor(background), pad(2, 4)}
		})
	}
	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(12, func(c *template.ColBuilder) {
			c.Line(template.LineColor(rule), template.LineThickness(document.Pt(1)))
			c.Spacer(document.Mm(6))
		})
	})
}

// totals draws the amounts on the left and the payment details on the right.
func totals(page *template.PageBuilder) {
	line := func(amount, label, payment string, paymentOpts []template.TextOption, amountOpts ...template.TextOption) {
		cell := func(extra ...template.TextOption) []template.TextOption {
			return append(append(opts(pad(1.6, 4)), amountOpts...), extra...)
		}
		page.AutoRow(func(r *template.RowBuilder) {
			r.Col(3, func(c *template.ColBuilder) { c.Text(amount, cell(template.AlignLeft())...) })
			r.Col(4, func(c *template.ColBuilder) { c.Text(label, cell()...) })
			r.Col(5, func(c *template.ColBuilder) { c.Text(payment, paymentOpts...) })
		})
	}
	info := opts(template.FontSize(10), template.TextColor(muted), pad(1.6, 0))

	line("2,070.00", "المجموع الفرعي", "معلومات الدفع", opts(template.FontSize(9), template.TextColor(accent), pad(1.6, 0)))
	line("200.00 -", "الخصم", "البنك: مصرف الراجحي", info)
	line("280.50", "ضريبة القيمة المضافة (15%)", "IBAN: SA03 8000 0000 6080 1016 7519", info)
	line("2,150.50 ريال", "الإجمالي المستحق", "يُسدَّد المبلغ خلال 30 يوماً من تاريخ الإصدار", info,
		template.BgColor(navy), template.TextColor(white), template.FontSize(12), pad(2.4, 4))
}

// notes draws a QR code on the left and the terms on the right. The terms
// are one long paragraph: gpdf breaks it into lines and the shaper orders
// each line.
func notes(page *template.PageBuilder) {
	page.AutoRow(func(r *template.RowBuilder) {
		r.Col(3, func(c *template.ColBuilder) {
			c.Spacer(document.Mm(10))
			c.QRCode("https://example.com/invoices/INV-2026-1024", template.QRSize(document.Mm(30)))
		})
		r.Col(9, func(c *template.ColBuilder) {
			c.Spacer(document.Mm(10))
			c.Box(func(c *template.ColBuilder) {
				c.Text("الشروط والملاحظات", opts(template.FontSize(9), template.TextColor(accent))...)
				c.Spacer(document.Mm(1))
				c.Text("تُعدّ هذه الفاتورة مستحقة الدفع خلال 30 يوماً من تاريخ الإصدار. يُرجى ذكر رقم الفاتورة INV-2026-1024 عند التحويل البنكي. الأسعار تشمل ضريبة القيمة المضافة بنسبة 15% وفق أنظمة هيئة الزكاة والضريبة والجمارك، ولا تُقبل طلبات الاسترجاع بعد مرور 14 يوماً من تاريخ التسليم.",
					opts(template.FontSize(10), template.TextColor(muted))...)
			},
				template.WithBoxBackground(panel),
				template.WithBoxRadius(document.Pt(5)),
				template.WithBoxPadding(document.UniformEdges(document.Mm(4))),
			)
		})
	})
}

// footer draws the closing line at the bottom of every page.
func footer(doc *template.Document) {
	doc.Footer(func(p *template.PageBuilder) {
		p.AutoRow(func(r *template.RowBuilder) {
			r.Col(12, func(c *template.ColBuilder) {
				c.Line(template.LineColor(rule), template.LineThickness(document.Pt(1)))
				c.Spacer(document.Mm(2))
				c.Text("شكراً لتعاملكم معنا", template.RTL(), template.AlignCenter(), template.FontSize(11), template.TextColor(navy))
				// A left-to-right line: in a right-to-left one the groups
				// of the phone number would be reordered.
				c.Text("info@example.com   |   www.example.com   |   +966 11 000 0000",
					template.Direction(document.DirectionLTR), template.AlignCenter(),
					template.FontFamily("Latin"), template.FontSize(8), template.TextColor(muted))
			})
		})
	})
}
