package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"jxivideo/internal/store"
	"jxivideo/internal/tts"
)

// 文字设计音色的候选音频只在内存中保留 15 分钟：
// 前端拿到短 token 预览/落库，避免把几百 KB 的 base64 在浏览器与服务端之间来回搬。
const (
	designSessionTTL = 15 * time.Minute
	designCacheLimit = 128
)

type designCandidate struct {
	Audio      []byte
	DurationMs int
	Text       string
	Language   string
}

type designSession struct {
	Owner       string
	Instruction string
	Candidates  []designCandidate
	ExpiresAt   time.Time
}

var voiceDesignCache = struct {
	sync.Mutex
	m map[string]*designSession
}{m: map[string]*designSession{}}

func newDesignToken() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b)
}

func designCachePut(owner, instruction string, cands []designCandidate) string {
	token := newDesignToken()
	now := time.Now()
	voiceDesignCache.Lock()
	defer voiceDesignCache.Unlock()
	for k, v := range voiceDesignCache.m {
		if now.After(v.ExpiresAt) {
			delete(voiceDesignCache.m, k)
		}
	}
	if len(voiceDesignCache.m) >= designCacheLimit {
		var oldestKey string
		var oldest time.Time
		for k, v := range voiceDesignCache.m {
			if oldestKey == "" || v.ExpiresAt.Before(oldest) {
				oldestKey, oldest = k, v.ExpiresAt
			}
		}
		if oldestKey != "" {
			delete(voiceDesignCache.m, oldestKey)
		}
	}
	voiceDesignCache.m[token] = &designSession{
		Owner: owner, Instruction: instruction, Candidates: cands,
		ExpiresAt: now.Add(designSessionTTL),
	}
	return token
}

func designCacheGet(token, owner string) (*designSession, bool) {
	voiceDesignCache.Lock()
	defer voiceDesignCache.Unlock()
	s, ok := voiceDesignCache.m[token]
	if !ok || s.Owner != owner || time.Now().After(s.ExpiresAt) {
		if ok && time.Now().After(s.ExpiresAt) {
			delete(voiceDesignCache.m, token)
		}
		return nil, false
	}
	return s, true
}

func designCacheGC() {
	now := time.Now()
	voiceDesignCache.Lock()
	defer voiceDesignCache.Unlock()
	for k, v := range voiceDesignCache.m {
		if now.After(v.ExpiresAt) {
			delete(voiceDesignCache.m, k)
		}
	}
}

type voiceDesignReq struct {
	Instruction   string  `json:"instruction"`
	ReferenceText string  `json:"referenceText"`
	Language      string  `json:"language"`
	N             int     `json:"n"`
	Speed         float64 `json:"speed"`
	Seed          *int    `json:"seed"`
}

// handleVoiceDesign 生成文字设计音色候选（FishAudio /v1/voice-design）。
func (s *Server) handleVoiceDesign(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	cfg := s.st.Settings().TTS
	fishUsable := cfg.Fish.Enabled && strings.TrimSpace(cfg.Fish.APIKey) != ""
	if !fishUsable && !mimoTTSUsable(cfg) {
		writeErr(w, http.StatusServiceUnavailable, "not_configured",
			"文字设计音色需要 FishAudio 或 MiMo；请前往管理端「音色工坊」启用并填写 Key")
		return
	}
	var body voiceDesignReq
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	body.Instruction = strings.TrimSpace(body.Instruction)
	if len([]rune(body.Instruction)) < 2 {
		writeErr(w, http.StatusBadRequest, "empty_instruction", "请至少用一句话描述想要的音色")
		return
	}
	if len([]rune(body.Instruction)) > 600 {
		writeErr(w, http.StatusBadRequest, "too_long", "音色描述请控制在 600 字以内")
		return
	}
	if body.N <= 0 {
		body.N = 2
	}
	if body.N > 4 {
		body.N = 4
	}
	if body.Speed <= 0 {
		body.Speed = 1
	}
	if body.Speed < 0.5 {
		body.Speed = 0.5
	}
	if body.Speed > 2 {
		body.Speed = 2
	}
	lang := strings.ToLower(strings.TrimSpace(body.Language))
	switch lang {
	case "zh", "en", "ja":
	default:
		lang = "zh"
	}
	ref := strings.TrimSpace(body.ReferenceText)
	if ref == "" {
		ref = defaultDesignReference(lang)
	}
	if len([]rune(ref)) > 150 {
		writeErr(w, http.StatusBadRequest, "too_long", "试听文本最多 150 字，请缩短后重试")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 180*time.Second)
	defer cancel()
	var cands []tts.FishVoiceDesignCandidate
	var designErr error
	provider := "fish"
	warning := ""
	if fishUsable {
		cands, designErr = s.fishClient(cfg).DesignVoice(ctx, tts.FishVoiceDesignRequest{
			Instruction: body.Instruction, ReferenceText: ref,
			Language: lang, N: body.N, Speed: body.Speed, Seed: body.Seed,
		})
	} else {
		// 没配 FishAudio 时不必再拿 Key 报错：MiMo 的 voicedesign 可以直接用。
		warning = "尚未配置 FishAudio，已改用 MiMo 生成候选"
	}
	if designErr != nil || !fishUsable {
		// FishAudio 的文字设计按次收费，免费额度/旧 Key 常见 402；5xx 也可能持续。
		// MiMo 的 voicedesign 当前限时免费，作为可用性兜底，避免整个入口直接不可用。
		if !mimoTTSUsable(cfg) {
			if !fishUsable {
				writeErr(w, http.StatusServiceUnavailable, "not_configured",
					"尚未配置 FishAudio 或 MiMo，无法使用文字设计音色")
				return
			}
			writeTTSUpstreamErr(w, designErr)
			return
		}
		// Fish 可能已经耗尽了 180 秒超时；兜底单独计时，不继承已取消的 deadline。
		fctx, fcancel := context.WithTimeout(context.WithoutCancel(ctx), 120*time.Second)
		audio, fallbackErr := s.synthesizeMimoDesign(fctx, cfg, body.Instruction, ref)
		fcancel()
		if fallbackErr != nil {
			if designErr != nil {
				writeTTSUpstreamErr(w, fmt.Errorf("%v；MiMo 备用生成也失败：%w", designErr, fallbackErr))
			} else {
				writeTTSUpstreamErr(w, fallbackErr)
			}
			return
		}
		cands = []tts.FishVoiceDesignCandidate{{
			Audio: audio, DurationMs: tts.WAVDurationMs(audio), Text: ref, Language: lang,
		}}
		provider = "mimo"
		if designErr != nil {
			warning = "FishAudio 文字设计暂时不可用，已改用 MiMo 生成候选：" + designErr.Error()
		}
	}
	out := make([]designCandidate, 0, len(cands))
	for _, c := range cands {
		out = append(out, designCandidate{
			Audio: c.Audio, DurationMs: c.DurationMs, Text: c.Text, Language: c.Language,
		})
	}
	token := designCachePut(owner, body.Instruction, out)
	items := make([]map[string]any, 0, len(out))
	for i, c := range out {
		items = append(items, map[string]any{
			"index":      i,
			"url":        "/api/tts/voice-design/" + token + "/" + strconv.Itoa(i) + "/audio",
			"durationMs": c.DurationMs,
			"text":       c.Text,
			"language":   c.Language,
		})
	}
	writeOK(w, map[string]any{
		"session":    token,
		"expiresIn":  int(designSessionTTL.Seconds()),
		"candidates": items,
		"provider":   provider,
		"fallback":   provider != "fish",
		"warning":    warning,
	})
}

