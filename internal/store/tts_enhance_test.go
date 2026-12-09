package store

import (
	"strings"
	"testing"
)

func TestTTSEnhanceDefaults(t *testing.T) {
	e := DefaultSettings().TTS.Enhance
	if e.Enabled {
		t.Fatal("enhance should be disabled by default")
	}
	if !e.RequireLogin || !e.FishEnabled || !e.MimoEnabled {
		t.Fatalf("unexpected switches: %+v", e)
	}
	if len(e.Providers) != 0 || e.ActiveProvider != "" {
		t.Fatalf("unexpected providers: %+v", e)
	}
	if !strings.Contains(e.FishPrompt, "<whisper>") ||
		!strings.Contains(e.FishPrompt, "请为下面这句台词生成表演文本：") ||
		!strings.Contains(e.MimoPrompt, "(温柔") {
		t.Fatalf("prompts missing syntax anchors")
	}
}

func TestTTSEnhanceNormalizeProviders(t *testing.T) {
	def := DefaultSettings().TTS.Enhance
	e := TTSEnhanceConfig{
		Providers: []TTSAIProvider{
			{Name: "", Format: "unknown", TimeoutSec: 999, MaxTokens: 2, Temperature: 9},
			{ID: "dup", Name: "B", Format: EnhanceFormatAnthropic},
			{ID: "dup", Name: "C"},
		},
		ActiveProvider: "missing",
		FishPrompt:     " \n ",
	}
	e.Normalize(def)
	if len(e.Providers) != 3 {
		t.Fatalf("providers = %d", len(e.Providers))
	}
	p := e.Providers[0]
	if p.ID == "" || p.Name != "AI 供应商 1" {
		t.Fatalf("first provider identity = %+v", p)
	}
	if p.Format != EnhanceFormatOpenAIChat || p.TimeoutSec != 120 ||
		p.MaxTokens != defaultEnhanceMaxTokens || p.Temperature != 2 {
		t.Fatalf("first provider normalized = %+v", p)
	}
	if e.Providers[1].ID != "dup" || e.Providers[2].ID != "dup-2" {
		t.Fatalf("duplicate ids = %q / %q", e.Providers[1].ID, e.Providers[2].ID)
	}
	if e.ActiveProvider != p.ID {
		t.Fatalf("active provider = %q, want %q", e.ActiveProvider, p.ID)
	}
	if e.FishPrompt != def.FishPrompt || e.MimoPrompt != def.MimoPrompt {
		t.Fatalf("prompts were not defaulted")
	}
}

func TestTTSEnhanceMigratesLegacyProvider(t *testing.T) {
	def := DefaultSettings().TTS.Enhance
	e := TTSEnhanceConfig{
		Enabled:           true,
		LegacyFormat:      EnhanceFormatAnthropic,
		LegacyBaseURL:     "https://api.example.com/v1/",
		LegacyAPIKey:      "test-ai-key",
		LegacyModel:       "claude-test",
		LegacyTimeoutSec:  45,
		LegacyMaxTokens:   2048,
		LegacyTemperature: 0.2,
	}
	e.Normalize(def)
	if len(e.Providers) != 1 {
		t.Fatalf("providers = %#v", e.Providers)
	}
	p := e.Providers[0]
	if p.ID != "default" || p.Name != "默认供应商" ||
		p.Format != EnhanceFormatAnthropic ||
		p.BaseURL != "https://api.example.com/v1" ||
		p.APIKey != "test-ai-key" || p.Model != "claude-test" ||
		p.TimeoutSec != 45 || p.MaxTokens != 2048 || p.Temperature != 0.2 {
		t.Fatalf("migrated provider = %+v", p)
	}
	if e.ActiveProvider != "default" {
		t.Fatalf("active = %q", e.ActiveProvider)
	}
	if e.LegacyBaseURL != "" || e.LegacyAPIKey != "" || e.LegacyModel != "" {
		t.Fatalf("legacy fields were not cleared: %+v", e)
	}
}

func TestTTSEnhanceActiveAndLookup(t *testing.T) {
	e := TTSEnhanceConfig{
		Providers: []TTSAIProvider{
			{ID: "one", Name: "One"},
			{ID: "two", Name: "Two"},
		},
		ActiveProvider: "missing",
	}
	p, ok := e.ActiveConfig()
	if !ok || p.ID != "one" {
		t.Fatalf("active fallback = %+v, %v", p, ok)
	}
	if p, ok := e.ProviderByID("two"); !ok || p.Name != "Two" {
		t.Fatalf("lookup = %+v, %v", p, ok)
	}
	if _, ok := e.ProviderByID("nope"); ok {
		t.Fatal("unexpected provider lookup")
	}
}
