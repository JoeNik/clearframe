package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

const cacheFlowGuest = "g-cache-flow-test-0001"

func newCacheFlowServer(t *testing.T, cfg store.Settings) *Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "cache-flow.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	return &Server{st: st}
}

func mockMimoAudio(t *testing.T, calls *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)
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

func postSynth(t *testing.T, s *Server, body map[string]any) (int, map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/tts/synthesize", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "bpk_guest", Value: cacheFlowGuest})
	w := httptest.NewRecorder()
	s.handleSynthesize(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func cloneSynthBody(in map[string]any) map[string]any {
	out := make(map[string]any, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func synthBool(out map[string]any, key string) bool {
	v, _ := out[key].(bool)
	return v
}

func synthRenderID(out map[string]any) int64 {
	r, _ := out["render"].(map[string]any)
	id, _ := r["id"].(float64)
	return int64(id)
}

func baseMimoCfg() store.Settings {
	cfg := store.DefaultSettings()
	cfg.TTS.Enabled = true
	cfg.TTS.GuestAllowed = true
	cfg.TTS.Provider = "mimo"
	cfg.TTS.MimoEnabled = true
	cfg.TTS.APIKey = "mimo-key"
	cfg.TTS.Model = "mimo-v2.5-tts-voiceclone"
	cfg.TTS.PresetModel = "mimo-v2.5-tts"
	cfg.TTS.DesignModel = "mimo-v2.5-tts-voicedesign"
	cfg.TTS.Enhance.Enabled = false
	return cfg
}

// 同条件命中缓存；force 跳过缓存并写入新的记录；语气风格与模型变化都会换键。
func TestSynthesizeCacheRespectsConditionsAndForce(t *testing.T) {
	var calls int32
	srv := mockMimoAudio(t, &calls)
	defer srv.Close()

	cfg := baseMimoCfg()
	cfg.TTS.BaseURL = srv.URL + "/v1"
	s := newCacheFlowServer(t, cfg)

	body := map[string]any{
		"provider": "mimo", "mode": "preset", "preset": "冰糖",
		"text": "缓存条件测试", "format": "wav", "enhance": false,
	}
	status, first := postSynth(t, s, body)
	if status != http.StatusOK || synthBool(first, "cached") {
		t.Fatalf("first synthesis should be fresh: %d %v", status, first)
	}
	firstID := synthRenderID(first)
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("expected 1 upstream call, got %d", got)
	}

	_, second := postSynth(t, s, body)
	if !synthBool(second, "cached") || synthRenderID(second) != firstID {
		t.Fatalf("same conditions should reuse the render: %v", second)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("cache hit must not call upstream, got %d", got)
	}

	forced := cloneSynthBody(body)
	forced["force"] = true
	_, third := postSynth(t, s, forced)
	if synthBool(third, "cached") || synthRenderID(third) == firstID {
		t.Fatalf("force should create a new render: %v", third)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("force should call upstream once, got %d", got)
	}

	_, fourth := postSynth(t, s, body)
	if !synthBool(fourth, "cached") || synthRenderID(fourth) != synthRenderID(third) {
		t.Fatalf("later non-force request should reuse the forced render: %v", fourth)
	}
	if got := atomic.LoadInt32(&calls); got != 2 {
		t.Fatalf("expected still 2 upstream calls, got %d", got)
	}

	styled := cloneSynthBody(body)
	styled["style"] = "用与参考音频相同的音色，轻声、温柔地说话。"
	_, fifth := postSynth(t, s, styled)
	if synthBool(fifth, "cached") {
		t.Fatalf("style change must not reuse: %v", fifth)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("style change should call upstream, got %d", got)
	}

	cfg2 := cfg
	cfg2.TTS.PresetModel = "mimo-v2.5-tts-custom"
	if err := s.st.SaveSettings(cfg2); err != nil {
		t.Fatal(err)
	}
	_, sixth := postSynth(t, s, body)
	if synthBool(sixth, "cached") {
		t.Fatalf("model change must not reuse: %v", sixth)
	}
	if got := atomic.LoadInt32(&calls); got != 4 {
		t.Fatalf("model change should call upstream, got %d", got)
	}
}

// AI 情感标签开关必须参与缓存身份；命中缓存时不能重复调用 AI 或 TTS。
func TestSynthesizeCacheTracksAIEnhanceToggle(t *testing.T) {
	var aiCalls, ttsCalls int32
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&aiCalls, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "(开心)情感标签缓存测试"},
			}},
		})
	}))
	defer aiSrv.Close()
	ttsSrv := mockMimoAudio(t, &ttsCalls)
	defer ttsSrv.Close()

	cfg := baseMimoCfg()
	cfg.TTS.BaseURL = ttsSrv.URL + "/v1"
	cfg.TTS.Enhance = store.TTSEnhanceConfig{
		Enabled:        true,
		RequireLogin:   false,
		FishEnabled:    true,
		MimoEnabled:    true,
		ActiveProvider: "ai1",
		MimoPrompt:     "给文本加上情绪和停顿标签，只输出改写后的文本。",
		Providers: []store.TTSAIProvider{{
			ID: "ai1", Name: "mock", Format: "openai_chat",
			BaseURL: aiSrv.URL + "/v1", APIKey: "ai-key",
			Model: "ai-model", MaxTokens: 512,
		}},
	}
	s := newCacheFlowServer(t, cfg)

	body := map[string]any{
		"provider": "mimo", "mode": "preset", "preset": "冰糖",
		"text": "情感标签缓存测试", "format": "wav", "enhance": true,
	}
	status, enhanced := postSynth(t, s, body)
	if status != http.StatusOK {
		t.Fatalf("enhanced synthesis failed: %d %v", status, enhanced)
	}
	em, _ := enhanced["enhance"].(map[string]any)
	if em == nil || em["applied"] != true {
		t.Fatalf("expected enhancement applied: %v", enhanced)
	}
	enhancedID := synthRenderID(enhanced)
	if atomic.LoadInt32(&aiCalls) != 1 || atomic.LoadInt32(&ttsCalls) != 1 {
		t.Fatalf("expected 1 AI + 1 TTS call, got %d + %d", aiCalls, ttsCalls)
	}

	_, cached := postSynth(t, s, body)
	if !synthBool(cached, "cached") || synthRenderID(cached) != enhancedID {
		t.Fatalf("same enhanced request should hit cache: %v", cached)
	}
	if atomic.LoadInt32(&aiCalls) != 1 || atomic.LoadInt32(&ttsCalls) != 1 {
		t.Fatalf("cache hit must not call AI/TTS, got %d + %d", aiCalls, ttsCalls)
	}

	rawBody := cloneSynthBody(body)
	rawBody["enhance"] = false
	_, raw := postSynth(t, s, rawBody)
	if synthBool(raw, "cached") {
		t.Fatalf("enhance off must not reuse the enhanced render: %v", raw)
	}
	if synthRenderID(raw) == enhancedID {
		t.Fatalf("enhance on/off returned the same render: %v", raw)
	}
	if atomic.LoadInt32(&aiCalls) != 1 || atomic.LoadInt32(&ttsCalls) != 2 {
		t.Fatalf("enhance off should only call TTS, got %d + %d", aiCalls, ttsCalls)
	}

	_, back := postSynth(t, s, body)
	if !synthBool(back, "cached") || synthRenderID(back) != enhancedID {
		t.Fatalf("toggling enhancement back should reuse the enhanced render: %v", back)
	}
	if atomic.LoadInt32(&aiCalls) != 1 || atomic.LoadInt32(&ttsCalls) != 2 {
		t.Fatalf("unexpected extra upstream calls: %d + %d", aiCalls, ttsCalls)
	}
}

