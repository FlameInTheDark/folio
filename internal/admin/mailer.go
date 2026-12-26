package admin

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"
)

type SMTPConfig struct {
	Host        string
	Port        int
	Username    string
	Password    string
	FromAddress string
	FromName    string
}

type Mailer struct {
	cfg SMTPConfig
}

func NewMailer(cfg SMTPConfig) *Mailer {
	if cfg.Port <= 0 {
		cfg.Port = 1025
	}
	if strings.TrimSpace(cfg.FromAddress) == "" {
		cfg.FromAddress = "no-reply@folio.local"
	}
	if strings.TrimSpace(cfg.FromName) == "" {
		cfg.FromName = "Folio"
	}
	return &Mailer{cfg: cfg}
}

func (m *Mailer) Configured() bool {
	return m != nil && strings.TrimSpace(m.cfg.Host) != ""
}

func (m *Mailer) SendInvitation(ctx context.Context, to, workspace, link string, expiresAt time.Time) error {
	if !m.Configured() {
		return nil
	}
	subject := fmt.Sprintf("You're invited to %s", workspace)
	body := fmt.Sprintf(
		"Hello,\r\n\r\nYou have been invited to join %s on Folio.\r\n\r\nAccept your invitation:\r\n%s\r\n\r\nThis link expires at %s UTC.\r\nIf you were not expecting this invitation, you can ignore this email.\r\n",
		workspace,
		link,
		expiresAt.UTC().Format(time.RFC3339),
	)
	msg := strings.Join([]string{
		"From: " + formatAddress(m.cfg.FromName, m.cfg.FromAddress),
		"To: " + to,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
		"",
		body,
	}, "\r\n")
	addr := net.JoinHostPort(m.cfg.Host, fmt.Sprintf("%d", m.cfg.Port))
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	deadline := time.Now().Add(20 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("unable to connect to SMTP server: %w", err)
	}
	_ = conn.SetDeadline(deadline)
	client, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("unable to start SMTP session: %w", err)
	}
	defer func() { _ = client.Close() }()
	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return fmt.Errorf("unable to start SMTP TLS: %w", err)
		}
	}
	if strings.TrimSpace(m.cfg.Username) != "" {
		auth := smtp.PlainAuth("", m.cfg.Username, m.cfg.Password, m.cfg.Host)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP authentication failed: %w", err)
		}
	}
	if err := client.Mail(m.cfg.FromAddress); err != nil {
		return fmt.Errorf("SMTP sender rejected: %w", err)
	}
	if err := client.Rcpt(to); err != nil {
		return fmt.Errorf("SMTP recipient rejected: %w", err)
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("SMTP data failed: %w", err)
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return fmt.Errorf("SMTP write failed: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("SMTP message rejected: %w", err)
	}
	return client.Quit()
}

func formatAddress(name, address string) string {
	if strings.TrimSpace(name) == "" {
		return address
	}
	return fmt.Sprintf("%q <%s>", name, address)
}
