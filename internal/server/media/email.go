package media

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"html"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"wejscia/internal/config"
)

type Mailer struct {
	cfg    *config.ServerConfig
	wallet *WalletService

	mu   sync.RWMutex
	jobs map[string]*BulkEmailJob
}

type BulkEmailJob struct {
	ID     string   `json:"id"`
	Total  int      `json:"total"`
	Sent   int      `json:"sent"`
	Failed int      `json:"failed"`
	Done   bool     `json:"done"`
	Errors []string `json:"errors,omitempty"`
}

func NewMailer(cfg *config.ServerConfig, wallet *WalletService) *Mailer {
	return &Mailer{
		cfg:    cfg,
		wallet: wallet,
		jobs:   make(map[string]*BulkEmailJob),
	}
}

func (m *Mailer) IsConfigured() bool {
	return m.cfg.SMTPHost != "" && m.cfg.SMTPFrom != ""
}

func (m *Mailer) SendBadgeEmail(info BadgeInfo) error {
	if !m.IsConfigured() {
		return fmt.Errorf("serwer SMTP nie jest skonfigurowany")
	}
	if strings.TrimSpace(info.Email) == "" {
		return fmt.Errorf("brak adresu e-mail dla osoby: %s", info.FullName)
	}

	qrBytes, err := GenerateQRPNG(info.Token, 320)
	if err != nil {
		return err
	}
	pdfBytes, err := GenerateSingleBadgePDF(info)
	if err != nil {
		return err
	}

	googleBtn := ""
	if m.wallet != nil && m.wallet.IsGoogleConfigured() {
		if gURL, err := m.wallet.GenerateGoogleWalletURL(info); err == nil {
			googleBtn = fmt.Sprintf(`<a href="%s" style="display:inline-block;margin:6px 6px 6px 0;padding:10px 18px;background:#111827;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">Dodaj do Google Wallet</a>`, html.EscapeString(gURL))
		}
	}

	appleURL := fmt.Sprintf("%s/karta/%s", m.cfg.PublicURL, info.Token)
	appleLabel := "Otwórz kartę w telefonie (iOS / PWA)"
	if m.wallet != nil && m.wallet.IsAppleConfigured() {
		appleURL = fmt.Sprintf("%s/api/wallet/apple/%s.pkpass", m.cfg.PublicURL, info.Token)
		appleLabel = "Dodaj do Apple Wallet"
	}
	appleBtn := fmt.Sprintf(`<a href="%s" style="display:inline-block;margin:6px 0;padding:10px 18px;background:#0f172a;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">%s</a>`, html.EscapeString(appleURL), appleLabel)

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html lang="pl">
<head><meta charset="utf-8"></head>
<body style="font-family:Segoe UI,Arial,sans-serif;background:#f8fafc;color:#0f172a;margin:0;padding:24px;">
  <div style="max-width:560px;margin:0 auto;background:#ffffff;border:1px solid #e2e8f0;border-radius:12px;overflow:hidden;">
    <div style="background:#0f172a;color:#ffffff;padding:20px 24px;">
      <div style="font-size:16px;font-weight:700;">OSM I i II st. im. H. Wieniawskiego w Łodzi</div>
      <div style="font-size:13px;color:#cbd5e1;margin-top:4px;">System Kontroli Dostępu</div>
    </div>
    <div style="padding:24px;">
      <p style="margin-top:0;">Dzień dobry,</p>
      <p>w załączeniu przesyłamy indywidualny kod QR uprawniający do wejścia i wyjścia z budynku szkoły:</p>
      <div style="background:#f1f5f9;border-radius:8px;padding:12px 16px;margin:16px 0;">
        <div><strong>Osoba:</strong> %s</div>
        <div><strong>Rola:</strong> %s</div>
        <div><strong>Klasa:</strong> %s</div>
      </div>
      <div style="text-align:center;margin:20px 0;">
        <img src="cid:qrcode.png" alt="Kod QR" style="width:220px;height:220px;border:1px solid #e2e8f0;border-radius:8px;padding:8px;background:#fff;">
      </div>
      <div style="text-align:center;margin:20px 0;">
        %s %s
      </div>
      <p style="font-size:13px;color:#475569;">W załączniku znajduje się również identyfikator w formacie PDF gotowy do wydruku.</p>
      <p style="font-size:12px;color:#64748b;margin-bottom:0;">Wiadomość wygenerowana automatycznie przez system wejscia.sosnowa.it.</p>
    </div>
  </div>
</body>
</html>`,
		html.EscapeString(info.FullName),
		html.EscapeString(info.RoleLabel),
		html.EscapeString(info.ClassName),
		googleBtn,
		appleBtn,
	)

	msgBytes, err := buildMIMEMessage(
		m.cfg.SMTPFrom,
		info.Email,
		fmt.Sprintf("Karta dostępu QR — %s (OSM Sosnowa)", info.FullName),
		htmlBody,
		qrBytes,
		pdfBytes,
	)
	if err != nil {
		return err
	}

	return m.sendSMTP(info.Email, msgBytes)
}

func (m *Mailer) EnqueueBulk(items []BadgeInfo) string {
	jobID := uuid.NewString()
	job := &BulkEmailJob{
		ID:    jobID,
		Total: len(items),
	}
	m.mu.Lock()
	m.jobs[jobID] = job
	m.mu.Unlock()

	go func() {
		for _, item := range items {
			err := m.SendBadgeEmail(item)
			m.mu.Lock()
			if err != nil {
				job.Failed++
				if len(job.Errors) < 10 {
					job.Errors = append(job.Errors, fmt.Sprintf("%s: %v", item.FullName, err))
				}
			} else {
				job.Sent++
			}
			m.mu.Unlock()
			time.Sleep(100 * time.Millisecond)
		}
		m.mu.Lock()
		job.Done = true
		m.mu.Unlock()
	}()

	return jobID
}

func (m *Mailer) GetJob(id string) (*BulkEmailJob, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	j, ok := m.jobs[id]
	if !ok {
		return nil, false
	}
	copyJob := *j
	copyJob.Errors = append([]string(nil), j.Errors...)
	return &copyJob, true
}

func (m *Mailer) sendSMTP(to string, msg []byte) error {
	addr := fmt.Sprintf("%s:%d", m.cfg.SMTPHost, m.cfg.SMTPPort)
	var auth smtp.Auth
	if m.cfg.SMTPUser != "" {
		auth = smtp.PlainAuth("", m.cfg.SMTPUser, m.cfg.SMTPPass, m.cfg.SMTPHost)
	}

	if m.cfg.SMTPPort == 465 && m.cfg.SMTPTLS {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: m.cfg.SMTPHost})
		if err != nil {
			return err
		}
		c, err := smtp.NewClient(conn, m.cfg.SMTPHost)
		if err != nil {
			return err
		}
		defer c.Close()
		if auth != nil {
			if err := c.Auth(auth); err != nil {
				return err
			}
		}
		if err := c.Mail(m.cfg.SMTPFrom); err != nil {
			return err
		}
		if err := c.Rcpt(to); err != nil {
			return err
		}
		w, err := c.Data()
		if err != nil {
			return err
		}
		if _, err := w.Write(msg); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		return c.Quit()
	}

	c, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer c.Close()

	if m.cfg.SMTPTLS {
		host, _, _ := net.SplitHostPort(addr)
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(&tls.Config{ServerName: host}); err != nil {
				return err
			}
		}
	}
	if auth != nil {
		if err := c.Auth(auth); err != nil {
			return err
		}
	}
	if err := c.Mail(m.cfg.SMTPFrom); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func buildMIMEMessage(from, to, subject, htmlBody string, qrPNG, pdfBytes []byte) ([]byte, error) {
	var buf bytes.Buffer
	mixedWriter := multipart.NewWriter(&buf)

	headers := fmt.Sprintf(
		"From: %s\r\nTo: %s\r\nSubject: =?UTF-8?B?%s?=\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%q\r\n\r\n",
		from, to, base64.StdEncoding.EncodeToString([]byte(subject)), mixedWriter.Boundary(),
	)
	buf.WriteString(headers)

	// multipart/related part for HTML + inline QR
	var relBuf bytes.Buffer
	relWriter := multipart.NewWriter(&relBuf)

	relPartHeader := textproto.MIMEHeader{}
	relPartHeader.Set("Content-Type", fmt.Sprintf("multipart/related; boundary=%q", relWriter.Boundary()))
	relPart, err := mixedWriter.CreatePart(relPartHeader)
	if err != nil {
		return nil, err
	}

	htmlHeader := textproto.MIMEHeader{}
	htmlHeader.Set("Content-Type", "text/html; charset=UTF-8")
	htmlHeader.Set("Content-Transfer-Encoding", "base64")
	hp, err := relWriter.CreatePart(htmlHeader)
	if err != nil {
		return nil, err
	}
	_, _ = hp.Write([]byte(wrapBase64([]byte(htmlBody))))

	qrHeader := textproto.MIMEHeader{}
	qrHeader.Set("Content-Type", "image/png; name=\"qrcode.png\"")
	qrHeader.Set("Content-Transfer-Encoding", "base64")
	qrHeader.Set("Content-ID", "<qrcode.png>")
	qrHeader.Set("Content-Disposition", "inline; filename=\"qrcode.png\"")
	qp, err := relWriter.CreatePart(qrHeader)
	if err != nil {
		return nil, err
	}
	_, _ = qp.Write([]byte(wrapBase64(qrPNG)))
	_ = relWriter.Close()
	_, _ = relPart.Write(relBuf.Bytes())

	// PDF attachment
	pdfHeader := textproto.MIMEHeader{}
	pdfHeader.Set("Content-Type", "application/pdf; name=\"identyfikator.pdf\"")
	pdfHeader.Set("Content-Transfer-Encoding", "base64")
	pdfHeader.Set("Content-Disposition", "attachment; filename=\"identyfikator.pdf\"")
	pp, err := mixedWriter.CreatePart(pdfHeader)
	if err != nil {
		return nil, err
	}
	_, _ = pp.Write([]byte(wrapBase64(pdfBytes)))

	_ = mixedWriter.Close()
	return buf.Bytes(), nil
}

func wrapBase64(data []byte) string {
	encoded := base64.StdEncoding.EncodeToString(data)
	var sb strings.Builder
	for i := 0; i < len(encoded); i += 76 {
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		sb.WriteString(encoded[i:end])
		sb.WriteString("\r\n")
	}
	return sb.String()
}