// 逐句语气：即使全局 AI 开关关闭，填了语气也必须调用 AI，并把语气提示词
// 一起发给 AI；重复请求命中缓存，换语气后重新生成。
func TestSynthesizeToneForcesAIAndJoinsPrompt(t *testing.T) {
	var aiCalls, ttsCalls int32
	var mu sync.Mutex
	var aiBodies []string
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&aiCalls, 1)
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		aiBodies = append(aiBodies, string(raw))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "(温柔)这句要压低声音。"},
			}},
		})
	}))
	defer aiSrv.Close()
	ttsSrv := mockMimoAudio(t, &ttsCalls)
	defer ttsSrv.Close()

	cfg := baseMimoCfg()
	cfg.TTS.BaseURL = ttsSrv.URL + "/v1"
	cfg.TTS.Enhance = store.TTSEnhanceConfig{
		Enabled:        true,
		RequireLogin:   false,
		FishEnabled:    true,
		MimoEnabled:    true,
		ActiveProvider: "ai1",
		MimoPrompt:     "给文本加上情绪和停顿标签，只输出改写后的文本。",
		Providers: []store.TTSAIProvider{{
			ID: "ai1", Name: "mock", Format: "openai_chat",
			BaseURL: aiSrv.URL + "/v1", APIKey: "ai-key",
			Model: "ai-model", MaxTokens: 512,
		}},
	}
	s := newCacheFlowServer(t, cfg)

	body := map[string]any{
		"provider": "mimo", "mode": "preset", "preset": "冰糖",
		"text": "这句要压低声音", "format": "wav", "enhance": false,
		"tone": "压低声音，像在耳边说话",
	}
	status, first := postSynth(t, s, body)
	if status != http.StatusOK {
		t.Fatalf("tone synthesis failed: %d %v", status, first)
	}
	em, _ := first["enhance"].(map[string]any)
	if em == nil || em["applied"] != true {
		t.Fatalf("tone should force AI enhancement: %v", first)
	}
	if atomic.LoadInt32(&aiCalls) != 1 || atomic.LoadInt32(&ttsCalls) != 1 {
		t.Fatalf("expected 1 AI + 1 TTS call, got %d + %d", aiCalls, ttsCalls)
	}
	mu.Lock()
	firstAI := aiBodies[0]
	mu.Unlock()
	if !strings.Contains(firstAI, "压低声音，像在耳边说话") {
		t.Fatalf("AI prompt should include the per-line tone: %s", firstAI)
	}
	if !strings.Contains(firstAI, "标签格式化器") || !strings.Contains(firstAI, "正文必须逐字保留") {
		t.Fatalf("tone mode should use the tag-only prompt: %s", firstAI)
	}
	if strings.Contains(firstAI, "给文本加上情绪和停顿标签") {
		t.Fatalf("tone mode must not use the creative rewriting prompt: %s", firstAI)
	}
	enhancedID := synthRenderID(first)

	_, cached := postSynth(t, s, body)
	if !synthBool(cached, "cached") || synthRenderID(cached) != enhancedID {
		t.Fatalf("same tone should reuse the render: %v", cached)
	}
	if atomic.LoadInt32(&aiCalls) != 1 || atomic.LoadInt32(&ttsCalls) != 1 {
		t.Fatalf("cache hit must not call AI/TTS, got %d + %d", aiCalls, ttsCalls)
	}

	changed := cloneSynthBody(body)
	changed["tone"] = "提高音量，像在喊远处的人"
	_, other := postSynth(t, s, changed)
	if synthBool(other, "cached") || synthRenderID(other) == enhancedID {
		t.Fatalf("different tone must create a new render: %v", other)
	}
	if atomic.LoadInt32(&aiCalls) != 2 || atomic.LoadInt32(&ttsCalls) != 2 {
		t.Fatalf("changed tone should call AI/TTS again, got %d + %d", aiCalls, ttsCalls)
	}
	mu.Lock()
	secondAI := aiBodies[1]
	mu.Unlock()
	if !strings.Contains(secondAI, "提高音量，像在喊远处的人") {
		t.Fatalf("AI prompt should include the changed tone: %s", secondAI)
	}

	long := cloneSynthBody(body)
	long["tone"] = strings.Repeat("语", 201)
	if status, resp := postSynth(t, s, long); status != http.StatusBadRequest {
		t.Fatalf("overlong tone should be rejected, got %d %v", status, resp)
	}
	if atomic.LoadInt32(&aiCalls) != 2 || atomic.LoadInt32(&ttsCalls) != 2 {
		t.Fatalf("rejected tone must not reach upstreams, got %d + %d", aiCalls, ttsCalls)
	}
}

