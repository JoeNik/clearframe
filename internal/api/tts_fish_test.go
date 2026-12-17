package api

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

func TestFishPresetVoicesSkipsHiddenAndKeepsKeys(t *testing.T) {
	cfg := store.TTSConfig{Fish: store.FishTTSConfig{Presets: []store.FishVoicePreset{
		{Name: "可见一", RefID: "a", Desc: "官网介绍"},
		{Name: "隐藏的", RefID: "b", Hidden: true},
		{Name: "可见二", RefID: "c"},
	}}}
	got := fishPresetVoices(cfg)
	if len(got) != 3 {
		t.Fatalf("期望默认音色 + 2 个可见预置，实际 %d 个", len(got))
	}
	if got[0].Key != "fish:preset:0" {
		t.Fatalf("默认音色 key = %q", got[0].Key)
	}
	// 隐藏项不出现，但保留原始索引，key 与后台保存的位置稳定对应
	if got[1].Key != "fish:preset:1" || got[1].Name != "可见一" {
		t.Fatalf("第一个可见预置 = %+v", got[1])
	}
	if got[1].Desc != "官网介绍" {
		t.Fatalf("预置介绍未透传: %q", got[1].Desc)
	}
	if got[2].Key != "fish:preset:3" || got[2].Name != "可见二" {
		t.Fatalf("第二个可见预置 = %+v", got[2])
	}
}

func TestFishPresetVoicesFallsBackToDefaultDesc(t *testing.T) {
	cfg := store.TTSConfig{Fish: store.FishTTSConfig{Presets: []store.FishVoicePreset{
		{Name: "无介绍", RefID: "a"},
	}}}
	got := fishPresetVoices(cfg)
	if got[1].Desc != "FishAudio 预置音色" {
		t.Fatalf("空介绍应回落到默认文案，实际 %q", got[1].Desc)
	}
}

// 付费模型余额不足时不能直接放弃 FishAudio：免费模型支持同一个
// reference_id，换 model 头就能继续用自定义音色。
func TestFishCloneFallsBackToFreeModelOn402(t *testing.T) {
	var paidCalls, freeCalls int32
	var gotRef, gotText string
	fishSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		model := r.Header.Get("model")
		switch model {
		case "s3-pro":
			atomic.AddInt32(&paidCalls, 1)
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"status":402,"message":"Insufficient API credit for this model"}`))
		case "s3-pro-free":
			atomic.AddInt32(&freeCalls, 1)
			var body struct {
				Text        string `json:"text"`
				ReferenceID string `json:"reference_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			gotText, gotRef = body.Text, body.ReferenceID
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(tts.PCM16WAV(make([]byte, 4800), 24000))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer fishSrv.Close()

	cfg := store.DefaultSettings()
	cfg.TTS.Enabled = true
	cfg.TTS.GuestAllowed = true
	cfg.TTS.Provider = "fish"
	cfg.TTS.Fish.Enabled = true
	cfg.TTS.Fish.BaseURL = fishSrv.URL
	cfg.TTS.Fish.APIKey = strings.Join([]string{"fish", "test", "key"}, "-")
	cfg.TTS.Fish.Models = []string{"s3-pro", "s3-pro-free"}
	cfg.TTS.Fish.DefaultModel = "s3-pro"
	cfg.TTS.Enhance.Enabled = false
	s := newCacheFlowServer(t, cfg)

	voice, err := s.st.CreateVoice(store.Voice{
		Name: "测试音色", Owner: "g:" + cacheFlowGuest, Mime: "audio/wav", Source: "upload",
	}, testToneWAV())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetVoiceFishModel(voice.ID, "fish-model-1"); err != nil {
		t.Fatal(err)
	}

	status, out := postSynth(t, s, map[string]any{
		"provider": "fish", "mode": "clone", "voiceId": voice.ID,
		"text": "测试一下自定义音色。", "format": "wav", "enhance": false,
	})
	if status != http.StatusOK {
		t.Fatalf("expected free-model fallback, got %d %v", status, out)
	}
	render, _ := out["render"].(map[string]any)
	if render == nil || render["model"] != "s3-pro-free" {
		t.Fatalf("render should record the free model actually used: %v", out)
	}
	if atomic.LoadInt32(&paidCalls) != 1 || atomic.LoadInt32(&freeCalls) != 1 {
		t.Fatalf("expected 1 paid + 1 free call, got %d + %d", paidCalls, freeCalls)
	}
	if gotRef != "fish-model-1" || !strings.Contains(gotText, "测试一下自定义音色") {
		t.Fatalf("free model should reuse the custom voice: ref=%q text=%q", gotRef, gotText)
	}
}

