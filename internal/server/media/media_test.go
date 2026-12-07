package media

import (
	"bytes"
	"strings"
	"testing"
)

func TestQRAndPDFGeneration(t *testing.T) {
	info := BadgeInfo{
		Token:     "abcdef1234567890",
		FullName:  "Żaneta Łódzka-Świątek",
		ClassName: "1A Fortepian",
		RoleLabel: "Uczeń",
	}

	pngBytes, err := GenerateLabeledQRPNG(info)
	if err != nil || len(pngBytes) < 100 {
		t.Fatalf("labeled PNG failed: %v", err)
	}

	svg, err := GenerateQRSVG(info.Token)
	if err != nil || !strings.Contains(svg, "<svg") {
		t.Fatalf("SVG failed: %v", err)
	}

	pdfSingle, err := GenerateSingleBadgePDF(info)
	if err != nil || !bytes.HasPrefix(pdfSingle, []byte("%PDF")) {
		t.Fatalf("single PDF failed: %v", err)
	}

	pdfSheet, err := GenerateClassSheetPDF(info.ClassName, []BadgeInfo{info, info, info})
	if err != nil || !bytes.HasPrefix(pdfSheet, []byte("%PDF")) {
		t.Fatalf("class sheet PDF failed: %v", err)
	}
}
