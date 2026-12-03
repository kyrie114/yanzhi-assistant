package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"sync"
	"time"

	"yanzhi/server/internal/apperr"
)

const defaultTimeout = 5 * time.Second

// Message represents a plain-text UTF-8 email message.
type Message struct {
	To      string
	Subject string
	Body    string
}

// Mailer probes mail transport readiness and sends transactional emails.
type Mailer interface {
	Probe(ctx context.Context) error
	Send(ctx context.Context, msg Message) error
}

// SMTPMailer sends emails over SMTP with optional STARTTLS and PLAIN authentication.
type SMTPMailer struct {
	Host    string
	Port    int
	User    string
	Pass    string
	From    string
	Timeout time.Duration
}

// NewSMTPMailer builds an SMTPMailer with safe defaults when port or from are omitted.
func NewSMTPMailer(host string, port int, user, pass, from string) *SMTPMailer {
	if port <= 0 {
		port = 587
	}
	if strings.TrimSpace(from) == "" {
		from = "noreply@yanzhi.local"
	}
	return &SMTPMailer{
		Host:    strings.TrimSpace(host),
		Port:    port,
		User:    user,
		Pass:    pass,
		From:    strings.TrimSpace(from),
		Timeout: defaultTimeout,
	}
}

func (m *SMTPMailer) addr() (string, error) {
	if m == nil || m.Host == "" {
		return "", apperr.ErrMailDown
	}
	port := m.Port
	if port <= 0 {
		port = 587
	}
	return net.JoinHostPort(m.Host, strconv.Itoa(port)), nil
}

func (m *SMTPMailer) dial(ctx context.Context) (net.Conn, error) {
	target, err := m.addr()
	if err != nil {
		return nil, err
	}
	timeout := m.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", target)
	if err != nil {
		return nil, apperr.ErrMailDown
	}
	return conn, nil
}

// Probe tests TCP reachability of the configured SMTP endpoint without enumerating users.
func (m *SMTPMailer) Probe(ctx context.Context) error {
	conn, err := m.dial(ctx)
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

// Send connects to SMTP, upgrades via STARTTLS when advertised, authenticates if configured, and transmits msg.
func (m *SMTPMailer) Send(ctx context.Context, msg Message) error {
	if strings.TrimSpace(msg.To) == "" {
		return fmt.Errorf("recipient email is required")
	}
	conn, err := m.dial(ctx)
	if err != nil {
		return err
	}
	timeout := m.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(timeout))
	}

	client, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		_ = conn.Close()
		return apperr.ErrMailDown
	}
	defer func() { _ = client.Close() }()

	if ok, _ := client.Extension("STARTTLS"); ok {
		if err := client.StartTLS(&tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}
	if m.User != "" {
		auth := smtp.PlainAuth("", m.User, m.Pass, m.Host)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(m.From); err != nil {
		return err
	}
	if err := client.Rcpt(msg.To); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	payload := buildPlainTextPayload(m.From, msg)
	if _, err := w.Write([]byte(payload)); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func buildPlainTextPayload(from string, msg Message) string {
	var b strings.Builder
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + msg.To + "\r\n")
	b.WriteString("Subject: " + sanitizeHeader(msg.Subject) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("\r\n")
	b.WriteString(strings.ReplaceAll(msg.Body, "\n", "\r\n"))
	return b.String()
}

func sanitizeHeader(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

// MemoryMailer is a concurrency-safe Mailer recording sent messages in memory for tests.
type MemoryMailer struct {
	mu       sync.Mutex
	sent     []Message
	ProbeErr error
	SendErr  error
}

func (m *MemoryMailer) Probe(_ context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ProbeErr
}

func (m *MemoryMailer) Send(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.SendErr != nil {
		return m.SendErr
	}
	m.sent = append(m.sent, msg)
	return nil
}

func (m *MemoryMailer) Sent() []Message {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Message, len(m.sent))
	copy(out, m.sent)
	return out
}