// AI 偶尔会把原文和改写结果一起返回；这时自动重试一次，仍然重复则回退原文，
// 不能让同一句台词进入 TTS 连读两遍。
func TestSynthesizeToneRetriesDuplicatedAIOutput(t *testing.T) {
	var aiCalls, ttsCalls int32
	var mu sync.Mutex
	var ttsTexts []string
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&aiCalls, 1)
		out := "[温柔]这句要压低声音。[温柔]这句要压低声音。"
		if n > 1 {
			out = "(温柔) 这句要压低声音。"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": out},
			}},
		})
	}))
	defer aiSrv.Close()
	ttsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&ttsCalls, 1)
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "assistant" {
				mu.Lock()
				ttsTexts = append(ttsTexts, m.Content)
				mu.Unlock()
			}
		}
		audio := tts.PCM16WAV(make([]byte, 4800), 24000)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"audio": map[string]any{"data": base64.StdEncoding.EncodeToString(audio)},
				},
			}},
		})
	}))
	defer ttsSrv.Close()

	cfg := baseMimoCfg()
	cfg.TTS.BaseURL = ttsSrv.URL + "/v1"
	cfg.TTS.Enhance = store.TTSEnhanceConfig{
		Enabled:        true,
		FishEnabled:    true,
		MimoEnabled:    true,
		ActiveProvider: "ai1",
		MimoPrompt:     "给文本加上情绪和停顿标签，只输出改写后的文本。",
		Providers: []store.TTSAIProvider{{
			ID: "ai1", Name: "mock", Format: "openai_chat",
			BaseURL: aiSrv.URL + "/v1", APIKey: "ai-key",
			Model: "ai-model", MaxTokens: 512,
		}},
	}
	s := newCacheFlowServer(t, cfg)
	body := map[string]any{
		"provider": "mimo", "mode": "preset", "preset": "冰糖",
		"text": "这句要压低声音。", "format": "wav", "enhance": false,
		"tone": "声音欢快 元气满满，尾音拉长",
	}
	status, first := postSynth(t, s, body)
	if status != http.StatusOK {
		t.Fatalf("tone synthesis failed: %d %v", status, first)
	}
	if em, _ := first["enhance"].(map[string]any); em == nil || em["applied"] != true {
		t.Fatalf("retry should still apply enhancement: %v", first)
	}
	if atomic.LoadInt32(&aiCalls) != 2 || atomic.LoadInt32(&ttsCalls) != 1 {
		t.Fatalf("expected 2 AI + 1 TTS calls, got %d + %d", aiCalls, ttsCalls)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ttsTexts) != 1 || ttsTexts[0] != "(温柔) 这句要压低声音。" {
		t.Fatalf("TTS should receive one clean copy, got %#v", ttsTexts)
	}
}

