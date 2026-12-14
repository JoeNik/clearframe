package tts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestSplitKeys(t *testing.T) {
	raw := " sk-a \nsk-b,sk-c;sk-a\n\n****\r\nsk-d"
	got := SplitKeys(raw)
	want := []string{"sk-a", "sk-b", "sk-c", "sk-d"}
	if len(got) != len(want) {
		t.Fatalf("数量不对: %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("第 %d 个 Key 不对: %#v", i, got)
		}
	}
}

func TestKeyRotatorOrderAndCooldown(t *testing.T) {
	r := NewKeyRotator()
	r.SetKeys([]string{"a", "b", "c"})

	first := r.Order()
	if strings.Join(first, "") != "abc" {
		t.Fatalf("首次顺序: %v", first)
	}
	second := r.Order()
	if strings.Join(second, "") != "bca" {
		t.Fatalf("轮转顺序: %v", second)
	}
	r.Fail("b", http.StatusPaymentRequired)
	third := r.Order()
	if len(third) != 3 || third[len(third)-1] != "b" {
		t.Fatalf("冷却中的 Key 应排在最后: %v", third)
	}
	// 列表更新不能丢掉冷却记录，也不能越界。
	r.SetKeys([]string{"a", "b", "c", "d"})
	fourth := r.Order()
	if len(fourth) != 4 || fourth[len(fourth)-1] != "b" {
		t.Fatalf("更新列表后冷却状态丢失: %v", fourth)
	}
}

func TestFishClientRetriesNextKeyOnQuotaError(t *testing.T) {
	var mu sync.Mutex
	var auths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		mu.Lock()
		auths = append(auths, auth)
		mu.Unlock()
		if strings.HasSuffix(auth, "k1") {
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"message":"insufficient balance"}`))
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(make([]byte, 100))
	}))
	defer srv.Close()

	fc := NewFish(srv.URL, "k1\nk2")
	fc.Rotator = NewKeyRotator()
	audio, err := fc.Synthesize(context.Background(), "你好", "", "s3-pro", 0)
	if err != nil {
		t.Fatalf("第二个 Key 应该成功: %v", err)
	}
	if len(audio) != 100 {
		t.Fatalf("音频长度不对: %d", len(audio))
	}
	mu.Lock()
	count := len(auths)
	mu.Unlock()
	if count != 2 || !strings.HasSuffix(auths[0], "k1") || !strings.HasSuffix(auths[1], "k2") {
		t.Fatalf("应依次尝试两个 Key，实际: %v", auths)
	}
}
