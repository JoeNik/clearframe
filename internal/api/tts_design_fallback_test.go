package api

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

func TestVoiceDesignFallsBackToMimoOnFishQuota(t *testing.T) {
	var fishCalls int32
	fishSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&fishCalls, 1)
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"status":402,"message":"No API credit for the model you called"}`))
	}))
	defer fishSrv.Close()

	var mimoBody map[string]any
	mimoSrv := newMimoDesignServer(t, &mimoBody)
	defer mimoSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "design-fallback.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := store.DefaultSettings()
	cfg.TTS.Enabled = true
	cfg.TTS.GuestAllowed = true
	cfg.TTS.MimoEnabled = true
	cfg.TTS.BaseURL = mimoSrv.URL
	cfg.TTS.APIKey = "mimo-key"
	cfg.TTS.DesignModel = "mimo-v2.5-tts-voicedesign"
	cfg.TTS.Fish.Enabled = true
	cfg.TTS.Fish.BaseURL = fishSrv.URL
	cfg.TTS.Fish.APIKey = "fish-key"
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}

	s := &Server{st: st}
	req := httptest.NewRequest(http.MethodPost, "/api/tts/voice-design",
		strings.NewReader(`{"instruction":"温柔的女声","referenceText":"你好，这是试听","language":"zh","n":2}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handleVoiceDesign(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected fallback 200, got %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		Provider   string `json:"provider"`
		Fallback   bool   `json:"fallback"`
		Warning    string `json:"warning"`
		Session    string `json:"session"`
		Candidates []struct {
			URL string `json:"url"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Provider != "mimo" || !out.Fallback || out.Session == "" || len(out.Candidates) != 1 {
		t.Fatalf("unexpected response: %+v", out)
	}
	if !strings.Contains(out.Warning, "FishAudio") || !strings.Contains(out.Warning, "MiMo") {
		t.Fatalf("warning should explain fallback: %q", out.Warning)
	}
	if got := atomic.LoadInt32(&fishCalls); got != 1 {
		t.Fatalf("402 should not be retried, fish calls=%d", got)
	}
	if mimoBody["model"] != "mimo-v2.5-tts-voicedesign" {
		t.Fatalf("unexpected MiMo model: %v", mimoBody["model"])
	}
	messages, _ := mimoBody["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("expected design hint + text messages, got %v", mimoBody["messages"])
	}
	audio, _ := mimoBody["audio"].(map[string]any)
	if _, exists := audio["voice"]; exists {
		t.Fatalf("voicedesign must not send audio.voice: %v", audio)
	}
	if audio["format"] != "wav" {
		t.Fatalf("unexpected audio format: %v", audio)
	}
}

// newMimoDesignServer 返回一个总是产出 WAV 的 MiMo mock，并把最后一次请求体写进 capture。
func newMimoDesignServer(t *testing.T, capture *map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		*capture = body
		audio := tts.PCM16WAV(make([]byte, 48000), 24000)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"audio": map[string]any{"data": base64.StdEncoding.EncodeToString(audio)},
				},
			}},
		})
	}))
}

func TestVoiceDesignUsesMimoWhenFishNotConfigured(t *testing.T) {
	var fishCalls int32
	fishSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&fishCalls, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer fishSrv.Close()

	var mimoBody map[string]any
	mimoSrv := newMimoDesignServer(t, &mimoBody)
	defer mimoSrv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "design-mimo-only.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := store.DefaultSettings()
	cfg.TTS.Enabled = true
	cfg.TTS.GuestAllowed = true
	cfg.TTS.MimoEnabled = true
	cfg.TTS.BaseURL = mimoSrv.URL
	cfg.TTS.APIKey = "mimo-key"
	cfg.TTS.DesignModel = "mimo-v2.5-tts-voicedesign"
	cfg.TTS.Fish.Enabled = false
	cfg.TTS.Fish.BaseURL = fishSrv.URL
	cfg.TTS.Fish.APIKey = ""
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}

	s := &Server{st: st}
	req := httptest.NewRequest(http.MethodPost, "/api/tts/voice-design",
		strings.NewReader(`{"instruction":"沉稳的男声","language":"zh","n":2}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handleVoiceDesign(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 without Fish, got %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		Provider   string `json:"provider"`
		Fallback   bool   `json:"fallback"`
		Warning    string `json:"warning"`
		Candidates []struct {
			URL string `json:"url"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Provider != "mimo" || !out.Fallback || len(out.Candidates) != 1 {
		t.Fatalf("unexpected response: %+v", out)
	}
	if !strings.Contains(out.Warning, "尚未配置 FishAudio") {
		t.Fatalf("warning should mention unconfigured FishAudio: %q", out.Warning)
	}
	if got := atomic.LoadInt32(&fishCalls); got != 0 {
		t.Fatalf("FishAudio should not be called when disabled, calls=%d", got)
	}
	if mimoBody["model"] != "mimo-v2.5-tts-voicedesign" {
		t.Fatalf("unexpected MiMo model: %v", mimoBody["model"])
	}
}

func TestVoiceDesignRequiresAnyProvider(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "design-none.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	cfg := store.DefaultSettings()
	cfg.TTS.Enabled = true
	cfg.TTS.GuestAllowed = true
	cfg.TTS.MimoEnabled = false
	cfg.TTS.Fish.Enabled = false
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	s := &Server{st: st}
	req := httptest.NewRequest(http.MethodPost, "/api/tts/voice-design",
		strings.NewReader(`{"instruction":"温柔的女声"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handleVoiceDesign(w, req)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
	var out struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error != "not_configured" {
		t.Fatalf("unexpected error kind: %q", out.Error)
	}
}
