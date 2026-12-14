package tts

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDesignVoiceRetriesTransient5xxAndClampsReference(t *testing.T) {
	var attempts int32
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n < 3 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"status":502,"message":"upstream_unavailable"}`))
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		audio := PCM16WAV(make([]byte, 48000), 24000)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{{
				"id": "cand-1", "index": 0,
				"audio_base64": base64.StdEncoding.EncodeToString(audio),
				"sample_rate":  24000, "duration_ms": 1000,
				"text": "试听", "language": "zh",
			}},
		})
	}))
	defer srv.Close()

	client := NewFish(srv.URL, "test-key")
	cands, err := client.DesignVoice(context.Background(), FishVoiceDesignRequest{
		Instruction:   "温柔的女声",
		ReferenceText: strings.Repeat("试", 200),
		Language:      "zh",
		N:             2,
	})
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Fatalf("expected 3 attempts, got %d", got)
	}
	if len(cands) != 1 || len(cands[0].Audio) < 44 {
		t.Fatalf("unexpected candidates: %+v", cands)
	}
	ref, _ := got["reference_text"].(string)
	if n := len([]rune(ref)); n != 150 {
		t.Fatalf("reference_text should be clamped to 150, got %d", n)
	}
}

func TestDesignVoiceDoesNotRetryPaymentRequired(t *testing.T) {
	var attempts int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"status":402,"message":"No API credit for the model you called"}`))
	}))
	defer srv.Close()

	client := NewFish(srv.URL, "test-key")
	_, err := client.DesignVoice(context.Background(), FishVoiceDesignRequest{
		Instruction: "测试", ReferenceText: "试听", Language: "zh", N: 1,
	})
	if err == nil {
		t.Fatal("expected payment error")
	}
	var fe *FishHTTPError
	if !errors.As(err, &fe) || fe.Status != http.StatusPaymentRequired {
		t.Fatalf("expected FishHTTPError 402, got %v", err)
	}
	if got := atomic.LoadInt32(&attempts); got != 1 {
		t.Fatalf("402 should not be retried, got %d attempts", got)
	}
}

// 克隆音色合成走 /v1/tts，FishAudio 偶发 502 时同样要退避重试，
// 且重试必须带上完整请求体（第一次已经读掉 body 的话上游会直接 400）。
func TestSynthesizeRetriesTransient5xxWithBody(t *testing.T) {
	var attempts int32
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		raw, _ := io.ReadAll(r.Body)
		if n == 1 {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"status":502,"message":"upstream_unavailable"}`))
			return
		}
		_ = json.Unmarshal(raw, &lastBody)
		_, _ = w.Write(PCM16WAV(make([]byte, 48000), 24000))
	}))
	defer srv.Close()

	client := NewFish(srv.URL, "test-key")
	audio, err := client.Synthesize(context.Background(), "测试克隆音色", "voice-1", "s3-pro-free", 1)
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if len(audio) < 44 {
		t.Fatalf("expected WAV audio, got %d bytes", len(audio))
	}
	if got := atomic.LoadInt32(&attempts); got != 2 {
		t.Fatalf("expected 2 attempts, got %d", got)
	}
	if lastBody["text"] != "测试克隆音色" || lastBody["reference_id"] != "voice-1" {
		t.Fatalf("retry lost request body: %v", lastBody)
	}
}