// 两次都重复时回退原文，且只把原文送进 TTS。
func TestSynthesizeToneFallsBackWhenAIKeepsRepeating(t *testing.T) {
	var aiCalls, ttsCalls int32
	var mu sync.Mutex
	var ttsTexts []string
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&aiCalls, 1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{"content": "[温柔]这句要压低声音。[温柔]这句要压低声音。"},
			}},
		})
	}))
	defer aiSrv.Close()
	ttsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&ttsCalls, 1)
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for _, m := range body.Messages {
			if m.Role == "assistant" {
				mu.Lock()
				ttsTexts = append(ttsTexts, m.Content)
				mu.Unlock()
			}
		}
		audio := tts.PCM16WAV(make([]byte, 4800), 24000)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"audio": map[string]any{"data": base64.StdEncoding.EncodeToString(audio)},
				},
			}},
		})
	}))
	defer ttsSrv.Close()

	cfg := baseMimoCfg()
	cfg.TTS.BaseURL = ttsSrv.URL + "/v1"
	cfg.TTS.Enhance = store.TTSEnhanceConfig{
		Enabled:        true,
		FishEnabled:    true,
		MimoEnabled:    true,
		ActiveProvider: "ai1",
		MimoPrompt:     "给文本加上情绪和停顿标签，只输出改写后的文本。",
		Providers: []store.TTSAIProvider{{
			ID: "ai1", Name: "mock", Format: "openai_chat",
			BaseURL: aiSrv.URL + "/v1", APIKey: "ai-key",
			Model: "ai-model", MaxTokens: 512,
		}},
	}
	s := newCacheFlowServer(t, cfg)
	body := map[string]any{
		"provider": "mimo", "mode": "preset", "preset": "冰糖",
		"text": "这句要压低声音。", "format": "wav", "enhance": false,
		"tone": "声音欢快 元气满满，尾音拉长",
	}
	status, first := postSynth(t, s, body)
	if status != http.StatusOK {
		t.Fatalf("tone synthesis failed: %d %v", status, first)
	}
	if em, _ := first["enhance"].(map[string]any); em == nil || em["applied"] != false {
		t.Fatalf("duplicated output should fall back to the original: %v", first)
	}
	if atomic.LoadInt32(&aiCalls) != 2 || atomic.LoadInt32(&ttsCalls) != 1 {
		t.Fatalf("expected 2 AI + 1 TTS calls, got %d + %d", aiCalls, ttsCalls)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ttsTexts) != 1 || ttsTexts[0] != "这句要压低声音。" {
		t.Fatalf("TTS should receive the original once, got %#v", ttsTexts)
	}
}

