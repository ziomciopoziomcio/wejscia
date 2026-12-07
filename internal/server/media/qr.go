package media

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	"github.com/skip2/go-qrcode"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// BadgeInfo holds metadata for rendering QR cards, PDFs, emails, and wallet passes.
type BadgeInfo struct {
	Token      string
	FullName   string
	ClassName  string
	RoleLabel  string // "Uczeń", "Rodzic (Mama)", "Gość"
	Email      string
	PersonType string // STUDENT, PARENT, GUEST
}

// GenerateQRPNG returns raw PNG bytes of a QR code.
func GenerateQRPNG(token string, size int) ([]byte, error) {
	if size <= 0 {
		size = 320
	}
	return qrcode.Encode(token, qrcode.Medium, size)
}

// GenerateQRSVG returns an SVG string for the QR code.
func GenerateQRSVG(token string) (string, error) {
	q, err := qrcode.New(token, qrcode.Medium)
	if err != nil {
		return "", err
	}
	bitmap := q.Bitmap()
	n := len(bitmap)
	margin := 2
	total := n + margin*2

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, total, total))
	sb.WriteString(fmt.Sprintf(`<rect width="%d" height="%d" fill="#ffffff"/>`, total, total))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if bitmap[y][x] {
				sb.WriteString(fmt.Sprintf(`<rect x="%d" y="%d" width="1" height="1" fill="#0f172a"/>`, x+margin, y+margin))
			}
		}
	}
	sb.WriteString(`</svg>`)
	return sb.String(), nil
}

// GenerateLabeledQRPNG creates a labeled Polish PNG badge (440x560) with school header, QR code, name, class, and role.
func GenerateLabeledQRPNG(info BadgeInfo) ([]byte, error) {
	const W, H = 440, 560
	img := image.NewRGBA(image.Rect(0, 0, W, H))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.White}, image.Point{}, draw.Src)

	// Top header bar
	headerCol := color.RGBA{15, 23, 42, 255} // slate-900
	draw.Draw(img, image.Rect(0, 0, W, 76), &image.Uniform{headerCol}, image.Point{}, draw.Src)

	// QR code
	qrBytes, err := GenerateQRPNG(info.Token, 300)
	if err != nil {
		return nil, err
	}
	qrImg, err := png.Decode(bytes.NewReader(qrBytes))
	if err != nil {
		return nil, err
	}
	qrX := (W - qrImg.Bounds().Dx()) / 2
	qrY := 96
	draw.Draw(img, image.Rect(qrX, qrY, qrX+qrImg.Bounds().Dx(), qrY+qrImg.Bounds().Dy()), qrImg, image.Point{}, draw.Over)

	boldFont, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return nil, err
	}
	regFont, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}

	faceHeader, _ := opentype.NewFace(boldFont, &opentype.FaceOptions{Size: 16, DPI: 72, Hinting: font.HintingFull})
	faceSubHeader, _ := opentype.NewFace(regFont, &opentype.FaceOptions{Size: 12, DPI: 72, Hinting: font.HintingFull})
	faceName, _ := opentype.NewFace(boldFont, &opentype.FaceOptions{Size: 22, DPI: 72, Hinting: font.HintingFull})
	faceMeta, _ := opentype.NewFace(regFont, &opentype.FaceOptions{Size: 16, DPI: 72, Hinting: font.HintingFull})
	defer faceHeader.Close()
	defer faceSubHeader.Close()
	defer faceName.Close()
	defer faceMeta.Close()

	drawCenteredText(img, faceHeader, "OSM I i II st. im. H. Wieniawskiego", W/2, 30, color.White)
	drawCenteredText(img, faceSubHeader, "w Łodzi • System Kontroli Dostępu", W/2, 54, color.RGBA{203, 213, 225, 255})

	drawCenteredText(img, faceName, info.FullName, W/2, 435, color.RGBA{15, 23, 42, 255})
	drawCenteredText(img, faceMeta, fmt.Sprintf("Rola: %s", info.RoleLabel), W/2, 470, color.RGBA{51, 65, 85, 255})
	if info.ClassName != "" {
		drawCenteredText(img, faceMeta, fmt.Sprintf("Klasa: %s", info.ClassName), W/2, 500, color.RGBA{51, 65, 85, 255})
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func drawCenteredText(dst draw.Image, face font.Face, text string, centerX, y int, col color.Color) {
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face,
	}
	adv := d.MeasureString(text)
	d.Dot = fixed.Point26_6{
		X: fixed.I(centerX) - adv/2,
		Y: fixed.I(y),
	}
	d.DrawString(text)
}