// synthesizeMimoDesign 用 MiMo voicedesign 生成一段试听音频，作为 FishAudio
// 文字设计不可用时的兜底。返回标准 WAV。
func (s *Server) synthesizeMimoDesign(ctx context.Context, cfg store.TTSConfig, instruction, text string) ([]byte, error) {
	client, _ := s.ttsClient()
	return client.Synthesize(ctx, tts.SynthRequest{
		Mode: tts.ModeDesign, DesignHint: instruction, Text: text,
		Format: "wav", MaxChars: 300,
	})
}

func mimoTTSUsable(cfg store.TTSConfig) bool {
	return cfg.MimoEnabled && strings.TrimSpace(cfg.APIKey) != ""
}

func defaultDesignReference(lang string) string {
	switch lang {
	case "en":
		return "Hello, this is a ClearFrame voice preview. Read this short passage naturally so we can hear the texture and pace."
	case "ja":
		return "こんにちは。こちらは ClearFrame の音色工房です。この短い文章を自然な声で読んで、声の質感や話す速さを確かめます。"
	default:
		return "你好，这里是清影音色工坊。我用这段文字试听设计出来的声音，留意它的音色、语速和情绪，再决定要不要把它保存成自己的常用音色。"
	}
}

// handleVoiceDesignAudio 返回候选试听音频（WAV）。
func (s *Server) handleVoiceDesignAudio(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	token := r.PathValue("token")
	sess, ok := designCacheGet(token, owner)
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "试听已过期，请重新生成")
		return
	}
	idx, _ := strconv.Atoi(r.PathValue("index"))
	if idx < 0 || idx >= len(sess.Candidates) {
		writeErr(w, http.StatusNotFound, "not_found", "候选音频不存在")
		return
	}
	c := sess.Candidates[idx]
	if len(c.Audio) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "候选音频为空")
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=300")
	serveAudio(w, r, c.Audio, "audio/wav", "design-candidate-"+strconv.Itoa(idx)+".wav")
}

type voiceDesignCommitReq struct {
	Session string `json:"session"`
	Index   int    `json:"index"`
	Name    string `json:"name"`
}

// handleVoiceDesignCommit 把选中的候选保存成普通克隆音色（source=design）。
func (s *Server) handleVoiceDesignCommit(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.requireTTS(w, r)
	if !ok {
		return
	}
	var body voiceDesignCommitReq
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "请求格式有误")
		return
	}
	sess, ok := designCacheGet(strings.TrimSpace(body.Session), owner)
	if !ok {
		writeErr(w, http.StatusNotFound, "expired", "试听已过期，请重新生成音色")
		return
	}
	if body.Index < 0 || body.Index >= len(sess.Candidates) {
		writeErr(w, http.StatusBadRequest, "bad_index", "请选择要保存的候选音色")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	sample, mime, err := tts.NormalizeSample(ctx, sess.Candidates[body.Index].Audio, "audio/wav")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_sample", "候选音频不可用："+err.Error())
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		name = "设计音色 " + time.Now().Format("01-02 15:04")
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	duration := tts.WAVDurationMs(sample)
	if duration <= 0 {
		duration = sess.Candidates[body.Index].DurationMs
	}
	v, err := s.st.CreateVoice(store.Voice{
		Name: name, Owner: owner, Mime: mime, DurationMs: duration,
		Source: "design", Note: sess.Instruction,
	}, sample)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db", "保存设计音色失败")
		return
	}
	s.st.IncrCounter("voices_total", 1)
	writeOK(w, map[string]any{"voice": v})
}
