package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yanzhi/server/internal/provider"
)

func strPtr(s string) *string { return &s }

func TestDynamicGatewayHotSwapOpenAIToAnthropic(t *testing.T) {
	var openaiHits, anthropicHits atomic.Int32

	openaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		openaiHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"from-openai\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer openaiSrv.Close()

	anthropicSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ant-key" || r.Header.Get("anthropic-version") == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		anthropicHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"from-anthropic\"}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer anthropicSrv.Close()

	gw := NewDynamicGateway(provider.Client{}, []time.Duration{10 * time.Millisecond}, nil)
	c1, err := gw.Create("chat", provider.PutInput{
		Name:      "mock-openai",
		Protocol:  provider.ProtocolOpenAI,
		BaseURL:   openaiSrv.URL,
		ModelName: "gpt-mock",
		APIKey:    strPtr("oa-key"),
	})
	if err != nil {
		t.Fatalf("create openai: %v", err)
	}
	c2, err := gw.Create("chat", provider.PutInput{
		Name:      "mock-anthropic",
		Protocol:  provider.ProtocolAnthropic,
		BaseURL:   anthropicSrv.URL,
		ModelName: "claude-mock",
		APIKey:    strPtr("ant-key"),
	})
	if err != nil {
		t.Fatalf("create anthropic: %v", err)
	}
	if !c1.IsActive || c2.IsActive {
		t.Fatalf("expected c1 active initially, got c1=%v c2=%v", c1.IsActive, c2.IsActive)
	}

	var buf strings.Builder
	err = gw.Stream(context.Background(), provider.CallMeta{RequestID: "req-1"}, "sys", "hi", func(d string) error {
		buf.WriteString(d)
		return nil
	})
	if err != nil || buf.String() != "from-openai" {
		t.Fatalf("openai stream failed: err=%v out=%q", err, buf.String())
	}

	if _, err := gw.Activate(c2.ID); err != nil {
		t.Fatalf("activate anthropic: %v", err)
	}
	buf.Reset()
	err = gw.Stream(context.Background(), provider.CallMeta{RequestID: "req-2"}, "sys", "hi", func(d string) error {
		buf.WriteString(d)
		return nil
	})
	if err != nil || buf.String() != "from-anthropic" {
		t.Fatalf("anthropic stream failed: err=%v out=%q", err, buf.String())
	}

	if openaiHits.Load() != 1 || anthropicHits.Load() != 1 {
		t.Fatalf("unexpected hit counts: openai=%d anthropic=%d", openaiHits.Load(), anthropicHits.Load())
	}
}

func TestDynamicGatewayRetryTimeoutAndNoRetryAfterDelta(t *testing.T) {
	var hits503 atomic.Int32
	srv503 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits503.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv503.Close()

	gw := NewDynamicGateway(provider.Client{
		HTTP: &http.Client{Transport: &http.Transport{ResponseHeaderTimeout: 120 * time.Millisecond}},
	}, []time.Duration{20 * time.Millisecond, 20 * time.Millisecond}, nil)
	_, err := gw.Create("chat", provider.PutInput{
		Name:      "failing",
		Protocol:  provider.ProtocolOpenAI,
		BaseURL:   srv503.URL,
		ModelName: "gpt-fail",
		APIKey:    strPtr("k"),
	})
	if err != nil {
		t.Fatalf("create failing: %v", err)
	}
	if err := gw.Stream(context.Background(), provider.CallMeta{RequestID: "req-503"}, "sys", "q", func(string) error { return nil }); err == nil {
		t.Fatal("expected error on 503")
	}
	if got := hits503.Load(); got != 3 {
		t.Fatalf("expected 3 attempts (1 + 2 retries), got %d", got)
	}

	// Timeout test
	srvSlow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(350 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srvSlow.Close()
	cSlow, _ := gw.Create("chat", provider.PutInput{
		Name:      "slow",
		Protocol:  provider.ProtocolOpenAI,
		BaseURL:   srvSlow.URL,
		ModelName: "gpt-slow",
		APIKey:    strPtr("k"),
	})
	_, _ = gw.Activate(cSlow.ID)
	start := time.Now()
	if err := gw.Stream(context.Background(), provider.CallMeta{RequestID: "req-timeout"}, "sys", "q", func(string) error { return nil }); err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed < 300*time.Millisecond {
		t.Fatalf("expected timeout retries to wait >=300ms, got %v", elapsed)
	}

	// Stream mid-drop must NOT retry after first delta is emitted
	var dropHits atomic.Int32
	srvDrop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dropHits.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		flusher.Flush()
		// Close without [DONE] while truncating
		hj, ok := w.(http.Hijacker)
		if ok {
			conn, _, err := hj.Hijack()
			if err == nil {
				_ = conn.Close()
				return
			}
		}
	}))
	defer srvDrop.Close()
	cDrop, _ := gw.Create("chat", provider.PutInput{
		Name:      "drop",
		Protocol:  provider.ProtocolOpenAI,
		BaseURL:   srvDrop.URL,
		ModelName: "gpt-drop",
		APIKey:    strPtr("k"),
	})
	_, _ = gw.Activate(cDrop.ID)
	var seen strings.Builder
	_ = gw.Stream(context.Background(), provider.CallMeta{RequestID: "req-drop"}, "sys", "q", func(d string) error {
		seen.WriteString(d)
		return nil
	})
	if seen.String() != "partial" {
		t.Fatalf("expected partial delta, got %q", seen.String())
	}
	if dropHits.Load() != 1 {
		t.Fatalf("expected no retry after emitted delta, got %d hits", dropHits.Load())
	}
}
