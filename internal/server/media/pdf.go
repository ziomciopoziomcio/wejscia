package media

import (
	"bytes"
	"fmt"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

func newPolishPDF(orientation, size string) *fpdf.Fpdf {
	pdf := fpdf.New(orientation, "mm", size, "")
	pdf.AddUTF8FontFromBytes("GoSans", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("GoSans", "B", gobold.TTF)
	pdf.SetAutoPageBreak(false, 0)
	return pdf
}

// GenerateSingleBadgePDF generates an A6 printable badge PDF for a single person.
func GenerateSingleBadgePDF(info BadgeInfo) ([]byte, error) {
	pdf := newPolishPDF("P", "A6") // 105 x 148 mm
	pdf.AddPage()

	// Outer card border
	pdf.SetDrawColor(148, 163, 184)
	pdf.SetLineWidth(0.4)
	pdf.Rect(6, 6, 93, 136, "D")

	// Header background
	pdf.SetFillColor(15, 23, 42)
	pdf.Rect(6, 6, 93, 24, "F")

	pdf.SetTextColor(255, 255, 255)
	pdf.SetFont("GoSans", "B", 10)
	pdf.SetXY(8, 10)
	pdf.CellFormat(89, 5, "OSM I i II st. im. H. Wieniawskiego", "", 1, "C", false, 0, "")
	pdf.SetFont("GoSans", "", 8.5)
	pdf.SetXY(8, 16)
	pdf.CellFormat(89, 5, "w Łodzi • Karta Dostępu", "", 1, "C", false, 0, "")

	// QR code image
	qrBytes, err := GenerateQRPNG(info.Token, 360)
	if err != nil {
		return nil, err
	}
	opt := fpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
	pdf.RegisterImageOptionsReader("qr_single", opt, bytes.NewReader(qrBytes))
	pdf.ImageOptions("qr_single", 22.5, 36, 60, 60, false, opt, 0, "")

	// Details
	pdf.SetTextColor(15, 23, 42)
	pdf.SetFont("GoSans", "B", 14)
	pdf.SetXY(10, 102)
	pdf.MultiCell(85, 6.5, info.FullName, "", "C", false)

	pdf.SetTextColor(51, 65, 85)
	pdf.SetFont("GoSans", "", 10.5)
	pdf.SetXY(10, 118)
	pdf.CellFormat(85, 6, fmt.Sprintf("Rola: %s", info.RoleLabel), "", 1, "C", false, 0, "")

	if info.ClassName != "" {
		pdf.SetXY(10, 125)
		pdf.CellFormat(85, 6, fmt.Sprintf("Klasa: %s", info.ClassName), "", 1, "C", false, 0, "")
	}

	pdf.SetTextColor(100, 116, 139)
	pdf.SetFont("GoSans", "", 7.5)
	pdf.SetXY(10, 134)
	pdf.CellFormat(85, 4, "Przyłóż kod QR do czytnika przy wejściu do szkoły", "", 1, "C", false, 0, "")

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// GenerateClassSheetPDF generates an A4 sheet with a 2x5 grid of cards with cut lines.
func GenerateClassSheetPDF(className string, items []BadgeInfo) ([]byte, error) {
	pdf := newPolishPDF("P", "A4") // 210 x 297 mm

	const (
		marginX = 10.0
		marginY = 10.0
		cols    = 2
		rows    = 5
		cardW   = 95.0 // 2 * 95 = 190mm (fits in 210mm with 10mm margins)
		cardH   = 55.4 // 5 * 55.4 = 277mm (fits in 297mm with 10mm margins)
	)

	for i, item := range items {
		slot := i % (cols * rows)
		if slot == 0 {
			pdf.AddPage()
		}

		col := slot % cols
		row := slot / cols
		x := marginX + float64(col)*cardW
		y := marginY + float64(row)*cardH

		// Dashed cut line border
		pdf.SetDrawColor(148, 163, 184)
		pdf.SetLineWidth(0.25)
		pdf.SetDashPattern([]float64{2, 2}, 0)
		pdf.Rect(x, y, cardW, cardH, "D")
		pdf.SetDashPattern([]float64{}, 0)

		// Header strip inside card
		pdf.SetFillColor(15, 23, 42)
		pdf.Rect(x+2, y+2, cardW-4, 9, "F")
		pdf.SetTextColor(255, 255, 255)
		pdf.SetFont("GoSans", "B", 7.5)
		pdf.SetXY(x+3, y+3.5)
		pdf.CellFormat(cardW-6, 6, "OSM I i II st. im. H. Wieniawskiego w Łodzi", "", 0, "C", false, 0, "")

		// QR code on the left
		qrBytes, err := GenerateQRPNG(item.Token, 240)
		if err != nil {
			return nil, err
		}
		imgName := fmt.Sprintf("qr_%d", i)
		opt := fpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
		pdf.RegisterImageOptionsReader(imgName, opt, bytes.NewReader(qrBytes))
		pdf.ImageOptions(imgName, x+4, y+13.5, 38, 38, false, opt, 0, "")

		// Text details on the right
		tx := x + 44
		tw := cardW - 47

		pdf.SetTextColor(15, 23, 42)
		pdf.SetFont("GoSans", "B", 10.5)
		pdf.SetXY(tx, y+16)
		pdf.MultiCell(tw, 5, item.FullName, "", "L", false)

		pdf.SetTextColor(51, 65, 85)
		pdf.SetFont("GoSans", "", 8.5)
		pdf.SetXY(tx, y+31)
		pdf.CellFormat(tw, 4.5, fmt.Sprintf("Rola: %s", item.RoleLabel), "", 1, "L", false, 0, "")

		cls := item.ClassName
		if cls == "" {
			cls = className
		}
		pdf.SetXY(tx, y+36.5)
		pdf.CellFormat(tw, 4.5, fmt.Sprintf("Klasa: %s", cls), "", 1, "L", false, 0, "")

		pdf.SetTextColor(100, 116, 139)
		pdf.SetFont("GoSans", "", 6.8)
		pdf.SetXY(tx, y+44)
		pdf.MultiCell(tw, 3.2, "System Kontroli Dostępu\nwejscia.sosnowa.it", "", "L", false)
	}

	if len(items) == 0 {
		pdf.AddPage()
		pdf.SetFont("GoSans", "", 12)
		pdf.SetXY(20, 40)
		pdf.CellFormat(170, 10, "Brak osób w wybranej klasie.", "", 1, "C", false, 0, "")
	}

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
