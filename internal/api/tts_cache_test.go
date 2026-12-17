package api

import (
	"net/http/httptest"
	"testing"

	"jxivideo/internal/store"
)

func TestSynthCacheKeyChangesWithConditions(t *testing.T) {
	cfg := store.DefaultSettings().TTS
	body := synthBody{
		Mode: "preset", Preset: "ref:warm-radio", Text: "你好", Format: "wav",
	}
	base := synthCacheKey(cfg, "mimo", body, false, "", "")
	if again := synthCacheKey(cfg, "mimo", body, false, "", ""); again != base {
		t.Fatalf("相同条件应得到相同键: %s != %s", base, again)
	}

	changed := body
	changed.Text = "你好！"
	if synthCacheKey(cfg, "mimo", changed, false, "", "") == base {
		t.Fatal("文本不同不应命中同一缓存")
	}
	if synthCacheKey(cfg, "mimo", body, true, "fp", "") == base {
		t.Fatal("开启 AI 标签后不应命中未增强的缓存")
	}
	if synthCacheKey(cfg, "mimo", body, false, "", "trad") == base {
		t.Fatal("台语化配置不同不应命中同一缓存")
	}
	cfg2 := cfg
	cfg2.PresetModel = "mimo-v2.5-tts-custom"
	if synthCacheKey(cfg2, "mimo", body, false, "", "") == base {
		t.Fatal("模型不同不应命中同一缓存")
	}
	styled := body
	styled.Style = "用与参考音频相同的音色，轻声、温柔地说话。"
	if synthCacheKey(cfg, "mimo", styled, false, "", "") == base {
		t.Fatal("语气风格不同不应命中同一缓存")
	}
	toned := body
	toned.Tone = "压低声音，像在耳边说话。"
	if synthCacheKey(cfg, "mimo", toned, true, "enhance-fp", "") ==
		synthCacheKey(cfg, "mimo", body, true, "enhance-fp", "") {
		t.Fatal("逐句语气不同不应命中同一缓存")
	}
	if synthCacheKey(cfg, "mimo", toned, false, "", "") != base {
		t.Fatal("AI 不生效时语气提示词不应改变缓存键")
	}

	cfg.Fish.Models = []string{"s3-pro-free", "s3-pro"}
	cfg.Fish.DefaultModel = "s3-pro-free"
	fishPreset := synthBody{
		Mode: "preset", Preset: "fish:preset:0", Text: "你好", Format: "wav",
		Model: "s3-pro-free",
	}
	fishModelA := synthCacheKey(cfg, "fish", fishPreset, false, "", "")
	fishPreset.Model = "s3-pro"
	if synthCacheKey(cfg, "fish", fishPreset, false, "", "") == fishModelA {
		t.Fatal("FishAudio 预置音色换模型不应命中同一缓存")
	}

	fish := body
	fish.Mode = "clone"
	fish.VoiceID = 7
	fish.Speed = 1.3
	fishKey := synthCacheKey(cfg, "fish", fish, false, "", "")
	fish2 := fish
	fish2.Speed = 1.5
	if synthCacheKey(cfg, "fish", fish2, false, "", "") == fishKey {
		t.Fatal("语速不同不应命中同一缓存")
	}
}

func TestEnhanceCacheState(t *testing.T) {
	cfg := store.DefaultSettings().TTS
	cfg.Enhance.Enabled = true
	cfg.Enhance.RequireLogin = false
	cfg.Enhance.Providers = []store.TTSAIProvider{{
		ID: "p1", Format: "openai_chat", BaseURL: "https://example.test/v1",
		APIKey: "test-key", Model: "test-model",
	}}
	cfg.Enhance.ActiveProvider = "p1"
	req := httptest.NewRequest("POST", "/api/tts/synthesize", nil)

	if active, fp := (&Server{}).enhanceCacheState(req, cfg, "mimo", "preset", "", false); active || fp != "" {
		t.Fatal("未勾选 AI 标签时不应参与缓存指纹")
	}
	active, fp := (&Server{}).enhanceCacheState(req, cfg, "mimo", "design", "", true)
	if active || fp != "" {
		t.Fatal("设计音色不应使用 AI 标签")
	}
	active, fp = (&Server{}).enhanceCacheState(req, cfg, "mimo", "preset", "", true)
	if !active || fp == "" {
		t.Fatal("配置完整时应启用并生成指纹")
	}
	cfg.Enhance.MimoPrompt = "另一套提示词"
	if _, fp2 := (&Server{}).enhanceCacheState(req, cfg, "mimo", "preset", "", true); fp2 == fp {
		t.Fatal("提示词变化后缓存指纹应变化")
	}
	// 填了语气时改走固定的标签转换提示词，后台创作提示词不再影响结果。
	_, toneFP := (&Server{}).enhanceCacheState(req, cfg, "mimo", "preset", "欢快一点", true)
	cfg.Enhance.MimoPrompt = "第三套提示词"
	if _, toneFP2 := (&Server{}).enhanceCacheState(req, cfg, "mimo", "preset", "欢快一点", true); toneFP2 != toneFP {
		t.Fatal("逐句语气模式不应把后台创作提示词算进缓存指纹")
	}
}