// 旧模型 ID 失效后重建音色失败（常见是免费 Key 的 /model 返回 402）时，
// 必须把重建错误暴露出来，而不是只回报最初的 404 或继续用失效 ref 重试。
func TestFishCloneRebuildFailureSurfacesCreateError(t *testing.T) {
	var ttsCalls, createCalls int32
	fishSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/tts":
			atomic.AddInt32(&ttsCalls, 1)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":404,"message":"model not found"}`))
		case r.URL.Path == "/model" && r.Method == http.MethodPost:
			atomic.AddInt32(&createCalls, 1)
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"status":402,"message":"Insufficient API credit"}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer fishSrv.Close()

	cfg := store.DefaultSettings()
	cfg.TTS.Enabled = true
	cfg.TTS.GuestAllowed = true
	cfg.TTS.Provider = "fish"
	cfg.TTS.Fish.Enabled = true
	cfg.TTS.Fish.BaseURL = fishSrv.URL
	cfg.TTS.Fish.APIKey = strings.Join([]string{"fish", "test", "key"}, "-")
	cfg.TTS.Fish.Models = []string{"s3-pro-free"}
	cfg.TTS.Fish.DefaultModel = "s3-pro-free"
	cfg.TTS.Enhance.Enabled = false
	s := newCacheFlowServer(t, cfg)

	voice, err := s.st.CreateVoice(store.Voice{
		Name: "失效音色", Owner: "g:" + cacheFlowGuest, Mime: "audio/wav", Source: "upload",
	}, testToneWAV())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.SetVoiceFishModel(voice.ID, "stale-model"); err != nil {
		t.Fatal(err)
	}

	status, out := postSynth(t, s, map[string]any{
		"provider": "fish", "mode": "clone", "voiceId": voice.ID,
		"text": "检查重建失败原因。", "format": "wav", "enhance": false,
	})
	if status != http.StatusPaymentRequired {
		t.Fatalf("重建失败应返回 402，实际 %d %v", status, out)
	}
	if out["error"] != "quota" {
		t.Fatalf("错误类型应为 quota: %v", out)
	}
	msg, _ := out["message"].(string)
	if !strings.Contains(msg, "重建失败") || !strings.Contains(msg, "余额不足") {
		t.Fatalf("错误信息应包含重建失败与额度原因: %q", msg)
	}
	if atomic.LoadInt32(&ttsCalls) != 1 || atomic.LoadInt32(&createCalls) != 1 {
		t.Fatalf("重建失败后不应再用失效 reference_id 重试: tts=%d create=%d",
			atomic.LoadInt32(&ttsCalls), atomic.LoadInt32(&createCalls))
	}
}

func TestPickFishModelRejectsStaleDefault(t *testing.T) {
	cfg := store.TTSConfig{Fish: store.FishTTSConfig{
		Models:       []string{"s3-pro-free"},
		DefaultModel: "s3-pro",
	}}
	if got := pickFishModel(cfg, ""); got != "s3-pro-free" {
		t.Fatalf("已从可用列表删除的默认模型不应再被调用: %q", got)
	}
	if got := pickFishModel(cfg, "s3-pro"); got != "s3-pro-free" {
		t.Fatalf("列表外的模型应被拒绝: %q", got)
	}
	if got := pickFishModel(cfg, "s3-pro-free"); got != "s3-pro-free" {
		t.Fatalf("列表内的模型应原样透传: %q", got)
	}
	legacy := store.TTSConfig{Fish: store.FishTTSConfig{DefaultModel: "s2.1-pro"}}
	if got := pickFishModel(legacy, ""); got != "s2.1-pro" {
		t.Fatalf("未配置列表时应保留旧默认值: %q", got)
	}
}

