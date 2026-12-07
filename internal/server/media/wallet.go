package media

import (
	"archive/zip"
	"bytes"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"go.mozilla.org/pkcs7"

	"wejscia/internal/config"
)

type WalletService struct {
	cfg *config.ServerConfig
}

func NewWalletService(cfg *config.ServerConfig) *WalletService {
	return &WalletService{cfg: cfg}
}

func (w *WalletService) IsGoogleConfigured() bool {
	return w.cfg.GoogleWalletIssuerID != "" &&
		w.cfg.GoogleWalletClassID != "" &&
		w.cfg.GoogleWalletCredentialsFile != ""
}

func (w *WalletService) IsAppleConfigured() bool {
	return w.cfg.ApplePassCertPath != "" &&
		w.cfg.ApplePassKeyPath != "" &&
		w.cfg.ApplePassTeamID != "" &&
		w.cfg.ApplePassTypeID != ""
}

type googleServiceAccount struct {
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
}

// GenerateGoogleWalletURL creates a signed "Add to Google Wallet" JWT link.
func (w *WalletService) GenerateGoogleWalletURL(info BadgeInfo) (string, error) {
	if !w.IsGoogleConfigured() {
		return "", fmt.Errorf("Google Wallet nie jest skonfigurowany")
	}

	rawCreds, err := os.ReadFile(w.cfg.GoogleWalletCredentialsFile)
	if err != nil {
		return "", fmt.Errorf("odczyt klucza Google Wallet: %w", err)
	}
	var sa googleServiceAccount
	if err := json.Unmarshal(rawCreds, &sa); err != nil {
		return "", fmt.Errorf("parsowanie klucza Google Wallet: %w", err)
	}

	privKey, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return "", fmt.Errorf("klucz prywatny RSA: %w", err)
	}

	classID := fmt.Sprintf("%s.%s", w.cfg.GoogleWalletIssuerID, w.cfg.GoogleWalletClassID)
	objectID := fmt.Sprintf("%s.wejscia_%s", w.cfg.GoogleWalletIssuerID, info.Token[:12])

	genericObject := map[string]any{
		"id":      objectID,
		"classId": classID,
		"state":   "ACTIVE",
		"cardTitle": map[string]any{
			"defaultValue": map[string]string{
				"language": "pl",
				"value":    "OSM Sosnowa — Karta Dostępu",
			},
		},
		"header": map[string]any{
			"defaultValue": map[string]string{
				"language": "pl",
				"value":    info.FullName,
			},
		},
		"subheader": map[string]any{
			"defaultValue": map[string]string{
				"language": "pl",
				"value":    fmt.Sprintf("%s • %s", info.RoleLabel, info.ClassName),
			},
		},
		"barcode": map[string]any{
			"type":          "QR_CODE",
			"value":         info.Token,
			"alternateText": info.FullName,
		},
		"hexBackgroundColor": "#0f172a",
	}

	claims := jwt.MapClaims{
		"iss":     sa.ClientEmail,
		"aud":     "google",
		"typ":     "savetowallet",
		"iat":     time.Now().Unix(),
		"origins": []string{w.cfg.PublicURL},
		"payload": map[string]any{
			"genericObjects": []any{genericObject},
		},
	}

	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	signed, err := tok.SignedString(privKey)
	if err != nil {
		return "", fmt.Errorf("podpisanie JWT Google Wallet: %w", err)
	}
	return "https://pay.google.com/gp/v/save/" + signed, nil
}

// GenerateApplePKPass builds a signed .pkpass archive.
func (w *WalletService) GenerateApplePKPass(info BadgeInfo) ([]byte, error) {
	if !w.IsAppleConfigured() {
		return nil, fmt.Errorf("Apple Wallet nie jest skonfigurowany")
	}

	passObj := map[string]any{
		"formatVersion":      1,
		"passTypeIdentifier": w.cfg.ApplePassTypeID,
		"serialNumber":       info.Token,
		"teamIdentifier":     w.cfg.ApplePassTeamID,
		"organizationName":   "OSM I i II st. im. H. Wieniawskiego w Łodzi",
		"description":        "Karta dostępu do szkoły",
		"backgroundColor":    "rgb(15, 23, 42)",
		"foregroundColor":    "rgb(255, 255, 255)",
		"labelColor":         "rgb(148, 163, 184)",
		"barcode": map[string]any{
			"message":         info.Token,
			"format":          "PKBarcodeFormatQR",
			"messageEncoding": "iso-8859-1",
		},
		"barcodes": []map[string]any{
			{
				"message":         info.Token,
				"format":          "PKBarcodeFormatQR",
				"messageEncoding": "iso-8859-1",
			},
		},
		"generic": map[string]any{
			"primaryFields": []map[string]any{
				{
					"key":   "person",
					"label": "OSOBA",
					"value": info.FullName,
				},
			},
			"secondaryFields": []map[string]any{
				{
					"key":   "role",
					"label": "ROLA",
					"value": info.RoleLabel,
				},
				{
					"key":   "class",
					"label": "KLASA",
					"value": info.ClassName,
				},
			},
		},
	}

	passJSON, err := json.MarshalIndent(passObj, "", "  ")
	if err != nil {
		return nil, err
	}

	icon1x := makeSolidIcon(29)
	icon2x := makeSolidIcon(58)

	files := map[string][]byte{
		"pass.json":   passJSON,
		"icon.png":    icon1x,
		"icon@2x.png": icon2x,
	}

	manifest := map[string]string{}
	for name, data := range files {
		sum := sha1.Sum(data)
		manifest[name] = hex.EncodeToString(sum[:])
	}
	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	files["manifest.json"] = manifestJSON

	sig, err := w.signManifest(manifestJSON)
	if err != nil {
		return nil, err
	}
	files["signature"] = sig

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		fw, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := fw.Write(data); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (w *WalletService) signManifest(manifest []byte) ([]byte, error) {
	certPair, err := tls.LoadX509KeyPair(w.cfg.ApplePassCertPath, w.cfg.ApplePassKeyPath)
	if err != nil {
		return nil, fmt.Errorf("odczyt certyfikatu Apple Pass: %w", err)
	}
	leafCert, err := x509.ParseCertificate(certPair.Certificate[0])
	if err != nil {
		return nil, err
	}

	sd, err := pkcs7.NewSignedData(manifest)
	if err != nil {
		return nil, err
	}

	var chain []*x509.Certificate
	if w.cfg.ApplePassWWDRPath != "" {
		if wwdrPEM, err := os.ReadFile(w.cfg.ApplePassWWDRPath); err == nil {
			if block, _ := pem.Decode(wwdrPEM); block != nil {
				if wwdrCert, err := x509.ParseCertificate(block.Bytes); err == nil {
					chain = append(chain, wwdrCert)
				}
			}
		}
	}

	if err := sd.AddSignerChain(leafCert, certPair.PrivateKey, chain, pkcs7.SignerInfoConfig{}); err != nil {
		return nil, err
	}
	sd.Detach()
	return sd.Finish()
}

func makeSolidIcon(size int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), &image.Uniform{color.RGBA{15, 23, 42, 255}}, image.Point{}, draw.Src)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
