package tts

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestMimoClientRetriesNextKeyOnQuotaError(t *testing.T) {
	want := []byte("RIFFdemo-audio")
	var mu sync.Mutex
	var auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		auths = append(auths, auth)
		mu.Unlock()
		if strings.HasSuffix(auth, "k1") {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"error":{"message":"insufficient balance"}}`))
			return
		}
		if r.Header.Get("api-key") == "" {
			t.Errorf("缺少 api-key 请求头")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"audio":{"data":"` +
			base64.StdEncoding.EncodeToString(want) + `"}}}]}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k1\nk2", "clone", "preset", "design", 0)
	c.Rotator = NewKeyRotator()
	audio, err := c.Synthesize(context.Background(), SynthRequest{
		Mode: ModePreset, Text: "你好", Format: "wav",
	})
	if err != nil {
		t.Fatalf("第二个 Key 应该成功: %v", err)
	}
	if string(audio) != string(want) {
		t.Fatalf("音频内容不对: %q", audio)
	}
	mu.Lock()
	count := len(auths)
	mu.Unlock()
	if count != 2 || !strings.HasSuffix(auths[0], "k1") || !strings.HasSuffix(auths[1], "k2") {
		t.Fatalf("应依次尝试两个 Key，实际: %v", auths)
	}
	// k1 进入冷却后，下一次请求应直接从 k2 开始。
	mu.Lock()
	auths = nil
	mu.Unlock()
	if _, err := c.Synthesize(context.Background(), SynthRequest{
		Mode: ModePreset, Text: "再来", Format: "wav",
	}); err != nil {
		t.Fatalf("冷却后应使用可用 Key: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(auths) != 1 || !strings.HasSuffix(auths[0], "k2") {
		t.Fatalf("冷却中的 Key 不应被优先尝试: %v", auths)
	}
}

func TestMimoClientAllKeysExhausted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":{"message":"余额不足"}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k1\nk2", "clone", "preset", "design", 0)
	c.Rotator = NewKeyRotator()
	_, err := c.Synthesize(context.Background(), SynthRequest{
		Mode: ModePreset, Text: "你好", Format: "wav",
	})
	if err == nil {
		t.Fatal("全部 Key 失败时应返回错误")
	}
	if !strings.Contains(err.Error(), "余额不足") || !strings.Contains(err.Error(), "已尝试 2 个 Key") {
		t.Fatalf("错误信息不对: %v", err)
	}
}

func TestMimoClientDoesNotRetryNonKeyError(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"text too long"}}`))
	}))
	defer srv.Close()

	c := New(srv.URL, "k1\nk2", "clone", "preset", "design", 0)
	c.Rotator = NewKeyRotator()
	_, err := c.Synthesize(context.Background(), SynthRequest{
		Mode: ModePreset, Text: "你好", Format: "wav",
	})
	if err == nil || !strings.Contains(err.Error(), "text too long") {
		t.Fatalf("应返回原始错误: %v", err)
	}
	if calls != 1 {
		t.Fatalf("非 Key 错误不应换 Key，实际请求 %d 次", calls)
	}
}