// 试听曾经固定使用后台默认模型，用户在页面选了免费模型仍会打付费模型。
func TestFishRefVoiceDemoUsesRequestedModel(t *testing.T) {
	var paidCalls, freeCalls int32
	fishSrv := newFishDemoMock(t, &paidCalls, &freeCalls)
	defer fishSrv.Close()
	s := newFishDemoServer(t, fishSrv.URL)

	w := getRefVoiceDemo(s, "?model=s3-pro-free")
	if w.Code != http.StatusOK {
		t.Fatalf("试听应按请求里的免费模型合成，实际 %d %s", w.Code, w.Body.String())
	}
	if atomic.LoadInt32(&paidCalls) != 0 || atomic.LoadInt32(&freeCalls) != 1 {
		t.Fatalf("expected 0 paid + 1 free call, got %d + %d", paidCalls, freeCalls)
	}
}

func TestFishRefVoiceDemoFallsBackToFreeModelOn402(t *testing.T) {
	var paidCalls, freeCalls int32
	fishSrv := newFishDemoMock(t, &paidCalls, &freeCalls)
	defer fishSrv.Close()
	s := newFishDemoServer(t, fishSrv.URL)

	w := getRefVoiceDemo(s, "?model=s3-pro")
	if w.Code != http.StatusOK {
		t.Fatalf("试听遇到 402 也应落到免费模型，实际 %d %s", w.Code, w.Body.String())
	}
	if atomic.LoadInt32(&paidCalls) != 1 || atomic.LoadInt32(&freeCalls) != 1 {
		t.Fatalf("expected 1 paid + 1 free call, got %d + %d", paidCalls, freeCalls)
	}
}

func newFishDemoMock(t *testing.T, paidCalls, freeCalls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("model") {
		case "s3-pro":
			atomic.AddInt32(paidCalls, 1)
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"status":402,"message":"Insufficient API credit for this model"}`))
		case "s3-pro-free":
			atomic.AddInt32(freeCalls, 1)
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write(tts.PCM16WAV(make([]byte, 4800), 24000))
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
}

func newFishDemoServer(t *testing.T, baseURL string) *Server {
	t.Helper()
	cfg := store.DefaultSettings()
	cfg.TTS.Enabled = true
	cfg.TTS.GuestAllowed = true
	cfg.TTS.Provider = "fish"
	cfg.TTS.Fish.Enabled = true
	cfg.TTS.Fish.BaseURL = baseURL
	cfg.TTS.Fish.APIKey = strings.Join([]string{"fish", "test", "key"}, "-")
	cfg.TTS.Fish.Models = []string{"s3-pro", "s3-pro-free"}
	cfg.TTS.Fish.DefaultModel = "s3-pro"
	return newCacheFlowServer(t, cfg)
}

func getRefVoiceDemo(s *Server, query string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet,
		"/api/tts/ref-voices/fish:preset:0/demo"+query, nil)
	req.SetPathValue("key", "fish:preset:0")
	req.AddCookie(&http.Cookie{Name: "bpk_guest", Value: cacheFlowGuest})
	w := httptest.NewRecorder()
	s.handleRefVoiceDemo(w, req)
	return w
}

func testToneWAV() []byte {
	const rate = 24000
	n := rate * 2
	pcm := make([]byte, n*2)
	for i := 0; i < n; i++ {
		v := int16(3000 * math.Sin(2*math.Pi*440*float64(i)/rate))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	return tts.PCM16WAV(pcm, rate)
}
