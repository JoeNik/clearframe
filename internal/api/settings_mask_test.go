package api

import (
	"testing"

	"jxivideo/internal/store"
)

// 回归：maskedSettings 不能修改传入的 Settings（Providers 切片会共享底层数组）。
// 之前的实现会把 Store 内存里的真实密钥逐步改成 ****，随后任意保存都会落库。
func TestMaskedSettingsDoesNotMutateSource(t *testing.T) {
	key := "test-provider-key-0123456789"
	cfg := store.Settings{}
	cfg.TTS.Enhance.Providers = []store.TTSAIProvider{{ID: "p1", APIKey: key}}

	first := maskedSettings(cfg)
	if cfg.TTS.Enhance.Providers[0].APIKey != key {
		t.Fatalf("原配置被脱敏污染: %q", cfg.TTS.Enhance.Providers[0].APIKey)
	}
	if first.TTS.Enhance.Providers[0].APIKey == key {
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
