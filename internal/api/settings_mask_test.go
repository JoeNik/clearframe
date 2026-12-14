package api

import (
	"encoding/json"
	"strings"
	"testing"

	"jxivideo/internal/store"
)

// 回归：保存设置时 readJSON 会复用切片的底层数组。若 old 只是 Settings() 的
// 值拷贝，解码提交的脱敏 Key 会连带改写 old，preserveSecrets 就会把掩码
// 当成旧值保留下来并写进数据库。这里按保存链路复现一次。
func TestSaveDecodeDoesNotClobberSavedProviderKey(t *testing.T) {
	key := "sk-real-secret-value-1234567890"
	base := store.DefaultSettings()
	// 容量大于长度，和线上 JSON 反序列化出来的切片形态一致，解码会复用数组。
	providers := make([]store.TTSAIProvider, 1, 4)
	providers[0] = store.TTSAIProvider{ID: "p1", APIKey: key}
	base.TTS.Enhance.Providers = providers

	cfg := base.Clone()
	old := cfg.Clone()
	body := `{"tts":{"enhance":{"providers":[{"id":"p1","apiKey":"abcd****wxyz"}]}}}`
	dec := json.NewDecoder(strings.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		t.Fatal(err)
	}
	preserveSecrets(&cfg, old)

	if got := cfg.TTS.Enhance.Providers[0].APIKey; got != key {
		t.Fatalf("脱敏值被当成旧值写回: %q", got)
	}
	if got := base.TTS.Enhance.Providers[0].APIKey; got != key {
		t.Fatalf("解码污染了 Store 的共享切片: %q", got)
	}
}

// MiMo 多 Key：后台回显每个 Key 的掩码，原样保存不能丢 Key；
// 保留一条掩码并新增一条时，只替换被删除的那条。
func TestPreserveSecretsKeepsMimoMultiKeys(t *testing.T) {
	base := store.DefaultSettings()
	base.TTS.APIKey = "test-key-alpha-1111\ntest-key-beta-2222"

	masked := maskedSettings(base)
	if masked.TTS.APIKey == base.TTS.APIKey || !strings.Contains(masked.TTS.APIKey, "****") ||
		strings.Contains(masked.TTS.APIKey, "alpha") || strings.Contains(masked.TTS.APIKey, "beta") {
		t.Fatalf("多 Key 没有逐行脱敏: %q", masked.TTS.APIKey)
	}
	cfg := base.Clone()
	old := cfg.Clone()
	body, _ := json.Marshal(map[string]any{"tts": map[string]any{"apiKey": masked.TTS.APIKey}})
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	preserveSecrets(&cfg, old)
	if cfg.TTS.APIKey != base.TTS.APIKey {
		t.Fatalf("原样保存后 Key 被改写: %q", cfg.TTS.APIKey)
	}

	lines := strings.Split(masked.TTS.APIKey, "\n")
	cfg2 := base.Clone()
	old2 := cfg2.Clone()
	body2, _ := json.Marshal(map[string]any{"tts": map[string]any{
		"apiKey": lines[0] + "\ntest-key-gamma-3333",
	}})
	if err := json.Unmarshal(body2, &cfg2); err != nil {
		t.Fatal(err)
	}
	preserveSecrets(&cfg2, old2)
	want := "test-key-alpha-1111\ntest-key-gamma-3333"
	if cfg2.TTS.APIKey != want {
		t.Fatalf("删除旧 Key 并新增后结果不对: %q", cfg2.TTS.APIKey)
	}
}

// 回归：maskedSettings 不能修改传入的 Settings（Providers 切片会共享底层数组）。
// 之前的实现会把 Store 内存里的真实密钥逐步改成 ****，随后任意保存都会落库。
func TestMaskedSettingsDoesNotMutateSource(t *testing.T) {
	key := "test-provider-key-0123456789"
	cfg := store.Settings{}
	cfg.TTS.Enhance.Providers = []store.TTSAIProvider{{ID: "p1", APIKey: key}}
	cfg.TTS.Fish.APIKey = key

	first := maskedSettings(cfg)
	if cfg.TTS.Enhance.Providers[0].APIKey != key || cfg.TTS.Fish.APIKey != key {
		t.Fatalf("原配置被脱敏污染: %q / %q",
			cfg.TTS.Enhance.Providers[0].APIKey, cfg.TTS.Fish.APIKey)
	}
	if first.TTS.Enhance.Providers[0].APIKey == key || first.TTS.Fish.APIKey == key {
		t.Fatal("返回值没有脱敏")
	}

	second := maskedSettings(cfg)
	if second.TTS.Enhance.Providers[0].APIKey != first.TTS.Enhance.Providers[0].APIKey {
		t.Fatalf("重复脱敏结果不稳定: %q -> %q",
			first.TTS.Enhance.Providers[0].APIKey, second.TTS.Enhance.Providers[0].APIKey)
	}
	if cfg.TTS.Enhance.Providers[0].APIKey != key {
		t.Fatalf("第二次脱敏污染了原配置: %q", cfg.TTS.Enhance.Providers[0].APIKey)
	}
}