// 批量分段位置落库，记录列表和下载命名才能区分「分段(2/3)」。
func TestSynthesizeStoresSegmentMetadata(t *testing.T) {
	var calls int32
	srv := mockMimoAudio(t, &calls)
	defer srv.Close()

	cfg := baseMimoCfg()
	cfg.TTS.BaseURL = srv.URL + "/v1"
	s := newCacheFlowServer(t, cfg)

	body := map[string]any{
		"provider": "mimo", "mode": "preset", "preset": "冰糖",
		"text": "第二段内容", "format": "wav", "enhance": false,
		"segmentIndex": 2, "segmentTotal": 3,
	}
	status, out := postSynth(t, s, body)
	if status != http.StatusOK {
		t.Fatalf("synthesis failed: %d %v", status, out)
	}
	r, _ := out["render"].(map[string]any)
	if idx, _ := r["segmentIndex"].(float64); int(idx) != 2 {
		t.Fatalf("render should keep segment index: %v", r)
	}
	if total, _ := r["segmentTotal"].(float64); int(total) != 3 {
		t.Fatalf("render should keep segment total: %v", r)
	}
	firstID := synthRenderID(out)

	// 同一分段重复请求命中缓存；同一句话放到别的分段则不能复用，
	// 否则记录里的「分段(2/3)」会串到另一段上。
	_, again := postSynth(t, s, body)
	if !synthBool(again, "cached") || synthRenderID(again) != firstID {
		t.Fatalf("same segment should reuse its render: %v", again)
	}
	moved := cloneSynthBody(body)
	moved["segmentIndex"] = 1
	_, movedOut := postSynth(t, s, moved)
	if synthBool(movedOut, "cached") || synthRenderID(movedOut) == firstID {
		t.Fatalf("same text at another segment should create its own render: %v", movedOut)
	}

	list, err := s.st.ListRenders("", 10)
	if err != nil || len(list) != 2 || list[1].SegmentIndex != 2 || list[1].SegmentTotal != 3 {
		t.Fatalf("stored render should carry segment metadata: %+v %v", list, err)
	}

	// 不完整的分段信息按单独生成处理，不阻断音频，也不写入错误标签。
	bad := cloneSynthBody(body)
	bad["text"] = "位置不合法的分段"
	bad["segmentIndex"] = 5
	bad["segmentTotal"] = 3
	_, badOut := postSynth(t, s, bad)
	badRender, _ := badOut["render"].(map[string]any)
	if idx, _ := badRender["segmentIndex"].(float64); idx != 0 {
		t.Fatalf("invalid segment index should be dropped: %v", badRender)
	}
	if total, _ := badRender["segmentTotal"].(float64); total != 0 {
		t.Fatalf("invalid segment total should be dropped: %v", badRender)
	}
}
