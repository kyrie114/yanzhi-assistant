package mailer

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"

	"yanzhi/server/internal/apperr"
)

func TestSMTPMailerUnconfiguredReturnsMailUnavailable(t *testing.T) {
	m := NewSMTPMailer("", 587, "", "", "")
	if err := m.Probe(context.Background()); !errors.Is(err, apperr.ErrMailDown) {
		t.Fatalf("expected ErrMailDown from Probe, got %v", err)
	}
	if err := m.Send(context.Background(), Message{To: "a@example.com", Subject: "hi", Body: "body"}); !errors.Is(err, apperr.ErrMailDown) {
		t.Fatalf("expected ErrMailDown from Send, got %v", err)
	}
}

func TestMemoryMailerRecordsAndErrors(t *testing.T) {
	mm := &MemoryMailer{}
	if err := mm.Probe(context.Background()); err != nil {
		t.Fatalf("unexpected probe error: %v", err)
	}
	if err := mm.Send(context.Background(), Message{To: "u@example.edu.cn", Subject: "验证邮箱", Body: "token=abc"}); err != nil {
		t.Fatalf("unexpected send error: %v", err)
	}
	if sent := mm.Sent(); len(sent) != 1 || sent[0].To != "u@example.edu.cn" {
		t.Fatalf("unexpected sent messages: %+v", sent)
	}

	mm.ProbeErr = apperr.ErrMailDown
	if err := mm.Probe(context.Background()); !errors.Is(err, apperr.ErrMailDown) {
		t.Fatalf("expected ProbeErr, got %v", err)
	}
}

func TestSMTPMailerMockServerProbeAndSend(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	var mu sync.Mutex
	var received string
	done := make(chan struct{})

	go func() {
		defer close(done)
		// 1st connection: Probe (connect & immediate close)
		c1, err := ln.Accept()
		if err != nil {
			return
		}
		_ = c1.Close()

		// 2nd connection: Send
		c2, err := ln.Accept()
		if err != nil {
			return
		}
		defer c2.Close()
		_, _ = c2.Write([]byte("220 localhost ESMTP\r\n"))
		r := bufio.NewReader(c2)
		inData := false
		var dataBuf strings.Builder
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				break
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					_, _ = c2.Write([]byte("250 OK\r\n"))
					continue
				}
				dataBuf.WriteString(line)
				continue
			}
			upper := strings.ToUpper(line)
			switch {
			case strings.HasPrefix(upper, "EHLO") || strings.HasPrefix(upper, "HELO"):
				_, _ = c2.Write([]byte("250-localhost\r\n250 OK\r\n"))
			case strings.HasPrefix(upper, "MAIL FROM") || strings.HasPrefix(upper, "RCPT TO"):
				_, _ = c2.Write([]byte("250 OK\r\n"))
			case strings.HasPrefix(upper, "DATA"):
				inData = true
				_, _ = c2.Write([]byte("354 End data\r\n"))
			case strings.HasPrefix(upper, "QUIT"):
				_, _ = c2.Write([]byte("221 Bye\r\n"))
				mu.Lock()
				received = dataBuf.String()
				mu.Unlock()
				return
			default:
				_, _ = c2.Write([]byte("250 OK\r\n"))
			}
		}
	}()

	_, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	m := NewSMTPMailer("127.0.0.1", port, "", "", "noreply@yanzhi.local")
	if err := m.Probe(context.Background()); err != nil {
		t.Fatalf("Probe failed: %v", err)
	}
	if err := m.Send(context.Background(), Message{
		To:      "student@example.edu.cn",
		Subject: "验证您的研智助手邮箱",
		Body:    "请打开链接：\nhttps://yanzhi.local/verify?token=t1",
	}); err != nil {
		t.Fatalf("Send failed: %v", err)
	}
	<-done
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(received, "Subject: 验证您的研智助手邮箱") || !strings.Contains(received, "token=t1") {
		t.Fatalf("unexpected raw SMTP payload: %q", received)
	}
}
