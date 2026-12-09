package api

import (
	"testing"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

func TestSynthEnhanceMode(t *testing.T) {
	if got := synthEnhanceMode("fish", synthBody{Mode: tts.ModePreset}); got != tts.ModePreset {
		t.Fatalf("fish preset mode = %q", got)
	}
	if got := synthEnhanceMode("mimo", synthBody{Mode: ""}); got != tts.ModeClone {
		t.Fatalf("mimo empty mode = %q", got)
	}
	if got := synthEnhanceMode("mimo", synthBody{Mode: tts.ModePreset, Preset: "preset:冰糖"}); got != tts.ModePreset {
		t.Fatalf("mimo preset mode = %q", got)
	}
	if got := synthEnhanceMode("mimo", synthBody{Mode: tts.ModePreset, Preset: "ref:design:warm-radio"}); got != tts.ModeDesign {
		t.Fatalf("mimo ref design mode = %q", got)
	}
	if got := synthEnhanceMode("mimo", synthBody{Mode: tts.ModeDesign}); got != tts.ModeDesign {
		t.Fatalf("mimo design mode = %q", got)
	}
}

func TestValidateEnhanceConfig(t *testing.T) {
	e := store.DefaultSettings().TTS.Enhance
	if err := validateEnhanceConfig(e); err != nil {
		t.Fatalf("disabled default should pass: %v", err)
	}

	e.Enabled = true
	if err := validateEnhanceConfig(e); err == nil {
		t.Fatal("enabled without provider should fail")
	}
	e.Providers = []store.TTSAIProvider{{ID: "p1", Name: "Test"}}
	e.ActiveProvider = "p1"
	if err := validateEnhanceConfig(e); err == nil {
		t.Fatal("enabled without endpoint should fail")
	}
	e.Providers[0].BaseURL = "http://127.0.0.1:8099/v1"
	if err := validateEnhanceConfig(e); err == nil {
		t.Fatal("enabled without model should fail")
	}
	e.Providers[0].Model = "mock-model"
	if err := validateEnhanceConfig(e); err == nil {
		t.Fatal("enabled without api key should fail")
	}
	e.Providers[0].APIKey = "test-ai-key"
	if err := validateEnhanceConfig(e); err != nil {
		t.Fatalf("valid enabled config should pass: %v", err)
	}
	e.FishEnabled = false
	e.MimoEnabled = false
	if err := validateEnhanceConfig(e); err == nil {
		t.Fatal("enabled without target should fail")
	}

	e.Enabled = false
	e.Providers[0].BaseURL = "not-a-url"
	if err := validateEnhanceConfig(e); err == nil {
		t.Fatal("invalid non-empty endpoint should fail")
	}
	e.Providers[0].BaseURL = "http://127.0.0.1:8099/v1"
	e.Providers = append(e.Providers, store.TTSAIProvider{ID: "p2", Name: "Inactive", BaseURL: "bad"})
	if err := validateEnhanceConfig(e); err == nil {
		t.Fatal("invalid inactive endpoint should fail")
	}
}

func TestEnhanceConfiguredUsesActiveProvider(t *testing.T) {
	e := store.TTSEnhanceConfig{
		Providers: []store.TTSAIProvider{
			{ID: "one", BaseURL: "http://127.0.0.1:1/v1", Model: "m", APIKey: "k"},
			{ID: "two", BaseURL: "http://127.0.0.1:2/v1", Model: "m", APIKey: "k"},
		},
		ActiveProvider: "two",
	}
	if !enhanceConfigured(e) {
		t.Fatal("active complete provider should be configured")
	}
	e.ActiveProvider = "one"
	e.Providers[0].APIKey = ""
	if enhanceConfigured(e) {
		t.Fatal("incomplete active provider should not be configured")
	}
	e.Providers = nil
	if enhanceConfigured(e) {
		t.Fatal("empty providers should not be configured")
	}
}

func TestNormalizePostedProvider(t *testing.T) {
	p, hadID := normalizePostedProvider(store.TTSAIProvider{ID: "p9"})
	if !hadID || p.ID != "p9" {
		t.Fatalf("posted provider id = %#v, had=%v", p, hadID)
	}
	if p.Name == "" || p.Format != store.EnhanceFormatOpenAIChat ||
		p.TimeoutSec != 30 || p.MaxTokens != 4096 || p.Temperature != 0.4 {
		t.Fatalf("posted provider defaults = %+v", p)
	}
	p, hadID = normalizePostedProvider(store.TTSAIProvider{})
	if hadID || p.ID != "p1" {
		t.Fatalf("new provider id = %#v, had=%v", p, hadID)
	}
}

func TestValidatePostedConnectionAllowsMissingModel(t *testing.T) {
	p := store.TTSAIProvider{BaseURL: "http://127.0.0.1:8099/v1", APIKey: "k"}
	if err := validatePostedConnection(p); err != nil {
		t.Fatalf("model should be optional when listing models: %v", err)
	}
	if err := validatePostedProvider(p); err == nil {
		t.Fatal("missing model should still fail the chat test validation")
	}
	p.BaseURL = "not-a-url"
	if err := validatePostedConnection(p); err == nil {
		t.Fatal("invalid base url should fail")
	}
	p.BaseURL = "http://127.0.0.1:8099/v1"
	p.APIKey = ""
	if err := validatePostedConnection(p); err == nil {
		t.Fatal("missing api key should fail")
	}
}
